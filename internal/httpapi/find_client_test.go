package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgesync"
)

const findClientMapFixture = `---
managedBy: nexus-map
id: alpha
description: Alpha map domain
navigation:
  - id: alpha-rule
    title: Alpha rule entry
    status: fresh
    basis: c1
    queries:
      - alphamapmarker
    targets:
      - kind: source
        path: docs/guide.md
        symbol: AlphaRule
        purpose: Start here
        hash: abc
      - kind: source
        path: src/Alpha.cs
        symbol: AlphaService.Compute
        purpose: Read the compute entry
        hash: abc
---
`

func TestFindKnowledgeClientScript(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; recorded as unverified")
	}
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")

	rootA := t.TempDir()
	rootB := t.TempDir()
	writeHTTPTestFile(t, rootA, "docs/guide.md", "# Alpha\n\nalphawordmarker is the Alpha rule.\n")
	writeHTTPTestFile(t, rootB, "docs/guide.md", "# Beta\n\nbetawordmarker is the Beta rule.\n")
	for _, root := range []string{rootA, rootB} {
		if err := knowledgesync.SaveProfile(root, knowledgesync.DefaultProfile()); err != nil {
			t.Fatal(err)
		}
	}
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		Projects: []catalog.Project{
			{ID: "proj-a", Name: "Project Alpha", Path: rootA, LocalPath: rootA},
			{ID: "proj-b", Name: "Project Beta", Path: rootB, LocalPath: rootB},
		},
		ProjectGroups:     []catalog.ProjectGroup{{ID: "group-ab", Name: "AB", ProjectIDs: []string{"proj-a", "proj-b"}}},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"proj-a": {}, "proj-b": {}},
	}, nil, nil)
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{
		SourceIndexDir: t.TempDir(),
	})
	t.Cleanup(func() { _ = service.Close() })
	handler := NewServerWithStoreAndKnowledgeSync(store, service)

	var mu sync.Mutex
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Path)
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "templates", ".agents", "skills", "nexus-knowledge-retrieval", "find-knowledge.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	runText := func(args ...string) string {
		t.Helper()
		commandArgs := append([]string{scriptPath}, args...)
		commandArgs = append(commandArgs, "--endpoint", server.URL)
		command := exec.Command(nodePath, commandArgs...)
		command.Dir = rootA
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("find-knowledge.mjs %v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	run := func(args ...string) any {
		t.Helper()
		output := runText(args...)
		var payload any
		if err := json.Unmarshal([]byte(output), &payload); err != nil {
			t.Fatalf("decode script output: %v\n%s", err, output)
		}
		return payload
	}

	// The default output is the markdown an agent reads directly, not escaped JSON.
	text := runText("--query", "alphawordmarker")
	if json.Valid([]byte(text)) || !strings.Contains(text, "docs/guide.md:") || !strings.Contains(text, "alphawordmarker is the Alpha rule.") {
		t.Fatalf("default output must be readable markdown with the raw hit:\n%s", text)
	}
	if !strings.Contains(text, rootA) {
		t.Fatalf("default output must list the searched project root:\n%s", text)
	}

	// Map seeds are handed to graphify only when the project has a graph to expand them in.
	writeHTTPTestFile(t, rootA, "KnowledgeBase/project/domains/alpha/index.md", findClientMapFixture)
	writeHTTPTestFile(t, rootA, "src/Alpha.cs", "namespace Alpha\n{\n    public sealed class AlphaService\n    {\n        private int _limit = 128;\n\n        public int Compute(\n            int a,\n            int b = 3)\n        {\n            return a + b;\n        }\n    }\n}\n")
	withoutGraph := runText("--query", "alphamapmarker")
	if !strings.Contains(withoutGraph, "docs/guide.md::AlphaRule") || strings.Contains(withoutGraph, "graphify") {
		t.Fatalf("map hit without a graph must not suggest graphify:\n%s", withoutGraph)
	}
	// A map seed carries its declaration so a signature question needs no extra file read.
	if !strings.Contains(withoutGraph, "src/Alpha.cs::AlphaService.Compute") || !strings.Contains(withoutGraph, "public int Compute( int a, int b = 3)") {
		t.Fatalf("map seed must be followed by its declaration lines:\n%s", withoutGraph)
	}
	// A seed whose symbol is not found in the file (docs/guide.md has no AlphaRule declaration) stays a bare pointer.
	if got := strings.Count(withoutGraph, "↳"); got != 1 {
		t.Fatalf("only the seed with a real declaration may get a snippet, got %d:\n%s", got, withoutGraph)
	}
	writeHTTPTestFile(t, rootA, "graphify-out/graph.json", "{}")
	withGraph := runText("--query", "alphamapmarker")
	if !strings.Contains(withGraph, "graphify") || !strings.Contains(withGraph, "路径::符号") {
		t.Fatalf("map hit with a graph must hand the seeds to graphify:\n%s", withGraph)
	}
	// Direct references use depth=1; deeper traversal is indirect. An empty graphify result falls back to one
	// text search instead of reading the file blindly.
	for _, want := range []string{"depth=1", "间接", "Grep", "No unique node match"} {
		if !strings.Contains(withGraph, want) {
			t.Fatalf("graphify next step must mention %q:\n%s", want, withGraph)
		}
	}
	if strings.Contains(withGraph, "直接读该文件") {
		t.Fatalf("graphify next step must not tell the agent to skip the text-search fallback:\n%s", withGraph)
	}
	if strings.Contains(strings.ToLower(withGraph), "codegraph") {
		t.Fatalf("CodeGraph is retired and must not be suggested:\n%s", withGraph)
	}
	if noMap := runText("--query", "alphawordmarker"); strings.Contains(noMap, "graphify") {
		t.Fatalf("raw-only result must not suggest graphify seeds:\n%s", noMap)
	}

	first, _ := run("--query", "alphawordmarker", "--json").(map[string]any)
	markdown, _ := first["loadedKnowledgeMarkdown"].(string)
	if !strings.Contains(markdown, "docs/guide.md:") || !strings.Contains(markdown, "alphawordmarker") {
		t.Fatalf("raw hit missing from client output: %#v", first)
	}
	entries, ok := first["entries"].([]any)
	if !ok || len(entries) != 0 {
		t.Fatalf("entries must be an empty array: %#v", first["entries"])
	}
	if first["diagnostics"] == nil {
		t.Fatalf("diagnostics missing: %#v", first)
	}
	projectRoots, _ := first["projectRoots"].(map[string]any)
	if _, ok := projectRoots["proj-a"]; !ok {
		t.Fatalf("projectRoots missing the current project: %#v", projectRoots)
	}

	second, _ := run("--query", "Project Beta betawordmarker", "--json").(map[string]any)
	projectRoots, _ = second["projectRoots"].(map[string]any)
	if _, ok := projectRoots["proj-b"]; !ok {
		t.Fatalf("named project root missing: %#v", projectRoots)
	}

	global := run("--list-global")
	if global == nil {
		t.Fatalf("--list-global returned an empty payload")
	}

	mu.Lock()
	defer mu.Unlock()
	seenRetrieve := false
	for _, path := range requested {
		if strings.HasSuffix(path, "/knowledge/directory") {
			t.Fatalf("client still requests knowledge/directory: %#v", requested)
		}
		if strings.HasSuffix(path, "/knowledge/retrieve") {
			seenRetrieve = true
		}
	}
	if !seenRetrieve {
		t.Fatalf("client did not request retrieve: %#v", requested)
	}
}
