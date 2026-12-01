package infraagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxSteps       = 25
	defaultCommandTimeout = 8 * time.Minute
	defaultTotalTimeout   = 20 * time.Minute
	defaultMaxOutputBytes = 6000
	factsTimeout          = 20 * time.Second
	maxJobLines           = 2000
	maxLineBytes          = 2000
	maxRetainedJobs       = 20
)

// ErrBusy is returned when another LLM install is still running.
var ErrBusy = errors.New("已有一个 LLM 安装任务正在运行，请等它结束或先取消")

// Registration is handed to the registry once Nexus verified the installed executable.
type Registration struct {
	GitHubURL   string
	FullName    string
	RepoID      int64
	Description string
	Executable  string
	Summary     string
	Commands    []string
	LogPath     string
}

// JobSnapshot is the polled view of one install job. Lines starts at the requested offset.
type JobSnapshot struct {
	ID         string   `json:"id"`
	GitHubURL  string   `json:"githubUrl"`
	FullName   string   `json:"fullName"`
	Model      string   `json:"model"`
	Status     string   `json:"status"` // running | succeeded | failed | cancelled
	Error      string   `json:"error,omitempty"`
	Executable string   `json:"executable,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Steps      int      `json:"steps"`
	StartedAt  string   `json:"startedAt"`
	EndedAt    string   `json:"endedAt,omitempty"`
	LogPath    string   `json:"logPath,omitempty"`
	Lines      []string `json:"lines"`
	NextLine   int      `json:"nextLine"`
	Item       any      `json:"item,omitempty"`
}

// LLMStatus tells the UI whether LLM installs are available without exposing the key.
type LLMStatus struct {
	Configured bool   `json:"configured"`
	Model      string `json:"model,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// ManagerOptions wires the manager to the LLM, the host and the registry.
type ManagerOptions struct {
	LLM          func() (LLMSettings, error)
	NewChat      func(LLMSettings) ChatClient
	Executor     CommandExecutor
	Facts        func(ctx context.Context, rawURL string) (RepoFacts, error)
	Verify       Verifier
	Register     func(Registration) (any, error)
	WorkRoot     string
	LogDir       string
	Environ      func() []string
	Platform     string
	Config       Config
	TotalTimeout time.Duration
	Now          func() time.Time
}

type job struct {
	snapshot  JobSnapshot
	lines     []string
	dropped   int
	cancel    context.CancelFunc
	cancelled bool
	done      chan struct{}
}

// Manager runs at most one LLM install at a time and keeps recent jobs for polling.
type Manager struct {
	opts      ManagerOptions
	mu        sync.Mutex
	jobs      map[string]*job
	order     []string
	runningID string
}

func NewManager(options ManagerOptions) *Manager {
	if options.Platform == "" {
		options.Platform = runtime.GOOS
	}
	if options.Environ == nil {
		options.Environ = os.Environ
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Executor == nil {
		options.Executor = ShellExecutor{}
	}
	if options.Config.MaxSteps <= 0 {
		options.Config.MaxSteps = defaultMaxSteps
	}
	if options.Config.CommandTimeout <= 0 {
		options.Config.CommandTimeout = defaultCommandTimeout
	}
	if options.Config.MaxOutputBytes <= 0 {
		options.Config.MaxOutputBytes = defaultMaxOutputBytes
	}
	if options.TotalTimeout <= 0 {
		options.TotalTimeout = defaultTotalTimeout
	}
	return &Manager{opts: options, jobs: map[string]*job{}}
}

// LLMStatus reports whether an LLM is configured; it never returns the key.
func (m *Manager) LLMStatus() LLMStatus {
	settings, err := m.opts.LLM()
	if err != nil {
		return LLMStatus{Reason: err.Error()}
	}
	return LLMStatus{Configured: true, Model: settings.Model}
}

// Start begins an LLM install of the repository. It returns ErrBusy while another job runs.
func (m *Manager) Start(rawURL string) (JobSnapshot, error) {
	settings, err := m.opts.LLM()
	if err != nil {
		return JobSnapshot{}, err
	}
	m.mu.Lock()
	if m.runningID != "" {
		m.mu.Unlock()
		return JobSnapshot{}, ErrBusy
	}
	m.runningID = "pending"
	m.mu.Unlock()

	factsCtx, cancelFacts := context.WithTimeout(context.Background(), factsTimeout)
	facts, err := m.opts.Facts(factsCtx, rawURL)
	cancelFacts()
	if err != nil {
		m.mu.Lock()
		m.runningID = ""
		m.mu.Unlock()
		return JobSnapshot{}, err
	}

	now := m.opts.Now()
	id := fmt.Sprintf("agent-%s-%s", now.Format("20060102T150405"), randomSuffix())
	logPath := ""
	if m.opts.LogDir != "" {
		logPath = filepath.Join(m.opts.LogDir, id+".log")
	}
	current := &job{
		snapshot: JobSnapshot{
			ID: id, GitHubURL: facts.GitHubURL, FullName: facts.FullName, Model: settings.Model,
			Status: "running", StartedAt: now.Format(time.RFC3339), LogPath: logPath, Lines: []string{},
		},
		done: make(chan struct{}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.opts.TotalTimeout)
	current.cancel = cancel

	m.mu.Lock()
	m.jobs[id] = current
	m.order = append(m.order, id)
	m.runningID = id
	m.evictLocked()
	snapshot := current.snapshot
	m.mu.Unlock()

	go m.run(ctx, current, settings, facts)
	return snapshot, nil
}

func (m *Manager) run(ctx context.Context, current *job, settings LLMSettings, facts RepoFacts) {
	defer func() {
		m.mu.Lock()
		if m.runningID == current.snapshot.ID {
			m.runningID = ""
		}
		m.mu.Unlock()
		close(current.done)
	}()
	defer current.cancel()

	var logFile *os.File
	if current.snapshot.LogPath != "" {
		if err := os.MkdirAll(filepath.Dir(current.snapshot.LogPath), 0o755); err == nil {
			if file, err := os.OpenFile(current.snapshot.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				logFile = file
				defer file.Close()
			}
		}
	}
	redact := func(line string) string {
		if key := strings.TrimSpace(settings.APIKey); key != "" {
			line = strings.ReplaceAll(line, key, "***")
		}
		if len(line) > maxLineBytes {
			line = strings.ToValidUTF8(line[:maxLineBytes], "") + "…"
		}
		return line
	}
	logLine := func(line string) {
		line = redact(line)
		m.mu.Lock()
		current.lines = append(current.lines, line)
		if len(current.lines) > maxJobLines {
			current.lines = current.lines[1:]
			current.dropped++
		}
		m.mu.Unlock()
		if logFile != nil {
			fmt.Fprintf(logFile, "%s %s\n", m.opts.Now().Format("15:04:05"), line)
		}
	}
	logLine(fmt.Sprintf("[start] %s model=%s platform=%s", facts.GitHubURL, settings.Model, m.opts.Platform))

	workDir := filepath.Join(m.opts.WorkRoot, current.snapshot.ID)
	_ = os.MkdirAll(workDir, 0o755)
	config := m.opts.Config
	config.WorkDir = workDir
	config.Platform = m.opts.Platform
	config.Environ = ScrubbedEnv(m.opts.Environ(), m.opts.Platform == "windows")

	outcome, err := Run(ctx, config, m.opts.NewChat(settings), m.opts.Executor, facts, m.opts.Verify, logLine)

	status, message := "succeeded", ""
	var item any
	switch {
	case err == nil:
		registration := Registration{
			GitHubURL: facts.GitHubURL, FullName: facts.FullName, RepoID: facts.RepoID, Description: facts.Description,
			Executable: outcome.Executable, Summary: outcome.Summary, Commands: outcome.Commands, LogPath: current.snapshot.LogPath,
		}
		registered, registerErr := m.opts.Register(registration)
		if registerErr != nil {
			status, message = "failed", "安装已验证，但登记失败: "+registerErr.Error()
		} else {
			item = registered
		}
	case m.wasCancelled(current):
		status, message = "cancelled", "已取消"
	case errors.Is(err, context.DeadlineExceeded):
		status, message = "failed", fmt.Sprintf("超过总时限 %s", m.opts.TotalTimeout)
	default:
		status, message = "failed", err.Error()
	}
	logLine(fmt.Sprintf("[end] %s %s", status, message))

	m.mu.Lock()
	current.snapshot.Status = status
	current.snapshot.Error = redact(message)
	current.snapshot.Steps = outcome.Steps
	current.snapshot.EndedAt = m.opts.Now().Format(time.RFC3339)
	if status == "succeeded" {
		current.snapshot.Executable = outcome.Executable
		current.snapshot.Summary = outcome.Summary
		current.snapshot.Item = item
	}
	m.mu.Unlock()
}

func (m *Manager) wasCancelled(current *job) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return current.cancelled
}

// Get returns the job with its log lines from offset since (an absolute line number).
func (m *Manager) Get(id string, since int) (JobSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.jobs[id]
	if !ok {
		return JobSnapshot{}, false
	}
	snapshot := current.snapshot
	total := current.dropped + len(current.lines)
	if since < current.dropped {
		since = current.dropped
	}
	if since > total {
		since = total
	}
	snapshot.Lines = append([]string{}, current.lines[since-current.dropped:]...)
	snapshot.NextLine = total
	return snapshot, true
}

// Cancel asks a running job to stop; it reports whether the job exists.
func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	current, ok := m.jobs[id]
	if ok && current.snapshot.Status == "running" {
		current.cancelled = true
		cancel := current.cancel
		m.mu.Unlock()
		cancel()
		return true
	}
	m.mu.Unlock()
	return ok
}

// Done returns a channel closed when the job has finished; unknown jobs return a closed channel.
func (m *Manager) Done(id string) <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.jobs[id]; ok {
		return current.done
	}
	closed := make(chan struct{})
	close(closed)
	return closed
}

func (m *Manager) evictLocked() {
	for len(m.order) > maxRetainedJobs {
		oldest := m.order[0]
		if oldest == m.runningID {
			break
		}
		delete(m.jobs, oldest)
		m.order = m.order[1:]
	}
}

func randomSuffix() string {
	buffer := make([]byte, 3)
	if _, err := rand.Read(buffer); err != nil {
		return "000000"
	}
	return hex.EncodeToString(buffer)
}
