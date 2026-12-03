package knowledgesync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/projectjobs"
)

const (
	// GraphBuildLimitEnv overrides how long one `graphify update` may run, as a Go duration
	// ("30m", "1h"). Large repositories need it for the first full build.
	GraphBuildLimitEnv = "NEXUS_GRAPH_BUILD_LIMIT"
	// DefaultGraphBuildLimit is deliberately generous. A Unity-scale repository extracted 4105
	// source files into ~100k graph nodes in 5m36s, and a three-minute cap killed exactly such
	// projects part-way through the first build.
	DefaultGraphBuildLimit = 30 * time.Minute
	graphifyStatusTimeout  = 30 * time.Second
	graphifyInstallReason  = "graphify 未安装，需要 Python 3.11.5 至 3.14"
)

// GraphBuildLimit reports how long a graphify update may run, honouring GraphBuildLimitEnv.
// An unparsable or non-positive value falls back to DefaultGraphBuildLimit.
func GraphBuildLimit() time.Duration {
	if value := strings.TrimSpace(os.Getenv(GraphBuildLimitEnv)); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil && parsed > 0 {
			return parsed
		}
	}
	return DefaultGraphBuildLimit
}

type GraphStatus struct {
	Installed   bool   `json:"installed"`
	Version     string `json:"version,omitempty"`
	GraphPath   string `json:"graphPath,omitempty"`
	RefreshedAt string `json:"refreshedAt,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type StructureGraphClient interface {
	Status(projectRoot string) GraphStatus
	Refresh(ctx context.Context, projectRoot string) (GraphStatus, error)
}

type GraphifyCommandRunner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

type ExecGraphifyRunner struct{}

func (ExecGraphifyRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "graphify", args...)
	command.Dir = dir
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("graphify %s: %w: %s", strings.Join(args, " "), err, boundedText(stderr.String(), 2000))
	}
	return stdout.Bytes(), nil
}

type GraphifyCLI struct {
	Runner   GraphifyCommandRunner
	Timeout  time.Duration
	LookPath func() (string, error)
}

func NewGraphifyCLI() StructureGraphClient {
	return &GraphifyCLI{Runner: ExecGraphifyRunner{}, Timeout: GraphBuildLimit()}
}

func (c *GraphifyCLI) Status(projectRoot string) GraphStatus {
	absolute, err := filepath.Abs(strings.TrimSpace(projectRoot))
	if err != nil {
		absolute = strings.TrimSpace(projectRoot)
	}
	status := GraphStatus{GraphPath: filepath.Join(absolute, "graphify-out", "graph.json")}
	executable, lookupErr := c.lookup()
	if lookupErr != nil || executable == "" {
		status.Reason = graphifyInstallReason
		return status
	}
	status.Installed = true
	versionContext, cancel := context.WithTimeout(context.Background(), graphifyStatusTimeout)
	defer cancel()
	if output, err := c.runner().Run(versionContext, absolute, "--version"); err == nil {
		if line := strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0]); line != "" {
			status.Version = line
		}
	}
	if info, err := os.Stat(status.GraphPath); err == nil {
		status.RefreshedAt = info.ModTime().UTC().Format(time.RFC3339)
	}
	return status
}

var (
	graphifyRefreshMu      sync.Mutex
	graphifyRefreshRunning = map[string]bool{}
)

func (c *GraphifyCLI) Refresh(ctx context.Context, projectRoot string) (GraphStatus, error) {
	absolute, err := filepath.Abs(strings.TrimSpace(projectRoot))
	if err != nil {
		return GraphStatus{}, err
	}
	graphifyRefreshMu.Lock()
	if graphifyRefreshRunning[absolute] {
		graphifyRefreshMu.Unlock()
		return c.Status(absolute), nil
	}
	graphifyRefreshRunning[absolute] = true
	graphifyRefreshMu.Unlock()
	defer func() {
		graphifyRefreshMu.Lock()
		delete(graphifyRefreshRunning, absolute)
		graphifyRefreshMu.Unlock()
	}()

	// Check installation without Status: its version probe starts Python, and Status runs once after the update.
	if executable, lookupErr := c.lookup(); lookupErr != nil || executable == "" {
		return GraphStatus{GraphPath: filepath.Join(absolute, "graphify-out", "graph.json"), Reason: graphifyInstallReason},
			fmt.Errorf("%s", graphifyInstallReason)
	}
	refreshContext, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	if _, err := c.runner().Run(refreshContext, absolute, "update", "."); err != nil {
		if errors.Is(refreshContext.Err(), context.DeadlineExceeded) {
			return c.Status(absolute), fmt.Errorf("graphify update timed out after %s (raise %s for large repositories)", c.timeout(), GraphBuildLimitEnv)
		}
		return c.Status(absolute), err
	}
	return c.Status(absolute), nil
}

func (c *GraphifyCLI) timeout() time.Duration {
	if c.Timeout <= 0 {
		return DefaultGraphBuildLimit
	}
	return c.Timeout
}

func (c *GraphifyCLI) runner() GraphifyCommandRunner {
	if c.Runner == nil {
		return ExecGraphifyRunner{}
	}
	return c.Runner
}

func (c *GraphifyCLI) lookup() (string, error) {
	if c.LookPath != nil {
		return c.LookPath()
	}
	return exec.LookPath("graphify")
}

type graphRefreshCall struct {
	done   chan struct{}
	status GraphStatus
	err    error
}

// RefreshGraph refreshes the existing graphify graph after a commit. It is
// read-only with respect to the repository and never builds a missing graph.
func (s *Service) RefreshGraph(ctx context.Context, request ProjectRequest) (GraphStatus, error) {
	if err := validateProjectRequest(request); err != nil {
		return GraphStatus{}, err
	}
	graphPath := filepath.Join(request.ProjectRoot, "graphify-out", "graph.json")
	if _, err := os.Stat(graphPath); err != nil {
		if os.IsNotExist(err) {
			if s.graphify == nil {
				return GraphStatus{GraphPath: graphPath, Reason: graphifyInstallReason}, nil
			}
			return s.graphify.Status(request.ProjectRoot), nil
		}
		return GraphStatus{}, err
	}
	if s.graphify == nil {
		return GraphStatus{GraphPath: graphPath, Reason: graphifyInstallReason}, fmt.Errorf("%s", graphifyInstallReason)
	}

	key := request.ProjectRoot
	s.graphRefreshMu.Lock()
	if call := s.graphRefresh[key]; call != nil {
		s.graphRefreshMu.Unlock()
		select {
		case <-call.done:
			return call.status, call.err
		case <-ctx.Done():
			return call.status, ctx.Err()
		}
	}
	call := &graphRefreshCall{done: make(chan struct{})}
	s.graphRefresh[key] = call
	s.graphRefreshMu.Unlock()

	refreshContext, cancel := context.WithTimeout(ctx, GraphBuildLimit())
	status, err := s.graphify.Refresh(refreshContext, request.ProjectRoot)
	cancel()
	if err != nil {
		status.Reason = boundedText(err.Error(), 500)
	}
	call.status = status
	call.err = err
	close(call.done)
	s.graphRefreshMu.Lock()
	delete(s.graphRefresh, key)
	s.graphRefreshMu.Unlock()
	if err != nil {
		log.Printf("[knowledge-graph] refresh project=%s status=failed error=%q", request.ProjectID, boundedText(err.Error(), 500))
		return status, err
	}
	log.Printf("[knowledge-graph] refresh project=%s status=refreshed graph=%s refreshed_at=%s", request.ProjectID, status.GraphPath, status.RefreshedAt)
	return status, nil
}

// graphifyGitHookMarker opens the block graphify writes into .git/hooks/post-commit.
const graphifyGitHookMarker = "# graphify-hook-start"

// GraphifyGitHooksInstalled reports whether graphify's own git hooks are installed in the
// project. They rebuild the graph on commit, checkout, merge and rewrite. A project whose
// .git is a file (a worktree) is reported as not installed, which only means the commit-triggered
// refresh keeps running.
func GraphifyGitHooksInstalled(projectRoot string) bool {
	data, err := os.ReadFile(filepath.Join(projectRoot, ".git", "hooks", "post-commit"))
	return err == nil && strings.Contains(string(data), graphifyGitHookMarker)
}

// GraphRefreshJob adapts RefreshGraph to the commit-triggered watcher and
// records one graph history entry for every run. When graphify's git hooks are installed they
// already rebuild the graph for the same commit, so the job records a skip instead of building twice.
func GraphRefreshJob(service *Service, history *projectjobs.History) projectjobs.Job {
	return func(ctx context.Context, project projectjobs.ProjectRef, head string) error {
		entry := projectjobs.HistoryEntry{Kind: "graph", Commit: head, At: time.Now()}
		if GraphifyGitHooksInstalled(project.Root) {
			entry.OK = true
			entry.Summary = "graph refresh skipped: graphify git hooks rebuild the graph on commit"
			if history != nil {
				history.Record(project.ID, entry)
			}
			return nil
		}
		status, err := service.RefreshGraph(ctx, ProjectRequest{ProjectID: project.ID, ProjectRoot: project.Root})
		switch {
		case err != nil:
			entry.OK = false
			entry.Summary = "graph refresh failed"
			entry.Reason = boundedText(err.Error(), 500)
			if ctx.Err() != nil {
				entry.Reason = "interrupted by a newer commit: " + entry.Reason
			}
		case status.RefreshedAt != "":
			entry.OK = true
			entry.Summary = "graph refreshed at " + status.RefreshedAt
		default:
			entry.OK = true
			entry.Summary = "graph refresh skipped: graph not built"
		}
		if history != nil {
			history.Record(project.ID, entry)
		}
		return err
	}
}
