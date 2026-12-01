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
	run := func(args ...string) any {
		t.Helper()
		commandArgs := append([]string{scriptPath}, args...)
		commandArgs = append(commandArgs, "--endpoint", server.URL)
		command := exec.Command(nodePath, commandArgs...)
		command.Dir = rootA
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("find-knowledge.mjs %v: %v\n%s", args, err, output)
		}
		var payload any
		if err := json.Unmarshal(output, &payload); err != nil {
			t.Fatalf("decode script output: %v\n%s", err, output)
		}
		return payload
	}

	first, _ := run("--query", "alphawordmarker").(map[string]any)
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

	second, _ := run("--query", "Project Beta betawordmarker").(map[string]any)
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
