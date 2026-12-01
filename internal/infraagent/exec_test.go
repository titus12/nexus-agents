package infraagent

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func childEnv() []string {
	return ScrubbedEnv(os.Environ(), runtime.GOOS == "windows")
}

func TestShellExecutorRunsACommandAndCapturesOutput(t *testing.T) {
	result, err := ShellExecutor{}.Exec(context.Background(), "echo hello-nexus", t.TempDir(), childEnv())
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || !strings.Contains(result.Output, "hello-nexus") {
		t.Fatalf("result = %#v", result)
	}
}

func TestShellExecutorReportsNonZeroExitCodes(t *testing.T) {
	result, err := ShellExecutor{}.Exec(context.Background(), "exit 3", t.TempDir(), childEnv())
	if err != nil {
		t.Fatalf("a failing command is a result, not an executor error: %v", err)
	}
	if result.ExitCode != 3 {
		t.Fatalf("exit code = %d", result.ExitCode)
	}
}

func TestShellExecutorDoesNotInheritVariablesThatWereNotPassed(t *testing.T) {
	t.Setenv("NEXUS_TEST_SECRET_VALUE", "do-not-leak")
	command := "echo value=%NEXUS_TEST_SECRET_VALUE%"
	if runtime.GOOS != "windows" {
		command = "echo value=$NEXUS_TEST_SECRET_VALUE"
	}
	result, err := ShellExecutor{}.Exec(context.Background(), command, t.TempDir(), childEnv())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Output, "do-not-leak") {
		t.Fatalf("the child saw a variable that was not on the allowlist: %q", result.Output)
	}
}

func TestShellExecutorRunsMultiLineCommandsInOrder(t *testing.T) {
	result, err := ShellExecutor{}.Exec(context.Background(), "echo first\necho second", t.TempDir(), childEnv())
	if err != nil {
		t.Fatal(err)
	}
	first := strings.Index(result.Output, "first")
	second := strings.Index(result.Output, "second")
	if first < 0 || second < first {
		t.Fatalf("output = %q", result.Output)
	}
}

func TestShellExecutorKillsCommandsThatExceedTheDeadline(t *testing.T) {
	command := "ping -n 30 127.0.0.1 > nul"
	if runtime.GOOS != "windows" {
		command = "sleep 30"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := ShellExecutor{}.Exec(ctx, command, t.TempDir(), childEnv())
	if !errors.Is(err, ErrCommandTimeout) {
		t.Fatalf("err = %v, want ErrCommandTimeout", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the command was not killed promptly: %s", elapsed)
	}
}
