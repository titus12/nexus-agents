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

func TestGraphBuildLimitFromEnv(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "default", value: "", want: DefaultGraphBuildLimit},
		{name: "duration", value: "45m", want: 45 * time.Minute},
		{name: "zero falls back", value: "0s", want: DefaultGraphBuildLimit},
		{name: "garbage falls back", value: "soon", want: DefaultGraphBuildLimit},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(GraphBuildLimitEnv, testCase.value)
			if got := GraphBuildLimit(); got != testCase.want {
				t.Fatalf("GraphBuildLimit() = %s, want %s", got, testCase.want)
			}
		})
	}
	if DefaultGraphBuildLimit < 10*time.Minute {
		t.Fatalf("DefaultGraphBuildLimit = %s, want at least 10m: a large first build takes minutes", DefaultGraphBuildLimit)
	}
}

// cancelAwareRunner fails only once its context ends, which is what a killed graphify looks like.
type cancelAwareRunner struct{}

func (cancelAwareRunner) Run(ctx context.Context, _ string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "update" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return []byte("graphify 0.9.99"), nil
}

func TestGraphifyRefreshReportsTimeout(t *testing.T) {
	client := &GraphifyCLI{
		Runner:   cancelAwareRunner{},
		LookPath: func() (string, error) { return "graphify", nil },
		Timeout:  20 * time.Millisecond,
	}
	_, err := client.Refresh(context.Background(), t.TempDir())
	if err == nil {
		t.Fatal("Refresh() error = nil, want a timeout")
	}
	for _, want := range []string{"timed out", GraphBuildLimitEnv} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to mention %q", err, want)
		}
	}
}
