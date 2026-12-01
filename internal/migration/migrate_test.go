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

type fakeMigrationRunner struct {
	mu                sync.Mutex
	missing           map[string]bool
	pythonVersion     string
	mcpMissing        bool
	graphifyBuildFail bool
	createGraph       bool
	gitRepository     bool
}

func (r *fakeMigrationRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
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
	case "codegraph":
		if r.missing["codegraph"] {
			return nil, errors.New("codegraph not found")
		}
		return []byte("codegraph 1.0.0"), nil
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
		{name: "codegraph-missing", setup: func(r *fakeMigrationRunner) { r.missing = map[string]bool{"codegraph": true} }, itemID: "codegraph"},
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
	migrator := NewMigrator(MigratorOptions{
		Runner:              newFakeRunner(),
		StateDir:            stateDir,
		History:             history,
		GeneratorConfigured: func() bool { return true },
		EnsureCodeGraph: func(ctx context.Context, root string) error {
			return os.MkdirAll(filepath.Join(root, ".codegraph"), 0o755)
		},
		RegisterJobs: func(projectID, root string) { registered++ },
		StartMapJob:  func(ctx context.Context, projectID, root string) (string, error) { mapJobs++; return "map-job-1", nil },
	})
	result, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root})
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, relative := range []string{
		"KnowledgeBase/Setting.yaml", "opencode.json", ".codex/config.toml", ".mcp.json",
		".claude/rules/structure-query-routing.md", ".gitignore", "graphify-out/graph.json", ".codegraph",
	} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); statErr != nil {
			t.Fatalf("migration did not create %s: %v", relative, statErr)
		}
	}
	profile, err := knowledgesync.LoadProfile(root)
	if err != nil || profile.Migration.Version != 1 {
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
	if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if after := snapshotTree(t, root); !sameTree(before, after) {
		t.Fatalf("repeated migration changed files")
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
		name      string
		configure func(*MigratorOptions, *fakeMigrationRunner)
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
		{name: "codegraph-failure", configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
			options.EnsureCodeGraph = func(ctx context.Context, root string) error {
				return errors.New("injected codegraph failure")
			}
		}},
		{name: "graph-failure", configure: func(options *MigratorOptions, runner *fakeMigrationRunner) {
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
				options.EnsureCodeGraph = func(ctx context.Context, root string) error {
					return os.MkdirAll(filepath.Join(root, ".codegraph"), 0o755)
				}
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
		if err := knowledgesync.SaveProfile(root, profile); err != nil {
			t.Fatal(err)
		}
		writeMigrationFile(t, root, "opencode.json", `{"theme":"custom"}`)
		writeMigrationFile(t, root, ".codegraph/index.txt", "prebuilt")
		writeMigrationFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
		runGit(t, root, "add", "-A")
		runGit(t, root, "commit", "-m", "base")
		before := snapshotTree(t, root)
		runner := newFakeRunner()
		runner.graphifyBuildFail = true
		migrator := newTestMigrator(t, runner, t.TempDir(), func(options *MigratorOptions) {
			options.EnsureCodeGraph = func(ctx context.Context, root string) error { return nil }
		})
		if _, err := migrator.Migrate(context.Background(), ProjectRef{ID: "p1", Root: root}); err == nil {
			t.Fatal("expected migration failure")
		}
		if after := snapshotTree(t, root); !sameTree(before, after) {
			t.Fatalf("existing project was not restored:\nbefore=%#v\nafter=%#v", before, after)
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
		if err := migrator.RecoverPending("p1", root); err != nil {
			t.Fatal(err)
		}
		if after := snapshotTree(t, root); !sameTree(before, after) {
			t.Fatalf("crash recovery did not restore the project:\nbefore=%#v\nafter=%#v", before, after)
		}
	})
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
		options.EnsureCodeGraph = func(ctx context.Context, root string) error {
			return os.MkdirAll(filepath.Join(root, ".codegraph"), 0o755)
		}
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
