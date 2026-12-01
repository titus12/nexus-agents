package knowledgesync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeStructureGraph struct {
	mu           sync.Mutex
	refreshCalls int
	status       GraphStatus
	err          error
	delay        time.Duration
}

func (f *fakeStructureGraph) Status(string) GraphStatus {
	return f.status
}

func (f *fakeStructureGraph) Refresh(ctx context.Context, _ string) (GraphStatus, error) {
	f.mu.Lock()
	f.refreshCalls++
	delay := f.delay
	err := f.err
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return f.status, ctx.Err()
		}
	}
	if err != nil {
		return f.status, err
	}
	return f.status, nil
}

func (f *fakeStructureGraph) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refreshCalls
}

func TestGraphifyUnavailableNonFatal(t *testing.T) {
	t.Run("refresh-failure", func(t *testing.T) {
		project := initTestRepository(t)
		writeRepoFile(t, project, "cmd/server/main.go", "package main\n\nfunc main() {}\n")
		runGit(t, project, "add", ".")
		runGit(t, project, "commit", "-m", "initial")
		profile := DefaultProfile()
		profile.CodeGraph.Provider = CodeGraphProviderGraphify
		if err := SaveProfile(project, profile); err != nil {
			t.Fatal(err)
		}
		graphPath := filepath.Join(project, "graphify-out", "graph.json")
		if err := os.MkdirAll(filepath.Dir(graphPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(graphPath, []byte(`{"nodes":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		graphify := &fakeStructureGraph{status: GraphStatus{Installed: true}, err: context.DeadlineExceeded}
		service := NewService(ServiceOptions{
			Store: NewStateStore(t.TempDir()), Compiler: &fakeCompiler{}, Graphify: graphify,
		})
		result, err := service.InitializePreview(context.Background(), InitializeRequest{
			ProjectRequest: ProjectRequest{ProjectID: "p1", ProjectRoot: project},
		})
		if err != nil {
			t.Fatalf("sync must not fail when Graphify refresh fails: %v", err)
		}
		if result.Run.Status != "succeeded" {
			t.Fatalf("run status = %#v", result.Run)
		}
		warned := false
		for _, warning := range result.Run.Warnings {
			if strings.Contains(warning, "Graphify") {
				warned = true
			}
		}
		if !warned {
			t.Fatalf("run warnings must explain the Graphify failure: %#v", result.Run.Warnings)
		}
		if _, statErr := os.Stat(graphPath); statErr != nil {
			t.Fatalf("old graph must remain after a failed refresh: %v", statErr)
		}
		if graphify.calls() != 1 {
			t.Fatalf("expected exactly one refresh trigger, got %d", graphify.calls())
		}
	})

	t.Run("command-missing", func(t *testing.T) {
		client := &GraphifyCLI{LookPath: func() (string, error) { return "", errors.New("not found") }}
		status := client.Status(t.TempDir())
		if status.Installed {
			t.Fatalf("status = %#v", status)
		}
		if !strings.Contains(status.Reason, "Python 3.11.5") {
			t.Fatalf("missing install reason: %#v", status)
		}
	})
}

type blockingGraphifyRunner struct {
	mu      sync.Mutex
	updates int
	started chan struct{}
	release chan struct{}
}

func (b *blockingGraphifyRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "update" {
		b.mu.Lock()
		b.updates++
		b.mu.Unlock()
		select {
		case b.started <- struct{}{}:
		default:
		}
		<-b.release
		return []byte("updated"), nil
	}
	return []byte("graphify 0.9.99"), nil
}

func TestGraphifyRefreshesAreSingleFlightPerProject(t *testing.T) {
	runner := &blockingGraphifyRunner{started: make(chan struct{}, 4), release: make(chan struct{})}
	client := &GraphifyCLI{
		Runner:   runner,
		LookPath: func() (string, error) { return "graphify", nil },
	}
	project := t.TempDir()
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		_, _ = client.Refresh(context.Background(), project)
	}()
	<-runner.started
	go func() {
		defer wait.Done()
		_, _ = client.Refresh(context.Background(), project)
	}()
	time.Sleep(50 * time.Millisecond)
	close(runner.release)
	wait.Wait()
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.updates != 1 {
		t.Fatalf("expected one graphify update, got %d", runner.updates)
	}
}

func TestGraphifyStatusReportsGraphState(t *testing.T) {
	project := t.TempDir()
	graphPath := filepath.Join(project, "graphify-out", "graph.json")
	if err := os.MkdirAll(filepath.Dir(graphPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(graphPath, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	client := &GraphifyCLI{
		Runner:   &blockingGraphifyRunner{started: make(chan struct{}, 1), release: make(chan struct{})},
		LookPath: func() (string, error) { return "graphify", nil },
	}
	status := client.Status(project)
	if !status.Installed || status.Version != "graphify 0.9.99" || status.GraphPath != graphPath || status.RefreshedAt == "" {
		t.Fatalf("status = %#v", status)
	}
}

type countingGraphifyRunner struct {
	mu       sync.Mutex
	versions int
	updates  int
}

func (c *countingGraphifyRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(args) > 0 && args[0] == "update" {
		c.updates++
		return []byte("updated"), nil
	}
	c.versions++
	return []byte("graphify 0.9.99"), nil
}

func TestGraphifyRefreshProbesVersionOnce(t *testing.T) {
	runner := &countingGraphifyRunner{}
	client := &GraphifyCLI{Runner: runner, LookPath: func() (string, error) { return "graphify", nil }}
	if _, err := client.Refresh(context.Background(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.updates != 1 || runner.versions != 1 {
		t.Fatalf("updates=%d versions=%d, want 1 update and 1 version probe", runner.updates, runner.versions)
	}
}

func TestRefreshStructureGraphHonoursCancelledRun(t *testing.T) {
	graph := &fakeStructureGraph{}
	service := &Service{graphify: graph}
	profile := DefaultProfile()
	profile.CodeGraph.Provider = CodeGraphProviderGraphify
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	run := SyncRun{}
	service.refreshStructureGraph(cancelled, ProjectRequest{ProjectID: "p", ProjectRoot: t.TempDir()}, profile, &run)
	if graph.calls() != 0 {
		t.Fatalf("refresh ran %d times for a cancelled sync", graph.calls())
	}
}
