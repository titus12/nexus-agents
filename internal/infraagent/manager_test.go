package infraagent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type managerHarness struct {
	manager     *Manager
	executor    *fakeExecutor
	chat        *scriptedChat
	registered  []Registration
	registerErr error
	mu          sync.Mutex
	logDir      string
}

func newManagerHarness(t *testing.T, replies []Message) *managerHarness {
	t.Helper()
	h := &managerHarness{executor: &fakeExecutor{}, chat: &scriptedChat{replies: replies}, logDir: t.TempDir()}
	h.manager = NewManager(ManagerOptions{
		LLM: func() (LLMSettings, error) {
			return LLMSettings{Model: "deepseek-test", BaseURL: "https://llm.example/v1", APIKey: "sk-secret-key"}, nil
		},
		NewChat:  func(LLMSettings) ChatClient { return h.chat },
		Executor: h.executor,
		Facts: func(_ context.Context, rawURL string) (RepoFacts, error) {
			facts := testFacts()
			facts.RepoID = 1200597263
			return facts, nil
		},
		Verify: func(_ context.Context, executable string) (string, error) {
			if executable == "ghost" {
				return "", errors.New("not found")
			}
			return executable + " 1.0", nil
		},
		Register: func(registration Registration) (any, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.registered = append(h.registered, registration)
			if h.registerErr != nil {
				return nil, h.registerErr
			}
			return map[string]string{"id": "graphify"}, nil
		},
		WorkRoot: t.TempDir(),
		LogDir:   h.logDir,
		Environ:  func() []string { return []string{"PATH=/bin", "WINKY_API_KEY=sk-secret-key"} },
		Platform: "windows",
		Config:   Config{MaxSteps: 5, CommandTimeout: time.Second, MaxOutputBytes: 500},
	})
	return h
}

func waitDone(t *testing.T, manager *Manager, id string) JobSnapshot {
	t.Helper()
	select {
	case <-manager.Done(id):
	case <-time.After(10 * time.Second):
		t.Fatal("the job did not finish")
	}
	snapshot, ok := manager.Get(id, 0)
	if !ok {
		t.Fatal("job disappeared")
	}
	return snapshot
}

func TestManagerRunsAJobRegistersItAndKeepsAnAuditLog(t *testing.T) {
	h := newManagerHarness(t, []Message{toolReply(runCommandCall("1", "uv tool install graphifyy")), toolReply(finishCall("2", "graphify"))})

	started, err := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" || started.Model != "deepseek-test" || started.FullName != "Graphify-Labs/graphify" {
		t.Fatalf("started = %#v", started)
	}
	snapshot := waitDone(t, h.manager, started.ID)
	if snapshot.Status != "succeeded" || snapshot.Executable != "graphify" || snapshot.Item == nil {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if len(h.registered) != 1 {
		t.Fatalf("registered = %#v", h.registered)
	}
	registration := h.registered[0]
	if registration.Executable != "graphify" || registration.RepoID != 1200597263 || len(registration.Commands) != 1 || registration.LogPath == "" {
		t.Fatalf("registration = %#v", registration)
	}
	logData, err := os.ReadFile(registration.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "uv tool install graphifyy") {
		t.Fatalf("the audit log must contain the executed commands:\n%s", logData)
	}
	if strings.Contains(string(logData), "sk-secret-key") {
		t.Fatal("the API key must never be written to the log")
	}
	if filepath.Dir(registration.LogPath) != h.logDir {
		t.Fatalf("log path = %s", registration.LogPath)
	}
}

func TestManagerGivesCommandsOnlyTheScrubbedEnvironment(t *testing.T) {
	h := newManagerHarness(t, []Message{toolReply(runCommandCall("1", "uv --version")), toolReply(finishCall("2", "graphify"))})
	started, err := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, h.manager, started.ID)
	for _, env := range h.executor.envs {
		if strings.Contains(strings.Join(env, "\n"), "sk-secret-key") {
			t.Fatalf("the API key reached a command environment: %v", env)
		}
	}
}

func TestManagerDoesNotRegisterWhenVerificationNeverSucceeds(t *testing.T) {
	replies := []Message{}
	for i := 0; i < 5; i++ {
		replies = append(replies, toolReply(finishCall("f", "ghost")))
	}
	h := newManagerHarness(t, replies)
	started, err := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := waitDone(t, h.manager, started.ID)
	if snapshot.Status != "failed" || snapshot.Error == "" || len(h.registered) != 0 {
		t.Fatalf("snapshot = %#v, registered = %v", snapshot, h.registered)
	}
}

func TestManagerReportsRegistrationFailures(t *testing.T) {
	h := newManagerHarness(t, []Message{toolReply(finishCall("1", "graphify"))})
	h.registerErr = errors.New("registry is read-only")
	started, _ := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	snapshot := waitDone(t, h.manager, started.ID)
	if snapshot.Status != "failed" || !strings.Contains(snapshot.Error, "registry is read-only") {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestManagerAllowsOnlyOneRunningJob(t *testing.T) {
	release := make(chan struct{})
	h := newManagerHarness(t, []Message{toolReply(runCommandCall("1", "uv --version")), toolReply(finishCall("2", "graphify"))})
	h.executor.handle = func(string) (CommandResult, error) {
		<-release
		return CommandResult{Output: "ok"}, nil
	}
	first, err := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.manager.Start("https://github.com/o/r"); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	close(release)
	waitDone(t, h.manager, first.ID)
	h.chat.mu.Lock()
	h.chat.replies = []Message{toolReply(finishCall("3", "graphify"))}
	h.chat.mu.Unlock()
	if _, err := h.manager.Start("https://github.com/o/r"); err != nil {
		t.Fatalf("a new job must be accepted after the previous one ended: %v", err)
	}
}

func TestManagerCancelStopsTheJobWithoutRegistering(t *testing.T) {
	h := newManagerHarness(t, []Message{toolReply(runCommandCall("1", "uv --version")), toolReply(finishCall("2", "graphify"))})
	running := make(chan struct{})
	h.executor.handle = func(string) (CommandResult, error) {
		close(running)
		time.Sleep(200 * time.Millisecond)
		return CommandResult{Output: "ok"}, nil
	}
	started, _ := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	<-running
	if !h.manager.Cancel(started.ID) {
		t.Fatal("cancel must find the running job")
	}
	snapshot := waitDone(t, h.manager, started.ID)
	if snapshot.Status != "cancelled" || len(h.registered) != 0 {
		t.Fatalf("snapshot = %#v, registered = %v", snapshot, h.registered)
	}
	if h.manager.Cancel("no-such-job") {
		t.Fatal("cancelling an unknown job must report false")
	}
}

func TestManagerReturnsLogLinesIncrementally(t *testing.T) {
	h := newManagerHarness(t, []Message{toolReply(runCommandCall("1", "uv --version")), toolReply(finishCall("2", "graphify"))})
	started, _ := h.manager.Start("https://github.com/Graphify-Labs/graphify")
	full := waitDone(t, h.manager, started.ID)
	if len(full.Lines) < 3 || full.NextLine != len(full.Lines) {
		t.Fatalf("lines = %v next = %d", full.Lines, full.NextLine)
	}
	rest, ok := h.manager.Get(started.ID, 2)
	if !ok || len(rest.Lines) != len(full.Lines)-2 || rest.NextLine != full.NextLine {
		t.Fatalf("incremental = %#v", rest)
	}
	if _, ok := h.manager.Get("missing", 0); ok {
		t.Fatal("unknown job must not be found")
	}
}

func TestManagerRefusesToStartWithoutAnLLMKey(t *testing.T) {
	h := newManagerHarness(t, nil)
	h.manager.opts.LLM = func() (LLMSettings, error) {
		return LLMSettings{}, errors.New("未配置 LLM API 密钥（环境变量 WINKY_API_KEY）")
	}
	if _, err := h.manager.Start("https://github.com/Graphify-Labs/graphify"); err == nil || !strings.Contains(err.Error(), "WINKY_API_KEY") {
		t.Fatalf("err = %v", err)
	}
}

func TestLLMStatusNeverExposesTheKey(t *testing.T) {
	h := newManagerHarness(t, nil)
	status := h.manager.LLMStatus()
	if !status.Configured || status.Model != "deepseek-test" {
		t.Fatalf("status = %#v", status)
	}
	data, _ := json.Marshal(status)
	if strings.Contains(string(data), "sk-secret-key") {
		t.Fatalf("status leaked the key: %s", data)
	}
}
