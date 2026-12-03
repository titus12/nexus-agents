package knowledgesync

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var graphifyAffectedLine = regexp.MustCompile(`^- (.*?) \[(\w+)\] (.*?):L(\d+)`)

type expectedCaller struct {
	File   string `json:"file"`
	Symbol string `json:"symbol"`
}

type expectedTarget struct {
	Name    string           `json:"name"`
	Callers []expectedCaller `json:"callers"`
	Note    string           `json:"note"`
}

type callerExpectations struct {
	Targets []expectedTarget `json:"targets"`
}

func ensureGraphifyAvailable(t *testing.T) {
	t.Helper()
	if executable := strings.TrimSpace(os.Getenv("NEXUS_GRAPHIFY_BIN")); executable != "" {
		t.Setenv("PATH", filepath.Dir(executable)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if _, err := exec.LookPath("graphify"); err != nil {
		t.Skip("graphify is not installed; record this case as 未验证")
	}
}

func copyFixtureDirectory(t *testing.T, source, target string) {
	t.Helper()
	err := filepath.Walk(source, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		if relative == "." {
			return os.MkdirAll(target, 0o755)
		}
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(target, relative), 0o755)
		}
		data, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(target, relative), data, 0o644)
	})
	if err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
}

func refreshGraphifyFixture(t *testing.T, projectRoot string) {
	t.Helper()
	client := &GraphifyCLI{Runner: ExecGraphifyRunner{}, Timeout: DefaultGraphBuildLimit}
	refreshContext, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := client.Refresh(refreshContext, projectRoot); err != nil {
		t.Fatalf("graphify refresh: %v", err)
	}
}

func graphifyAffectedRaw(t *testing.T, projectRoot, name string) string {
	t.Helper()
	graphPath := filepath.Join(projectRoot, "graphify-out", "graph.json")
	runner := ExecGraphifyRunner{}
	runContext, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var lastOutput string
	for _, candidate := range []string{name + "()", "." + name + "()", name} {
		output, err := runner.Run(runContext, projectRoot, "affected", candidate, "--depth", "1", "--relation", "calls", "--graph", graphPath)
		text := string(output)
		if err != nil {
			lastOutput = text
			continue
		}
		if strings.Contains(text, "No unique node match") || strings.Contains(text, "No node match") {
			lastOutput = text
			continue
		}
		return text
	}
	return lastOutput
}

func parseAffectedCallers(output string) map[[2]string]bool {
	callers := map[[2]string]bool{}
	for _, line := range strings.Split(output, "\n") {
		match := graphifyAffectedLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		file := strings.ReplaceAll(match[3], "\\", "/")
		label := match[1]
		label = strings.TrimSuffix(label, "()")
		label = strings.TrimPrefix(label, ".")
		parts := strings.Split(label, ".")
		symbol := parts[len(parts)-1]
		callers[[2]string{file, symbol}] = true
	}
	return callers
}

func TestGraphifyRefreshReflectsNewCaller(t *testing.T) {
	ensureGraphifyAvailable(t)
	projectRoot := t.TempDir()
	copyFixtureDirectory(t, filepath.Join("testdata", "structure", "go"), projectRoot)
	refreshGraphifyFixture(t, projectRoot)

	refreshFile := filepath.Join(projectRoot, "service", "refresh.go")
	if err := os.WriteFile(refreshFile, []byte("package service\n\nfunc FreshCaller(r *Registry) {\n\tCallKickout(r)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refreshGraphifyFixture(t, projectRoot)

	output := graphifyAffectedRaw(t, projectRoot, "CallKickout")
	if !strings.Contains(output, "FreshCaller") || !strings.Contains(output, "service/refresh.go") {
		t.Fatalf("refreshed graph does not contain the new caller:\n%s", output)
	}
}

func TestGraphifyGoCallers(t *testing.T) {
	ensureGraphifyAvailable(t)
	data, err := os.ReadFile(filepath.Join("testdata", "structure", "go", "expected_callers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expectations callerExpectations
	if err := json.Unmarshal(data, &expectations); err != nil {
		t.Fatal(err)
	}
	projectRoot := t.TempDir()
	copyFixtureDirectory(t, filepath.Join("testdata", "structure", "go"), projectRoot)
	refreshGraphifyFixture(t, projectRoot)

	var totalRecall, totalPrecision float64
	var measured int
	var emptyTargets []string
	for _, target := range expectations.Targets {
		returned := parseAffectedCallers(graphifyAffectedRaw(t, projectRoot, target.Name))
		hit := 0
		expected := map[[2]string]bool{}
		for _, caller := range target.Callers {
			key := [2]string{caller.File, caller.Symbol}
			expected[key] = true
			if returned[key] {
				hit++
			}
		}
		recall := 1.0
		if len(expected) > 0 {
			recall = float64(hit) / float64(len(expected))
		}
		precision := 1.0
		if len(returned) > 0 {
			precision = float64(hit) / float64(len(returned))
		}
		if len(returned) == 0 {
			emptyTargets = append(emptyTargets, target.Name)
		}
		if len(expected) > 0 {
			totalRecall += recall
			totalPrecision += precision
			measured++
		}
		t.Logf("target=%s expected=%d returned=%d recall=%.2f precision=%.2f empty=%t note=%q",
			target.Name, len(expected), len(returned), recall, precision, len(returned) == 0, target.Note)
	}
	if measured > 0 {
		t.Logf("summary targets=%d avgRecall=%.2f avgPrecision=%.2f emptyTargets=%s",
			measured, totalRecall/float64(measured), totalPrecision/float64(measured), strings.Join(emptyTargets, ","))
	}
	if len(expectations.Targets) == 0 {
		t.Fatal("expected_callers.json is empty")
	}
}
