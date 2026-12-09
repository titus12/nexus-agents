package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/codexrouter"
	"nexus-agents/internal/migration"
)

type recordingIntegrationRunner struct {
	mu     sync.Mutex
	calls  []string
	dirs   []string
	failOn string
}

func (r *recordingIntegrationRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := strings.TrimSpace(name + " " + strings.Join(args, " "))
	r.calls = append(r.calls, call)
	r.dirs = append(r.dirs, dir)
	if call == r.failOn {
		return []byte("boom"), errors.New("injected failure")
	}
	return []byte("ok"), nil
}

func newIntegrationEndpointServer(t *testing.T, runner migration.Runner) (http.Handler, catalog.Project) {
	t.Helper()
	root := t.TempDir()
	store := catalog.NewStore()
	project, err := store.ImportProject(catalog.ProjectInput{Name: "integration-project", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	handler := newServer(store, nil, codexrouter.NewService(codexrouter.DefaultConfig()))
	if runner != nil {
		server, ok := handler.(*Server)
		if !ok {
			t.Fatalf("server type = %T", handler)
		}
		server.migrator = migration.NewMigrator(migration.MigratorOptions{Runner: runner, StateDir: t.TempDir()})
	}
	return handler, project
}

// A project imported into Nexus gets graphify's official assistant integration through this
// endpoint. It replaced the CodeGraph ensure endpoint in the import flow.
func TestProjectGraphifyIntegrationEndpoint(t *testing.T) {
	runner := &recordingIntegrationRunner{}
	server, project := newIntegrationEndpointServer(t, runner)

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/graphify/integration", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected success, got %d: %s", response.Code, response.Body.String())
	}
	var result migration.MigrateResult
	decodeJSON(t, response, &result)
	var ids []string
	for _, step := range result.Steps {
		if step.Status != "ok" {
			t.Fatalf("step %#v", step)
		}
		ids = append(ids, step.ID)
	}
	wantIDs := "integration-claude,integration-codex,integration-opencode,integration-git-hooks"
	if strings.Join(ids, ",") != wantIDs {
		t.Fatalf("steps = %v, want %s", ids, wantIDs)
	}
	wantCalls := "graphify claude install|graphify codex install|graphify opencode install|graphify hook install"
	if strings.Join(runner.calls, "|") != wantCalls {
		t.Fatalf("calls = %v, want %s", runner.calls, wantCalls)
	}
	for _, dir := range runner.dirs {
		if dir != project.LocalPath && dir != project.Path {
			t.Fatalf("installer ran in %q, want the project root %q", dir, project.Path)
		}
	}

	if get := requestJSON(t, server, http.MethodGet, "/api/projects/"+project.ID+"/graphify/integration", ""); get.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET must be rejected, got %d", get.Code)
	}
}

func TestProjectGraphifyIntegrationEndpointReportsInstallerFailure(t *testing.T) {
	runner := &recordingIntegrationRunner{failOn: "graphify opencode install"}
	server, project := newIntegrationEndpointServer(t, runner)

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/graphify/integration", "")
	if response.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "opencode install") {
		t.Fatalf("the failing installer must be named: %s", response.Body.String())
	}
	if strings.Contains(strings.Join(runner.calls, "|"), "hook install") {
		t.Fatalf("installers after the failing one must not run: %v", runner.calls)
	}
}

func TestProjectGraphifyIntegrationEndpointNeedsMigrator(t *testing.T) {
	server, project := newIntegrationEndpointServer(t, nil)
	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/graphify/integration", "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without a migrator, got %d", response.Code)
	}
}

// fileWritingIntegrationRunner reproduces the files graphify's installers write, so a failed
// install can be checked for leftovers. Its claude installer writes CLAUDE.md when that file
// already exists, matching graphify's own target selection.
type fileWritingIntegrationRunner struct {
	mu     sync.Mutex
	calls  []string
	failOn string
}

func (r *fileWritingIntegrationRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := strings.TrimSpace(name + " " + strings.Join(args, " "))
	r.calls = append(r.calls, call)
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
	switch call {
	case "graphify claude install":
		target := "AGENTS.md"
		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
			target = "CLAUDE.md"
		}
		if err := addSection(target); err != nil {
			return nil, err
		}
		if err := write(".claude/settings.json", "{\"hooks\":{}}\n"); err != nil {
			return nil, err
		}
	case "graphify codex install":
		if err := addSection("AGENTS.md"); err != nil {
			return nil, err
		}
		if err := write(".codex/hooks.json", "{\"hooks\":{}}\n"); err != nil {
			return nil, err
		}
	case "graphify opencode install":
		if err := addSection("AGENTS.md"); err != nil {
			return nil, err
		}
		if err := write(".opencode/plugins/graphify.js", "// graphify OpenCode plugin\n"); err != nil {
			return nil, err
		}
	case "graphify hook install":
		// Write the hooks first so a failure here still has something to roll back.
		if err := write(".gitattributes", "graphify-out/graph.json merge=graphify\n"); err != nil {
			return nil, err
		}
		if err := write(".git/hooks/post-commit", "# graphify-hook-start\n"); err != nil {
			return nil, err
		}
	case "graphify hook uninstall":
		for _, relative := range []string{".gitattributes", ".git/hooks/post-commit"} {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(relative))); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	if call == r.failOn {
		return []byte("boom"), errors.New("injected failure")
	}
	return []byte("ok"), nil
}

func (r *fileWritingIntegrationRunner) hasCall(call string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, recorded := range r.calls {
		if recorded == call {
			return true
		}
	}
	return false
}

func integrationProjectRoot(project catalog.Project) string {
	if project.LocalPath != "" {
		return project.LocalPath
	}
	return project.Path
}

// A failed installer must not leave the files written by the installers that already ran. The
// endpoint snapshots and restores them, including CLAUDE.md, which graphify's claude installer
// prefers over AGENTS.md when it already exists.
func TestProjectGraphifyIntegrationEndpointRollsBackFailedInstall(t *testing.T) {
	runner := &fileWritingIntegrationRunner{failOn: "graphify opencode install"}
	server, project := newIntegrationEndpointServer(t, runner)
	root := integrationProjectRoot(project)
	original := "# Project rules\n\nKeep this line.\n"
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/graphify/integration", "")
	if response.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", response.Code, response.Body.String())
	}

	data, err := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if err != nil || string(data) != original {
		t.Fatalf("CLAUDE.md was not restored: %q err=%v", data, err)
	}
	for _, relative := range []string{
		"AGENTS.md", ".claude/settings.json", ".codex/hooks.json", ".opencode/plugins/graphify.js",
	} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); !os.IsNotExist(statErr) {
			t.Fatalf("%s left behind after rollback, err=%v", relative, statErr)
		}
	}
	if runner.hasCall("graphify hook uninstall") {
		t.Fatal("hooks were not installed yet, uninstall must not run")
	}
}

// A partial `graphify hook install` is undone with the official uninstall command plus the
// snapshot, so .gitattributes and the hooks do not survive a failed import.
func TestProjectGraphifyIntegrationEndpointRollsBackHookFailure(t *testing.T) {
	runner := &fileWritingIntegrationRunner{failOn: "graphify hook install"}
	server, project := newIntegrationEndpointServer(t, runner)
	root := integrationProjectRoot(project)

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/graphify/integration", "")
	if response.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", response.Code, response.Body.String())
	}

	for _, relative := range []string{
		"AGENTS.md", ".claude/settings.json", ".codex/hooks.json", ".opencode/plugins/graphify.js",
		".gitattributes", ".git/hooks/post-commit",
	} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); !os.IsNotExist(statErr) {
			t.Fatalf("%s left behind after rollback, err=%v", relative, statErr)
		}
	}
	if !runner.hasCall("graphify hook uninstall") {
		t.Fatalf("a partially installed hook must be uninstalled: %v", runner.calls)
	}
}

func TestRetiredCodeGraphEnsureEndpointIsGone(t *testing.T) {
	server, project := newIntegrationEndpointServer(t, &recordingIntegrationRunner{})
	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/codegraph/ensure", "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("the CodeGraph endpoint is retired, got %d", response.Code)
	}
}

func TestProjectMigrateEndpointForwardsRegisteredProjectType(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	root := t.TempDir()
	// Root has a .csproj without top-level Assets/ProjectSettings (e.g., Unity UPM package):
	// migration must honor the project's registered projectType ("unity") rather than falling back to dotnet.
	if err := os.WriteFile(filepath.Join(root, "Package.csproj"), []byte("<Project />\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := catalog.NewStore()
	project, err := store.ImportProject(catalog.ProjectInput{
		Name:        "unity-upm-package",
		Path:        root,
		ProjectType: catalog.TemplateProjectTypeUnity,
	})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	var seenTypes []string
	runner := &migrateEndpointFakeRunner{}
	handler := newServer(store, nil, codexrouter.NewService(codexrouter.DefaultConfig()))
	server := handler.(*Server)
	server.migrator = migration.NewMigrator(migration.MigratorOptions{
		Runner:   runner,
		StateDir: t.TempDir(),
		PreviewInit: func(input catalog.TemplateInitializationInput) (catalog.TemplateInitializationPreview, error) {
			seenTypes = append(seenTypes, input.ProjectType)
			return catalog.PreviewTemplateInitialization(input)
		},
		ApplyInit: func(input catalog.TemplateInitializationInput) (catalog.TemplateInitializationResult, error) {
			seenTypes = append(seenTypes, input.ProjectType)
			return catalog.ApplyTemplateInitialization(input)
		},
	})

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/migrate", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String())
	}
	if len(seenTypes) == 0 {
		t.Fatal("expected PreviewInit/ApplyInit to be called")
	}
	for _, got := range seenTypes {
		if got != catalog.TemplateProjectTypeUnity {
			t.Fatalf("migrate passed projectType = %q, want %q (all=%v)", got, catalog.TemplateProjectTypeUnity, seenTypes)
		}
	}
}

type migrateEndpointFakeRunner struct{}

func (migrateEndpointFakeRunner) Run(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	switch name {
	case "git":
		return []byte("true"), nil
	case "python", "python3":
		return []byte("Python 3.12.1"), nil
	case "graphify-mcp":
		return []byte("usage"), errors.New("exit status 2")
	case "graphify":
		if len(args) > 0 && args[0] == "update" {
			target := filepath.Join(dir, "graphify-out", "graph.json")
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(target, []byte("{}\n"), 0o644); err != nil {
				return nil, err
			}
		}
		return []byte("graphify 0.9.123"), nil
	default:
		return nil, errors.New("unexpected command " + name)
	}
}
