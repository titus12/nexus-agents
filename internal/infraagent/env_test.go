package infraagent

import (
	"strings"
	"testing"
)

func TestScrubbedEnvKeepsOnlyAllowlistedVariables(t *testing.T) {
	environ := []string{
		"PATH=/usr/bin", `Path=C:\Windows`, `SystemRoot=C:\Windows`, "HTTPS_PROXY=http://proxy:8080", `TEMP=C:\Temp`,
		"WINKY_API_KEY=super-secret", "GITHUB_TOKEN=ghp_x", "AWS_SECRET_ACCESS_KEY=aws", "OPENAI_API_KEY=sk-x",
		"NPM_TOKEN=npm", `USERPROFILE=C:\Users\me`, "RANDOM_THING=1", "PASSWORD=pw",
	}
	env := ScrubbedEnv(environ, true)
	joined := strings.Join(env, "\n")
	for _, secret := range []string{"super-secret", "ghp_x", "=aws", "sk-x", "=npm", "=pw", "RANDOM_THING"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("scrubbed environment leaked %q:\n%s", secret, joined)
		}
	}
	for _, want := range []string{"PATH=/usr/bin", `SystemRoot=C:\Windows`, "HTTPS_PROXY=http://proxy:8080", `USERPROFILE=C:\Users\me`, "GIT_TERMINAL_PROMPT=0"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("scrubbed environment is missing %q:\n%s", want, joined)
		}
	}
}

func TestScrubbedEnvIsCaseSensitiveOffWindows(t *testing.T) {
	env := ScrubbedEnv([]string{"path=/should/not/count", "PATH=/usr/bin", "home=/h"}, false)
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "should/not/count") || strings.Contains(joined, "home=/h") {
		t.Fatalf("environment = %v", env)
	}
	if !strings.Contains(joined, "PATH=/usr/bin") {
		t.Fatalf("environment = %v", env)
	}
}
