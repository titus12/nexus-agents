package projectjobs

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type HeadReader interface {
	Read(ctx context.Context, projectRoot string) (string, error)
}

type GitHeadReader struct {
	Timeout time.Duration
}

func (r GitHeadReader) Read(ctx context.Context, projectRoot string) (string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	readCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(readCtx, "git", "-C", projectRoot, "rev-parse", "HEAD")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w: %s", err, boundedText(stderr.String(), 512))
	}
	scanner := bufio.NewScanner(strings.NewReader(stdout.String()))
	if scanner.Scan() {
		value := strings.TrimSpace(scanner.Text())
		if value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("git rev-parse HEAD returned an empty revision")
}

func boundedText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}