package migration

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/projectjobs"
)

const fakeGraphifyHook = "#!/bin/sh\n# graphify-hook-start\ngraphify update .\n# graphify-hook-end\n"

type fakeMigrationRunner struct {
	mu                sync.Mutex
	missing           map[string]bool
	pythonVersion     string
	mcpMissing        bool
	graphifyBuildFail bool
	createGraph       bool
	gitRepository     bool
	// integrationFail names the graphify installer ("opencode install") that fails after
	// the installers before it already wrote their files.
	integrationFail string
	calls           []string
}

func (r *fakeMigrationRunner) called(command string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, call := range r.calls {
		if call == command {
			count++
		}
	}
	return count
}

// installFiles reproduces the files graphify's official installers write, so rollback tests
// observe real file effects instead of a stubbed success.
func (r *fakeMigrationRunner) installFiles(dir, installer string) error {
	write := func(relative, content string) error {
		target := filepath.Join(dir, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, []byte(content), 0o644)
	}
	addSection := func(relative string) error {
		existing, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(relative)))
		if strings.Contains(string(existing), "## graphify") {
			return nil
		}
		return write(relative, string(existing)+"\n## graphify\n\nUse the graph.\n")
	}
	// graphify's claude installer writes to the file Claude Code actually reads: an existing
	// CLAUDE.md or .claude/CLAUDE.md wins, and AGENTS.md is the fallback.
	claudeInstructions := func() string {
		for _, relative := range []string{"CLAUDE.md", ".claude/CLAUDE.md"} {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(relative))); err == nil {
				return relative
			}
		}
		return "AGENTS.md"
	}
	switch installer {
	case "claude install":
		if err := addSection(claudeInstructions()); err != nil {
			return err
		}
		return write(".claude/settings.json", "{\"hooks\":{}}\n")
	case "codex install":
		if err := addSection("AGENTS.md"); err != nil {
			return err
		}
		return write(".codex/hooks.json", "{\"hooks\":{}}\n")
	case "opencode install":
		if err := addSection("AGENTS.md"); err != nil {
			return err
		}
		return write(".opencode/plugins/graphify.js", "// graphify OpenCode plugin\n")
	case "hook install":
		if err := write(".gitattributes", "graphify-out/graph.json merge=graphify\n"); err != nil {
			return err
		}
		return write(".git/hooks/post-commit", fakeGraphifyHook)
	case "hook uninstall":
		for _, relative := range []string{".gitattributes", ".git/hooks/post-commit"} {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(relative))); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	}
	return errors.New("unexpected graphify command " + installer)
}

func (r *fakeMigrationRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch name {
	case "git":
		if !r.gitRepository {
			return nil, errors.New("not a git repository")
		}
		return []byte("true"), nil
	case "graphify":
		if r.missing["graphify"] {
			return nil, errors.New("graphify not found")
		}
		if len(args) > 0 && args[0] == "--version" {
			return []byte("graphify 0.9.123"), nil
		}
		if len(args) > 0 && args[0] != "update" {
			command := strings.Join(args, " ")
			if r.integrationFail == command {
				return []byte("boom"), errors.New("injected " + command + " failure")
			}
			if err := r.installFiles(dir, command); err != nil {
				return nil, err
			}
			return []byte("installed"), nil
		}
		if r.graphifyBuildFail {
			return nil, errors.New("graphify update failed")
		}
		if r.createGraph {
			target := filepath.Join(dir, "graphify-out", "graph.json")
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(target, []byte("{}\n"), 0o644); err != nil {
				return nil, err
			}
		}
		return []byte("updated"), nil
	case "python", "python3":
		if r.missing["python"] {
			return nil, errors.New("python not found")
		}
		return []byte("Python " + r.pythonVersion), nil
	case "graphify-mcp":
		if r.mcpMissing {
			return []byte("mcp not installed"), errors.New("exit status 1")
		}
		return []byte("usage"), errors.New("exit status 2")
	default:
		return nil, errors.New("unexpected command " + name)
	}
}

func newFakeRunner() *fakeMigrationRunner {
	return &fakeMigrationRunner{pythonVersion: "3.12.1", createGraph: true, gitRepository: true}
}

func initMigrationProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init")
	runGit(t, root, "config", "user.email", "test@example.com")
	runGit(t, root, "config", "user.name", "Test")
	return root
}

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.Walk(root, func(current string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		relative, relErr := filepath.Rel(root, current)
		if relErr != nil {
			return nil
		}
		if strings.HasPrefix(filepath.ToSlash(relative), ".git/") {
			return nil
		}
		data, readErr := os.ReadFile(current)
		if readErr == nil {
			snapshot[filepath.ToSlash(relative)] = string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func sameTree(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func newTestMigrator(t *testing.T, runner Runner, stateDir string, configure func(*MigratorOptions)) *Migrator {
	t.Helper()
	options := MigratorOptions{
		Runner:              runner,
		StateDir:            stateDir,
		History:             projectjobs.NewHistory(t.TempDir()),
		GeneratorConfigured: func() bool { return true },
	}
	if configure != nil {
		configure(&options)
	}
	return NewMigrator(options)
}

func TestPreflight(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name   string
		setup  func(*fakeMigrationRunner)
		wantOK bool
		itemID string
	}{
		{name: "normal", setup: func(*fakeMigrationRunner) {}, wantOK: true},
		{name: "graphify-missing", setup: func(r *fakeMigrationRunner) { r.missing = map[string]bool{"graphify": true} }, itemID: "graphify"},
		{name: "python-too-old", setup: func(r *fakeMigrationRunner) { r.pythonVersion = "3.10.2" }, itemID: "graphify"},
		{name: "mcp-missing", setup: func(r *fakeMigrationRunner) { r.mcpMissing = true }, itemID: "graphify-mcp"},
		{name: "not-git", setup: func(r *fakeMigrationRunner) { r.gitRepository = false }, itemID: "git-repository"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := newFakeRunner()
			testCase.setup(runner)
			migrator := newTestMigrator(t, runner, t.TempDir(), nil)
			report := migrator.Preflight(context.Background(), ProjectRef{ID: "p1", Root: root})
			if report.OK != testCase.wantOK {
				t.Fatalf("report.OK = %v, want %v: %#v", report.OK, testCase.wantOK, report)
			}
			if testCase.itemID != "" {
				found := false
				for _, item := range report.Items {
					if item.ID == testCase.itemID && !item.OK && item.Blocking && item.Detail != "" && item.Hint != "" {
						found = true
					}
				}
				if !found {
					t.Fatalf("blocking item %s not reported: %#v", testCase.itemID, report.Items)
				}
			}
			if testCase.name == "not-git" {
				before := snapshotTree(t, root)
				if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); !errors.Is(err, ErrPreflightFailed) {
					t.Fatalf("migrate error = %v", err)
				}
				if after := snapshotTree(t, root); !sameTree(before, after) {
					t.Fatalf("preflight failure wrote files")
				}
			}
		})
	}

	t.Run("codegraph-is-not-checked", func(t *testing.T) {
		runner := newFakeRunner()
		migrator := newTestMigrator(t, runner, t.TempDir(), nil)
		report := migrator.Preflight(context.Background(), ProjectRef{ID: "p1", Root: root})
		for _, item := range report.Items {
			if item.ID == "codegraph" {
				t.Fatalf("CodeGraph is retired and must not be a preflight item: %#v", item)
			}
		}
		if runner.called("codegraph --version") != 0 {
			t.Fatalf("preflight must not run codegraph: %v", runner.calls)
		}
	})

	t.Run("generator-not-configured", func(t *testing.T) {
		migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), func(options *MigratorOptions) {
			options.GeneratorConfigured = func() bool { return false }
		})
		report := migrator.Preflight(context.Background(), ProjectRef{ID: "p1", Root: root})
		if !report.OK {
			t.Fatalf("a missing OpenWiki must not block migration: %#v", report)
		}
		for _, item := range report.Items {
			if item.ID == "generator" && (item.OK || item.Blocking) {
				t.Fatalf("model item = %#v", item)
			}
		}
	})
}

func TestMigrateGoProject(t *testing.T) {
	root := initMigrationProject(t)
	writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n// migrationmarker\n")
	writeMigrationFile(t, root, "README.md", "# Demo\n")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-m", "base")

	stateDir := t.TempDir()
	var registered, mapJobs int
	history := projectjobs.NewHistory(t.TempDir())
	runner := newFakeRunner()
	migrator := NewMigrator(MigratorOptions{
		Runner:              runner,
		StateDir:            stateDir,
		History:             history,
		GeneratorConfigured: func() bool { return true },
		RegisterJobs:        func(projectID, root string) { registered++ },
		StartMapJob:         func(ctx context.Context, projectID, root string) (string, error) { mapJobs++; return "map-job-1", nil },
	})
	result, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root})
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, relative := range []string{
		"KnowledgeBase/Setting.yaml", "opencode.json", ".codex/config.toml", ".mcp.json", ".gitignore",
		"graphify-out/graph.json",
		// graphify's official integration for the three assistants, plus the git hooks.
		"AGENTS.md", ".claude/settings.json", ".codex/hooks.json", ".opencode/plugins/graphify.js",
		".gitattributes", ".git/hooks/post-commit",
	} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); statErr != nil {
			t.Fatalf("migration did not create %s: %v", relative, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(root, ".claude", "rules", "structure-query-routing.md")); !os.IsNotExist(statErr) {
		t.Fatalf("the retired routing rule must not be written, err=%v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".codegraph")); !os.IsNotExist(statErr) {
		t.Fatalf("migration must not create .codegraph, err=%v", statErr)
	}
	for _, command := range []string{"graphify claude install", "graphify codex install", "graphify opencode install", "graphify hook install"} {
		if runner.called(command) != 1 {
			t.Fatalf("%q ran %d times, calls=%v", command, runner.called(command), runner.calls)
		}
	}
	steps := map[string]string{}
	for _, step := range result.Steps {
		steps[step.ID] = step.Status
	}
	for _, id := range []string{"integration-claude", "integration-codex", "integration-opencode", "integration-git-hooks"} {
		if steps[id] != "ok" {
			t.Fatalf("step %s = %q, steps=%#v", id, steps[id], result.Steps)
		}
	}
	profile, err := knowledgesync.LoadProfile(root)
	if err != nil || profile.Migration.Version != knowledgesync.CurrentMigrationVersion {
		t.Fatalf("migration marker = %#v err=%v", profile.Migration, err)
	}
	if registered != 1 || mapJobs != 1 || result.MapJob == nil || result.MapJob.JobID != "map-job-1" {
		t.Fatalf("registered=%d mapJobs=%d result=%#v", registered, mapJobs, result)
	}
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	retrieval, err := service.FindKnowledge(context.Background(), knowledgesync.ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil,
		"migrationmarker", knowledgesync.FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil || !strings.Contains(retrieval.LoadedKnowledgeMarkdown, "migrationmarker") {
		t.Fatalf("retrieval after migration: %v\n%s", err, retrieval.LoadedKnowledgeMarkdown)
	}
	entries := history.List("p1")["migrate"]
	if len(entries) != 1 || !entries[0].OK {
		t.Fatalf("migrate history = %#v", entries)
	}

	before := snapshotTree(t, root)
	installs := runner.called("graphify claude install")
	if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if after := snapshotTree(t, root); !sameTree(before, after) {
		t.Fatalf("repeated migration changed files")
	}
	if runner.called("graphify claude install") != installs {
		t.Fatalf("an already migrated project must not reinstall the integration: %v", runner.calls)
	}
}

func writeMigrationFile(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateRollback(t *testing.T) {
	cases := []struct {
		name string
		// wantHookUninstall is whether rollback must run `graphify hook uninstall`: only when the
		// hooks were installed by this migration before the failure.
		wantHookUninstall bool
		configure         func(*MigratorOptions, *fakeMigrationRunner)
	}{
		{name: "template-failure", configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
			options.ApplyInit = func(input catalog.TemplateInitializationInput) (catalog.TemplateInitializationResult, error) {
				result, err := catalog.ApplyTemplateInitialization(input)
				if err != nil {
					return result, err
				}
				return result, errors.New("injected template failure")
			}
		}},
		{name: "integration-failure", configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
			runner.integrationFail = "opencode install"
		}},
		{name: "git-hook-failure", configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
			runner.integrationFail = "hook install"
		}},
		{name: "graph-failure", wantHookUninstall: true, configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
			runner.graphifyBuildFail = true
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := initMigrationProject(t)
			writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
			runGit(t, root, "add", "-A")
			runGit(t, root, "commit", "-m", "base")
			before := snapshotTree(t, root)
			runner := newFakeRunner()
			var registered, mapJobs int
			migrator := newTestMigrator(t, runner, t.TempDir(), func(options *MigratorOptions) {
				options.RegisterJobs = func(projectID, root string) { registered++ }
				options.StartMapJob = func(ctx context.Context, projectID, root string) (string, error) { mapJobs++; return "id", nil }
				testCase.configure(options, runner)
			})
			if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err == nil {
				t.Fatal("expected migration failure")
			}
			if after := snapshotTree(t, root); !sameTree(before, after) {
				t.Fatalf("rollback did not restore the project tree:\nbefore=%#v\nafter=%#v", before, after)
			}
			if knowledgesync.GraphifyGitHooksInstalled(root) {
				t.Fatalf("rollback left graphify git hooks installed")
			}
			if got := runner.called("graphify hook uninstall"); (got == 1) != testCase.wantHookUninstall || got > 1 {
				t.Fatalf("graphify hook uninstall ran %d times, want installed=%v; calls=%v", got, testCase.wantHookUninstall, runner.calls)
			}
			if registered != 0 || mapJobs != 0 {
				t.Fatalf("failed migration registered jobs: registered=%d mapJobs=%d", registered, mapJobs)
			}
			if entries := migrator.opts.History.List("p1")["migrate"]; len(entries) != 1 || entries[0].OK || entries[0].Reason == "" {
				t.Fatalf("migration failure history = %#v", entries)
			}
		})
	}

	t.Run("old-project-keeps-existing-artifacts", func(t *testing.T) {
		root := initMigrationProject(t)
		profile := knowledgesync.DefaultProfile()
		profile.Migration.Version = 1
		if err := knowledgesync.SaveProfile(root, profile); err != nil {
			t.Fatal(err)
		}
		writeMigrationFile(t, root, "opencode.json", `{"theme":"custom"}`)
		writeMigrationFile(t, root, "AGENTS.md", "# Project guide\n")
		writeMigrationFile(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(ls)"]}}`)
		writeMigrationFile(t, root, ".codegraph/index.txt", "prebuilt")
		writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-m", "base")
		before := snapshotTree(t, root)
		runner := newFakeRunner()
		runner.graphifyBuildFail = true
		migrator := newTestMigrator(t, runner, t.TempDir(), nil)
		if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err == nil {
			t.Fatal("expected migration failure")
		}
		if after := snapshotTree(t, root); !sameTree(before, after) {
			t.Fatalf("existing project was not restored:\nbefore=%#v\nafter=%#v", before, after)
		}
	})

	t.Run("existing-claude-instructions-are-restored", func(t *testing.T) {
		root := initMigrationProject(t)
		writeMigrationFile(t, root, "CLAUDE.md", "# Project rules\n\nKeep this line.\n")
		writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-m", "base")
		before := snapshotTree(t, root)
		runner := newFakeRunner()
		runner.integrationFail = "opencode install"
		migrator := newTestMigrator(t, runner, t.TempDir(), nil)
		if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err == nil {
			t.Fatal("expected migration failure")
		}
		if after := snapshotTree(t, root); !sameTree(before, after) {
			t.Fatalf("existing CLAUDE.md was not restored:\nbefore=%#v\nafter=%#v", before, after)
		}
	})

	t.Run("hooks-installed-before-are-kept", func(t *testing.T) {
		root := initMigrationProject(t)
		writeMigrationFile(t, root, ".git/hooks/post-commit", fakeGraphifyHook)
		writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
		runner := newFakeRunner()
		runner.graphifyBuildFail = true
		migrator := newTestMigrator(t, runner, t.TempDir(), nil)
		if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err == nil {
			t.Fatal("expected migration failure")
		}
		if !knowledgesync.GraphifyGitHooksInstalled(root) {
			t.Fatal("a failed migration must not uninstall hooks that were already installed")
		}
		if runner.called("graphify hook uninstall") != 0 {
			t.Fatalf("hook uninstall ran for pre-existing hooks: %v", runner.calls)
		}
	})

	t.Run("crash-recovery", func(t *testing.T) {
		root := initMigrationProject(t)
		writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-m", "base")
		before := snapshotTree(t, root)
		migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), nil)
		input := catalog.TemplateInitializationInput{TargetPath: root, ProjectType: catalog.TemplateProjectTypeGo}
		preview, err := catalog.PreviewTemplateInitialization(input)
		if err != nil {
			t.Fatal(err)
		}
		log, err := newMigrationLog(ProjectRef{ID: "p1", Root: root}, preview)
		if err != nil {
			t.Fatal(err)
		}
		if err := migrator.saveLog(log); err != nil {
			t.Fatal(err)
		}
		writeMigrationFile(t, root, "KnowledgeBase/Setting.yaml", "version: 1\n")
		writeMigrationFile(t, root, ".mcp.json", "{\"mcpServers\":{}}\n")
		writeMigrationFile(t, root, "AGENTS.md", "## graphify\n")
		writeMigrationFile(t, root, ".claude/settings.json", "{}\n")
		writeMigrationFile(t, root, ".claude/settings.json.graphify-bak", "{}\n")
		writeMigrationFile(t, root, ".gitattributes", "graphify-out/graph.json merge=graphify\n")
		writeMigrationFile(t, root, ".git/hooks/post-commit", fakeGraphifyHook)
		if err := migrator.RecoverPending("p1", root); err != nil {
			t.Fatal(err)
		}
		if after := snapshotTree(t, root); !sameTree(before, after) {
			t.Fatalf("crash recovery did not restore the project:\nbefore=%#v\nafter=%#v", before, after)
		}
		if knowledgesync.GraphifyGitHooksInstalled(root) {
			t.Fatal("crash recovery left graphify git hooks installed")
		}
	})
}

// A project migrated by the CodeGraph-era version (migration.version 1) is upgraded in place:
// the retired CodeGraph configuration and index are removed and the official integration installed.
func TestMigrateUpgradesCodeGraphEraProject(t *testing.T) {
	root := initMigrationProject(t)
	profile := knowledgesync.DefaultProfile()
	profile.Migration.Version = 1
	if err := knowledgesync.SaveProfile(root, profile); err != nil {
		t.Fatal(err)
	}
	writeMigrationFile(t, root, "graphify-out/graph.json", "{}\n")
	writeMigrationFile(t, root, ".codegraph/index.txt", "prebuilt")
	writeMigrationFile(t, root, ".mcp.json", `{"mcpServers":{`+
		`"codegraph":{"command":"codegraph","args":["serve","--mcp"]},`+
		`"graphify":{"command":"graphify-mcp","args":["--graph","graphify-out/graph.json"]}}}`)
	writeMigrationFile(t, root, "opencode.json", `{"theme":"custom","mcp":{`+
		`"codegraph":{"type":"local","command":["codegraph","serve","--mcp"],"enabled":true,"timeout":30000}}}`)
	writeMigrationFile(t, root, ".codex/config.toml", "# >>> Nexus CodeGraph MCP >>>\n[mcp_servers.codegraph]\ncommand = \"codegraph\"\nargs = [\"serve\", \"--mcp\"]\n# <<< Nexus CodeGraph MCP <<<\n")
	writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-m", "base")

	runner := newFakeRunner()
	migrator := newTestMigrator(t, runner, t.TempDir(), nil)
	result, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	for _, step := range result.Steps {
		if step.ID == "already-migrated" {
			t.Fatalf("a version 1 project must be upgraded, not skipped: %#v", result.Steps)
		}
	}
	profileAfter, err := knowledgesync.LoadProfile(root)
	if err != nil || profileAfter.Migration.Version != knowledgesync.CurrentMigrationVersion {
		t.Fatalf("migration marker = %#v err=%v", profileAfter.Migration, err)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".codegraph")); !os.IsNotExist(statErr) {
		t.Fatalf(".codegraph must be removed by the upgrade, err=%v", statErr)
	}
	for _, relative := range []string{".mcp.json", "opencode.json", ".codex/config.toml"} {
		data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if strings.Contains(strings.ToLower(string(data)), "codegraph") {
			t.Fatalf("%s still configures CodeGraph:\n%s", relative, data)
		}
		if relative != ".codex/config.toml" && !strings.Contains(string(data), "graphify") {
			t.Fatalf("%s lost the graphify server:\n%s", relative, data)
		}
	}
	if runner.called("graphify claude install") != 1 || !knowledgesync.GraphifyGitHooksInstalled(root) {
		t.Fatalf("the official integration was not installed: %v", runner.calls)
	}
	// The index is only deleted after every other step succeeded.
	last := result.Steps[len(result.Steps)-1]
	if last.ID != "codegraph-cleanup" || last.Status != "ok" {
		t.Fatalf("the last step must be the CodeGraph cleanup, steps=%#v", result.Steps)
	}
}

func TestMigrateRetiredRoutingRule(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantKept bool
	}{
		{name: "nexus-template-rule-is-removed", content: "# 结构查询路由\n\n查调用方、影响面、接口实现时，先按下面的顺序使用结构工具。\n"},
		{name: "project-owned-rule-is-kept", content: "# 代码结构查询路由\n\n本项目自己的规则。\n", wantKept: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := initMigrationProject(t)
			writeMigrationFile(t, root, ".claude/rules/structure-query-routing.md", testCase.content)
			writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
			runGit(t, root, "add", "-A")
			runGit(t, root, "commit", "-m", "base")
			migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), nil)
			if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err != nil {
				t.Fatalf("migrate: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(root, ".claude", "rules", "structure-query-routing.md"))
			if testCase.wantKept {
				if err != nil || string(data) != testCase.content {
					t.Fatalf("a rule the project owns must be left alone, data=%q err=%v", data, err)
				}
				return
			}
			if !os.IsNotExist(err) {
				t.Fatalf("the retired Nexus routing rule must be removed, err=%v", err)
			}
		})
	}
}

func TestMigrateMapFailureKeepsResult(t *testing.T) {
	root := initMigrationProject(t)
	writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n// mapfailuremarker\n")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-m", "base")

	service := knowledgesync.NewService(knowledgesync.ServiceOptions{
		SourceIndexDir: t.TempDir(),
		History:        projectjobs.NewHistory(t.TempDir()),
		MapGenerator: func(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error) {
			return nil, knowledgemap.ErrNavigatorNotConfigured
		},
	})
	t.Cleanup(func() { _ = service.Close() })
	migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), func(options *MigratorOptions) {
		options.StartMapJob = func(ctx context.Context, projectID, root string) (string, error) {
			ref, err := service.RegenerateMap(ctx, knowledgesync.ProjectRequest{ProjectID: projectID, ProjectRoot: root})
			if err != nil {
				return "", err
			}
			return ref.JobID, nil
		}
	})
	result, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root})
	if err != nil {
		t.Fatalf("map failure must not fail migration: %v", err)
	}
	if result.MapJob == nil {
		t.Fatalf("map job was not started: %#v", result)
	}
	for _, relative := range []string{"KnowledgeBase/Setting.yaml", "opencode.json", "graphify-out/graph.json"} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); statErr != nil {
			t.Fatalf("migration output %s missing after map failure", relative)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := service.RegenerateStatus("p1")
		if status.State == "failed" {
			if !strings.Contains(status.Message, "openwiki") && !strings.Contains(status.Message, "not configured") {
				t.Fatalf("map failure message = %q", status.Message)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("map job did not fail: %#v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	retrieval, err := service.FindKnowledge(context.Background(), knowledgesync.ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil,
		"mapfailuremarker", knowledgesync.FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil || !strings.Contains(retrieval.LoadedKnowledgeMarkdown, "mapfailuremarker") {
		t.Fatalf("retrieval after map failure: %v\n%s", err, retrieval.LoadedKnowledgeMarkdown)
	}
	if retrieval.Diagnostics.Searched[0].KnowledgeBase.Reason != "map not generated" {
		t.Fatalf("knowledgeBase.reason = %q", retrieval.Diagnostics.Searched[0].KnowledgeBase.Reason)
	}
}

// outputRunner returns fixed output, for error-text tests that do not need the whole fake CLI.
type outputRunner struct {
	output []byte
	err    error
}

func (r outputRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	return r.output, r.err
}

// A killed graphify build surfaces as an ordinary exit error (on Windows, "exit status 1"), so
// the timeout has to be recognised from the context and reported as a timeout with a way out.
func TestGraphBuildTimeoutIsReportedAsTimeout(t *testing.T) {
	migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), func(options *MigratorOptions) {
		options.GraphBuildLimit = time.Minute
	})
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	err := migrator.buildGraph(expired, t.TempDir())
	if err == nil {
		t.Fatal("buildGraph() error = nil, want a timeout")
	}
	for _, want := range []string{"timed out", knowledgesync.GraphBuildLimitEnv} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to mention %q", err, want)
		}
	}
}

func TestGraphBuildFailureKeepsOutputTail(t *testing.T) {
	migrator := newTestMigrator(t, outputRunner{
		output: []byte("AST extraction: 4105/4105\n" + strings.Repeat("warning about a skipped file\n", 40) + "Error: cannot write graph.json"),
		err:    errors.New("exit status 1"),
	}, t.TempDir(), nil)
	err := migrator.buildGraph(context.Background(), t.TempDir())
	if err == nil {
		t.Fatal("buildGraph() error = nil, want the runner error")
	}
	if !strings.Contains(err.Error(), "cannot write graph.json") {
		t.Fatalf("error = %q, want the last output line", err)
	}
	if strings.Contains(err.Error(), "AST extraction") {
		t.Fatalf("error = %q, must not report the first output line", err)
	}
}

func TestDetectProjectTypeRecognizesUnityDirectoryWithCsproj(t *testing.T) {
	t.Run("unity-with-generated-csproj", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "Assets"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "ProjectSettings"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeMigrationFile(t, root, "Assembly-CSharp.csproj", "<Project />\n")
		if got := detectProjectType(root); got != catalog.TemplateProjectTypeUnity {
			t.Fatalf("detectProjectType(unity+csproj) = %q, want %q", got, catalog.TemplateProjectTypeUnity)
		}
	})

	t.Run("dotnet-without-unity-dirs", func(t *testing.T) {
		root := t.TempDir()
		writeMigrationFile(t, root, "App.csproj", "<Project />\n")
		if got := detectProjectType(root); got != catalog.TemplateProjectTypeDotNet {
			t.Fatalf("detectProjectType(dotnet) = %q, want %q", got, catalog.TemplateProjectTypeDotNet)
		}
	})

	t.Run("go-module", func(t *testing.T) {
		root := t.TempDir()
		writeMigrationFile(t, root, "go.mod", "module example.com/app\n")
		if got := detectProjectType(root); got != catalog.TemplateProjectTypeGo {
			t.Fatalf("detectProjectType(go) = %q, want %q", got, catalog.TemplateProjectTypeGo)
		}
	})

	t.Run("general-fallback", func(t *testing.T) {
		if got := detectProjectType(t.TempDir()); got != catalog.TemplateProjectTypeGeneral {
			t.Fatalf("detectProjectType(empty) = %q, want %q", got, catalog.TemplateProjectTypeGeneral)
		}
	})

	t.Run("resolve-prefers-explicit-registered-type", func(t *testing.T) {
		root := t.TempDir()
		writeMigrationFile(t, root, "App.csproj", "<Project />\n")
		if got := resolveProjectType(ProjectRef{Root: root, ProjectType: catalog.TemplateProjectTypeUnity}); got != catalog.TemplateProjectTypeUnity {
			t.Fatalf("resolveProjectType(explicit unity) = %q, want %q", got, catalog.TemplateProjectTypeUnity)
		}
		if got := resolveProjectType(ProjectRef{Root: root, ProjectType: catalog.TemplateProjectTypeGeneral}); got != catalog.TemplateProjectTypeDotNet {
			t.Fatalf("resolveProjectType(general fallback) = %q, want %q", got, catalog.TemplateProjectTypeDotNet)
		}
		if got := resolveProjectType(ProjectRef{Root: root}); got != catalog.TemplateProjectTypeDotNet {
			t.Fatalf("resolveProjectType(empty fallback) = %q, want %q", got, catalog.TemplateProjectTypeDotNet)
		}
	})
}

func TestMigrateUnityProjectWithCsprojWritesUnityRulesAndGraphifyIgnore(t *testing.T) {
	root := initMigrationProject(t)
	writeMigrationFile(t, root, "Assets/Scripts/App.cs", "public class App {}\n")
	writeMigrationFile(t, root, "ProjectSettings/ProjectVersion.txt", "m_EditorVersion: 2022.3.0f1\n")
	writeMigrationFile(t, root, "Assembly-CSharp.csproj", "<Project />\n")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-m", "unity base")

	migrator := newTestMigrator(t, newFakeRunner(), t.TempDir(), nil)
	if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "unity-csproj", Root: root}); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	for _, wantPresent := range []string{
		".claude/rules/coding.md",
		".claude/rules/unity-coding.md",
		".claude/rules/unity-01-project-model.md",
		".graphifyignore",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(wantPresent))); err != nil {
			t.Fatalf("expected Unity migration output %s, err=%v", wantPresent, err)
		}
	}
	for _, wantAbsent := range []string{
		".claude/rules/dotnet-coding.md",
		".claude/rules/dotnet-01-project-model.md",
		".claude/rules/dotnet-02-runtime-safety.md",
		".claude/rules/dotnet-03-library-compatibility.md",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(wantAbsent))); !os.IsNotExist(err) {
			t.Fatalf("Unity migration must not write .NET rule %s, err=%v", wantAbsent, err)
		}
	}
}
