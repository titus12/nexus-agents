package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/retrieval"
)

func TestKnowledgeRetrieveUsesSourceIndexAcrossProjectGroup(t *testing.T) {
	rootA1 := t.TempDir()
	rootA2 := t.TempDir()
	for _, item := range []struct {
		id      string
		root    string
		content string
	}{
		{id: "a1", root: rootA1, content: "# A1\n\nA1 owns the guild HTTP entrypoint.\n"},
		{id: "a2", root: rootA2, content: "# A2\n\nThe guild member workflow marker is guildmemberworkflowmarker.\n"},
	} {
		writeHTTPTestFile(t, item.root, "docs/"+item.id+".md", item.content)
		if err := knowledgesync.SaveProfile(item.root, knowledgesync.DefaultProfile()); err != nil {
			t.Fatal(err)
		}
	}
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		Projects: []catalog.Project{
			{ID: "a1", Name: "A1", Path: rootA1, LocalPath: rootA1},
			{ID: "a2", Name: "A2", Path: rootA2, LocalPath: rootA2},
		},
		ProjectGroups: []catalog.ProjectGroup{{
			ID: "group-a", Name: "Project A", ProjectIDs: []string{"a1", "a2"},
		}},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"a1": {}, "a2": {}},
	}, nil, nil)
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	server := NewServerWithStoreAndKnowledgeSync(store, service)

	response := requestJSON(
		t,
		server,
		http.MethodGet,
		"/api/projects/a1/knowledge/retrieve?q=guildmemberworkflowmarker&mode=context&maxTokens=6000",
		"",
	)
	if response.Code != http.StatusOK {
		t.Fatalf("retrieve status=%d body=%s", response.Code, response.Body.String())
	}
	var retrieval retrieval.RetrievalResult
	if err := json.Unmarshal(response.Body.Bytes(), &retrieval); err != nil {
		t.Fatal(err)
	}
	if retrieval.Engine != "source-index" || retrieval.Scope != "group" || retrieval.Degraded ||
		len(retrieval.ProjectIDs) != 2 {
		t.Fatalf("retrieval = %#v", retrieval)
	}
	if !strings.Contains(retrieval.LoadedKnowledgeMarkdown, "docs/a2.md:") ||
		!strings.Contains(retrieval.LoadedKnowledgeMarkdown, "guildmemberworkflowmarker") {
		t.Fatalf("context missing project-group raw hit:\n%s", retrieval.LoadedKnowledgeMarkdown)
	}
	reasons := map[string]string{}
	for _, searched := range retrieval.Diagnostics.Searched {
		reasons[searched.ProjectID] = searched.Reason
	}
	if reasons["a1"] != "current" || reasons["a2"] != "group-expanded" {
		t.Fatalf("searched reasons = %#v", reasons)
	}
}
func projectIDs(projects []catalog.Project) string {
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.ID)
	}
	return strings.Join(ids, ",")
}

func runHTTPGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func newScopeKnowledgeServer(t *testing.T, withGroup bool) http.Handler {
	t.Helper()
	if withGroup {
		return newScopeKnowledgeServerWithGroup(t, []string{"proj-a", "proj-b", "proj-c"})
	}
	return newScopeKnowledgeServerWithGroup(t, nil)
}

func newScopeKnowledgeServerWithGroup(t *testing.T, groupMembers []string) http.Handler {
	t.Helper()
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	roots := map[string]string{
		"proj-a": t.TempDir(),
		"proj-b": t.TempDir(),
		"proj-c": t.TempDir(),
	}
	documents := map[string]string{
		"proj-a": "# Alpha\n\nKickout is defined here too.\n\nalphaword marker\n",
		"proj-b": "# Beta\n\nKickout is defined here.\n\nbetaword marker\n",
		"proj-c": "# Gamma\n\ngammaword marker\n",
	}
	for _, projectID := range []string{"proj-a", "proj-b", "proj-c"} {
		root := roots[projectID]
		writeHTTPTestFile(t, root, "docs/guide.md", documents[projectID])
		writeHTTPTestFile(t, root, "KnowledgeBase/project/index.md", "# "+projectID+"\n\nNo matching rule here.\n")
		if err := knowledgesync.SaveProfile(root, knowledgesync.DefaultProfile()); err != nil {
			t.Fatal(err)
		}
	}
	data := catalog.BootstrapData{
		Projects: []catalog.Project{
			{ID: "proj-a", Name: "Project Alpha", Path: roots["proj-a"], LocalPath: roots["proj-a"]},
			{ID: "proj-b", Name: "Project Beta", Path: roots["proj-b"], LocalPath: roots["proj-b"]},
			{ID: "proj-c", Name: "Project Gamma", Path: roots["proj-c"], LocalPath: roots["proj-c"]},
		},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"proj-a": {}, "proj-b": {}, "proj-c": {}},
	}
	if len(groupMembers) > 0 {
		data.ProjectGroups = []catalog.ProjectGroup{{ID: "group-abc", Name: "ABC", ProjectIDs: groupMembers}}
	}
	store := catalog.NewStoreFromData(data, nil, nil)
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	return NewServerWithStoreAndKnowledgeSync(store, service)
}

func retrieveKnowledge(t *testing.T, server http.Handler, projectID, query string) retrieval.RetrievalResult {
	t.Helper()
	response := requestJSON(t, server, http.MethodGet,
		"/api/projects/"+projectID+"/knowledge/retrieve?q="+url.QueryEscape(query)+"&mode=context&maxTokens=6000", "")
	if response.Code != http.StatusOK {
		t.Fatalf("retrieve status=%d body=%s", response.Code, response.Body.String())
	}
	var result retrieval.RetrievalResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func searchedReasons(result retrieval.RetrievalResult) map[string]string {
	reasons := map[string]string{}
	for _, searched := range result.Diagnostics.Searched {
		reasons[searched.ProjectID] = searched.Reason
	}
	return reasons
}

func TestFindScopeExpansion(t *testing.T) {
	server := newScopeKnowledgeServer(t, true)

	current := retrieveKnowledge(t, server, "proj-a", "alphaword")
	if len(current.Diagnostics.Searched) != 1 || current.Diagnostics.Searched[0].ProjectID != "proj-a" ||
		current.Diagnostics.Searched[0].Reason != "current" || current.Scope != "project" {
		t.Fatalf("default scope = %#v", current.Diagnostics)
	}

	expanded := retrieveKnowledge(t, server, "proj-a", "betaword")
	reasons := searchedReasons(expanded)
	if reasons["proj-a"] != "current" || reasons["proj-b"] != "group-expanded" || reasons["proj-c"] != "group-expanded" {
		t.Fatalf("expanded reasons = %#v", reasons)
	}
	if expanded.Scope != "group" || !strings.Contains(expanded.LoadedKnowledgeMarkdown, "betaword") {
		t.Fatalf("expanded result = %#v", expanded)
	}

	named := retrieveKnowledge(t, server, "proj-a", "Project Beta rules")
	namedReasons := searchedReasons(named)
	if namedReasons["proj-b"] != "named" || namedReasons["proj-c"] != "" || len(namedReasons) != 2 {
		t.Fatalf("named reasons = %#v", namedReasons)
	}
}

func TestFindNoGroupStatement(t *testing.T) {
	server := newScopeKnowledgeServer(t, false)
	result := retrieveKnowledge(t, server, "proj-a", "betaword")
	found := false
	for _, notSearched := range result.Diagnostics.NotSearched {
		if strings.Contains(notSearched.Reason, "未配置项目组，无法扩展") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notSearched = %#v", result.Diagnostics.NotSearched)
	}
	if !result.Diagnostics.ZeroHit {
		t.Fatalf("expected zero hit diagnostics: %#v", result.Diagnostics)
	}
}

func TestFindSameNameCandidates(t *testing.T) {
	server := newScopeKnowledgeServer(t, true)
	result := retrieveKnowledge(t, server, "proj-a", "Kickout Project Beta")
	markdown := result.LoadedKnowledgeMarkdown
	if !strings.Contains(markdown, "## 项目 `proj-a`") || !strings.Contains(markdown, "## 项目 `proj-b`") {
		t.Fatalf("missing per-project candidate blocks:\n%s", markdown)
	}
	for _, block := range strings.Split(markdown, "## 项目 `")[1:] {
		if !strings.Contains(block, "docs/guide.md:") || !strings.Contains(block, "Kickout") {
			t.Fatalf("candidate path or symbol missing from project block:\n%s", block)
		}
	}
	reasons := searchedReasons(result)
	if reasons["proj-a"] != "current" || reasons["proj-b"] != "named" {
		t.Fatalf("reasons = %#v", reasons)
	}
}

func TestFindSoloGroupStatement(t *testing.T) {
	server := newScopeKnowledgeServerWithGroup(t, []string{"proj-a"})
	result := retrieveKnowledge(t, server, "proj-a", "betaword")
	found := false
	for _, notSearched := range result.Diagnostics.NotSearched {
		if strings.Contains(notSearched.Reason, "项目组内没有其他成员") {
			found = true
		}
	}
	if !found || !result.Diagnostics.ZeroHit {
		t.Fatalf("a zero-hit in a solo group must say it cannot expand: %#v", result.Diagnostics)
	}
}
