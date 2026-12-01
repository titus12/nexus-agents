package knowledgesync

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	graphifyTimeout       = 180 * time.Second
	graphifyStatusTimeout = 30 * time.Second
	graphifyInstallReason = "graphify 未安装，需要 Python 3.11.5 至 3.14"
)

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
	return &GraphifyCLI{Runner: ExecGraphifyRunner{}, Timeout: graphifyTimeout}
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
		return c.Status(absolute), err
	}
	return c.Status(absolute), nil
}

func (c *GraphifyCLI) timeout() time.Duration {
	if c.Timeout <= 0 {
		return graphifyTimeout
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
