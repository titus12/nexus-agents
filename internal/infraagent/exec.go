package infraagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const (
	maxCapturedOutput = 2 << 20
	waitDelay         = 3 * time.Second
)

// ShellExecutor runs commands through the platform shell (cmd.exe on Windows, sh elsewhere).
// Commands inherit exactly the environment they are given, never the Nexus process environment.
type ShellExecutor struct{}

func (ShellExecutor) Exec(ctx context.Context, command, workDir string, env []string) (CommandResult, error) {
	cmd := shellCommand(ctx, command)
	cmd.Dir = workDir
	cmd.Env = env
	buffer := &limitedBuffer{limit: maxCapturedOutput}
	cmd.Stdout = buffer
	cmd.Stderr = buffer
	// Children that outlive the shell can keep the output pipes open; do not wait for them forever.
	cmd.WaitDelay = waitDelay

	err := cmd.Run()
	result := CommandResult{Output: buffer.String()}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return result, ErrCommandTimeout
	case ctx.Err() != nil:
		return result, ctx.Err()
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		if errors.Is(err, exec.ErrWaitDelay) {
			return result, nil
		}
		return result, err
	}
	return result, nil
}

// limitedBuffer keeps the first limit bytes and counts what it had to drop.
type limitedBuffer struct {
	limit   int
	buffer  bytes.Buffer
	dropped int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	room := b.limit - b.buffer.Len()
	if room > len(data) {
		room = len(data)
	}
	if room > 0 {
		b.buffer.Write(data[:room])
	}
	b.dropped += len(data) - room
	return len(data), nil
}

func (b *limitedBuffer) String() string {
	if b.dropped > 0 {
		return b.buffer.String() + fmt.Sprintf("\n...[输出过长，已丢弃 %d 字节]", b.dropped)
	}
	return b.buffer.String()
}
