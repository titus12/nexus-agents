package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/codexrouter"
	"nexus-agents/internal/knowledgesync"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "nexus-httpapi-test-home-")
	if err != nil {
		panic(err)
	}

	originalHome, hadHome := os.LookupEnv("HOME")
	originalUserProfile, hadUserProfile := os.LookupEnv("USERPROFILE")
	if err := os.Setenv("HOME", home); err != nil {
		panic(err)
	}
	if err := os.Setenv("USERPROFILE", home); err != nil {
		panic(err)
	}

	exitCode := m.Run()
	if hadHome {
		_ = os.Setenv("HOME", originalHome)
	} else {
		_ = os.Unsetenv("HOME")
	}
	if hadUserProfile {
		_ = os.Setenv("USERPROFILE", originalUserProfile)
	} else {
		_ = os.Unsetenv("USERPROFILE")
	}
	_ = os.RemoveAll(home)
	os.Exit(exitCode)
}

func getJSON(t *testing.T, server http.Handler, path string, target any) {
	t.Helper()

	request := httptest.NewRequest(http.MethodGet, path, nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("GET %s: expected status 200, got %d", path, response.Code)
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatalf("GET %s: decode response: %v", path, err)
	}
}

func requestJSON(t *testing.T, server http.Handler, method string, path string, body string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

func decodeJSON(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func newIsolatedServer(t *testing.T) http.Handler {
	t.Helper()

	return newServerWithOptions(
		catalog.NewStoreFromData(catalog.TemplateBootstrapData(), nil, nil),
		catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}),
		codexrouter.NewService(codexrouter.DefaultConfig()),
		defaultLocalDirectoryPicker{},
	)
}

func TestHealthEndpoint(t *testing.T) {
	server := NewServer()
	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	response := httptest.NewRecorder()

	server.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", response.Code)
	}

	var body map[string]string
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode health response: %v", err)
	}

	if body["service"] != "nexus-agents" {
		t.Fatalf("expected service nexus-agents, got %q", body["service"])
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status ok, got %q", body["status"])
	}
}

func TestWebUIRootServesVueIndex(t *testing.T) {
	server := NewServer()
	response := requestJSON(t, server, http.MethodGet, "/", "")

	if response.Code != http.StatusOK {
		t.Fatalf("expected web root status 200, got %d", response.Code)
	}
	contentType := response.Header().Get("Content-Type")
	if !strings.Contains(contentType, "text/html") {
		t.Fatalf("expected html content type, got %q", contentType)
	}
	body := response.Body.String()
	for _, token := range []string{`<div id="app"></div>`, `/assets/`} {
		if !strings.Contains(body, token) {
			t.Fatalf("expected web index to contain %q, got %s", token, body)
		}
	}
}

func TestWebUIAssetServesFromVueDist(t *testing.T) {
	server := NewServer()
	indexResponse := requestJSON(t, server, http.MethodGet, "/", "")
	assetPath := firstAssetPath(t, indexResponse.Body.String())

	assetResponse := requestJSON(t, server, http.MethodGet, assetPath, "")

	if assetResponse.Code != http.StatusOK {
		t.Fatalf("expected asset %s status 200, got %d", assetPath, assetResponse.Code)
	}
	if assetResponse.Body.Len() == 0 {
		t.Fatalf("expected asset %s body", assetPath)
	}
	if strings.Contains(assetResponse.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("expected asset %s to not be served as html", assetPath)
	}
}

func TestWebUISPAFallbackServesIndex(t *testing.T) {
	server := NewServer()
	response := requestJSON(t, server, http.MethodGet, "/projects/btd-game-server/skills", "")

	if response.Code != http.StatusOK {
		t.Fatalf("expected SPA fallback status 200, got %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), `<div id="app"></div>`) {
		t.Fatalf("expected SPA fallback to return index.html, got %s", response.Body.String())
	}
}

func firstAssetPath(t *testing.T, indexHTML string) string {
	t.Helper()
	matches := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindStringSubmatch(indexHTML)
	if len(matches) < 2 {
		t.Fatalf("expected index html to reference an embedded asset, got %s", indexHTML)
	}
	return matches[1]
}

func TestBootstrapEndpoint(t *testing.T) {
	server := newIsolatedServer(t)
	var body struct {
		TemplateLibrary struct {
			Agents []struct{ ID string } `json:"agents"`
			Rules  []struct{ ID string } `json:"rules"`
			Skills []struct{ ID string } `json:"skills"`
		} `json:"templateLibrary"`
		Projects          []struct{ ID string }            `json:"projects"`
		ProjectConfigSets map[string][]catalog.ProjectCopy `json:"projectConfigSets"`
	}
	getJSON(t, server, "/api/bootstrap", &body)

	if len(body.TemplateLibrary.Rules) == 0 || len(body.TemplateLibrary.Skills) == 0 {
		t.Fatalf("expected template library to be populated, got %#v", body.TemplateLibrary)
	}
	if len(body.Projects) != 0 {
		t.Fatalf("expected no default projects, got %#v", body.Projects)
	}
	if len(body.ProjectConfigSets) != 0 {
		t.Fatalf("expected no default project config sets, got %#v", body.ProjectConfigSets)
	}
}

func TestProjectEndpoints(t *testing.T) {
	server := newIsolatedServer(t)

	var projects []struct {
		ID string `json:"id"`
	}
	getJSON(t, server, "/api/projects", &projects)
	if len(projects) != 0 {
		t.Fatalf("expected no default projects, got %#v", projects)
	}

	missing := requestJSON(t, server, http.MethodGet, "/api/projects/missing", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected missing project status 404, got %d", missing.Code)
	}
}

func TestProjectImportAndDeleteEndpoints(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	server := NewServer()

	importResponse := requestJSON(t, server, http.MethodPost, "/api/projects/import", `{"name":"imported-game","path":"`+strings.ReplaceAll(root, `\`, `\\`)+`"}`)
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("expected import status 201, got %d", importResponse.Code)
	}

	var imported struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		Path               string `json:"path"`
		Status             string `json:"status"`
		RepoKey            string `json:"repoKey"`
		LocalPath          string `json:"localPath"`
		LocalConfigPath    string `json:"localConfigPath"`
		LocalConfigIgnored bool   `json:"localConfigIgnored"`
	}
	decodeJSON(t, importResponse, &imported)
	if imported.ID != "imported-game" || imported.Status != "draft" {
		t.Fatalf("unexpected imported project: %#v", imported)
	}
	if imported.RepoKey == "" || imported.LocalPath == "" || imported.LocalConfigPath != "" || imported.LocalConfigIgnored {
		t.Fatalf("expected local import metadata fields, got %#v", imported)
	}
	if _, err := os.Stat(filepath.Join(home, ".nexus")); err != nil {
		t.Fatalf("expected imported project to be indexed in user home .nexus file: %v", err)
	}

	var projects []struct {
		ID string `json:"id"`
	}
	getJSON(t, server, "/api/projects", &projects)
	found := false
	for _, project := range projects {
		found = found || project.ID == imported.ID
	}
	if !found {
		t.Fatalf("expected imported project in project list, got %#v", projects)
	}

	deleteResponse := requestJSON(t, server, http.MethodDelete, "/api/projects/imported-game", "")
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("expected delete status 204, got %d", deleteResponse.Code)
	}
	if _, err := os.Stat(filepath.Join(home, ".nexus")); !os.IsNotExist(err) {
		t.Fatalf("expected delete endpoint to remove user home .nexus file, err=%v", err)
	}

	missingResponse := requestJSON(t, server, http.MethodGet, "/api/projects/imported-game", "")
	if missingResponse.Code != http.StatusNotFound {
		t.Fatalf("expected deleted project to return 404, got %d", missingResponse.Code)
	}
}

func TestProjectCodeGraphEnsureEndpoint(t *testing.T) {
	root := t.TempDir()
	store := catalog.NewStore()
	project, err := store.ImportProject(catalog.ProjectInput{Name: "codegraph-project", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}

	initialized := false
	var calls []string
	infrastructure := catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{
		Runner: catalog.InfrastructureCommandRunnerFunc(func(name string, args ...string) (string, error) {
			calls = append(calls, strings.Join(append([]string{name}, args...), " "))
			if name != "codegraph" {
				return "", fmt.Errorf("unexpected command %s", name)
			}
			switch args[0] {
			case "status":
				return fmt.Sprintf(`{"initialized":%t,"version":"1.0.1","projectPath":%q,"indexPath":%q}`,
					initialized, args[1], filepath.Join(args[1], ".codegraph")), nil
			case "init":
				initialized = true
				return "initialized", nil
			default:
				return "", fmt.Errorf("unexpected CodeGraph action %s", args[0])
			}
		}),
	})
	server := newServer(store, infrastructure, codexrouter.NewService(codexrouter.DefaultConfig()))

	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/codegraph/ensure", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected CodeGraph ensure success, got %d: %s", response.Code, response.Body.String())
	}
	var setup catalog.CodeGraphSetup
	decodeJSON(t, response, &setup)
	if !setup.Initialized || setup.Action != "init" || setup.ProjectPath != root {
		t.Fatalf("unexpected CodeGraph setup: %#v", setup)
	}
	wantCalls := []string{
		"codegraph status " + root + " --json",
		"codegraph init " + root,
		"codegraph status " + root + " --json",
	}
	if strings.Join(calls, "\n") != strings.Join(wantCalls, "\n") {
		t.Fatalf("CodeGraph calls = %#v, want %#v", calls, wantCalls)
	}
}

func TestTemplateEndpoints(t *testing.T) {
	server := NewServer()

	for _, path := range []string{"/api/templates/agents", "/api/templates/rules", "/api/templates/skills"} {
		var items []struct {
			ID      string   `json:"id"`
			Kind    string   `json:"kind"`
			Version int      `json:"version"`
			Files   []string `json:"files"`
		}
		getJSON(t, server, path, &items)
		if len(items) == 0 {
			// The library ships no role agents; rules and skills must still be present.
			if path == "/api/templates/agents" {
				continue
			}
			t.Fatalf("expected template items for %s", path)
		}
		if items[0].ID == "" || items[0].Kind == "" || items[0].Version == 0 {
			t.Fatalf("expected template identity fields for %s, got %#v", path, items[0])
		}
	}
	retired := requestJSON(t, server, http.MethodGet, "/api/templates/workflows", "")
	if retired.Code != http.StatusNotFound {
		t.Fatalf("expected retired workflow template endpoint to return 404, got %d", retired.Code)
	}
}

func TestTemplateEndpointsExposePlanMetadata(t *testing.T) {
	server := NewServer()

	var rules []struct {
		ID          string   `json:"id"`
		Source      string   `json:"source"`
		Content     string   `json:"content"`
		SourcePaths []string `json:"sourcePaths"`
	}
	getJSON(t, server, "/api/templates/rules", &rules)
	if rules[0].Source == "" || rules[0].Content == "" || len(rules[0].SourcePaths) == 0 {
		t.Fatalf("expected rule source and content metadata, got %#v", rules[0])
	}

	var skills []struct {
		ID               string   `json:"id"`
		ApplicableAgents []string `json:"applicableAgents"`
		Content          string   `json:"content"`
		SourcePaths      []string `json:"sourcePaths"`
	}
	getJSON(t, server, "/api/templates/skills", &skills)
	if skills[0].Content == "" || len(skills[0].SourcePaths) == 0 {
		t.Fatalf("expected skill package content and source paths, got %#v", skills[0])
	}
}

func TestTemplateInitializationPreviewAndApplyEndpoints(t *testing.T) {
	target := t.TempDir()
	server := NewServerWithStore(catalog.NewStore())

	var preview catalog.TemplateInitializationPreview
	response := requestJSON(t, server, http.MethodPost, "/api/templates/initialize/preview", `{"targetPath":"`+strings.ReplaceAll(target, `\`, `\\`)+`","projectType":"dotnet"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("expected initialization preview, got %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode initialization preview: %v", err)
	}
	if preview.PlanID == "" || preview.Summary.Create == 0 {
		t.Fatalf("unexpected initialization preview: %#v", preview)
	}
	if preview.ProjectType != catalog.TemplateProjectTypeDotNet {
		t.Fatalf("expected .NET preview, got %#v", preview)
	}

	var result catalog.TemplateInitializationResult
	response = requestJSON(t, server, http.MethodPost, "/api/templates/initialize/apply", `{"planId":"`+preview.PlanID+`"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("expected initialization apply, got %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode initialization result: %v", err)
	}
	if result.Summary.Create == 0 {
		t.Fatalf("expected created files, got %#v", result)
	}
	if _, err := os.Stat(filepath.Join(target, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS.md to be initialized: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "KnowledgeBase", "project", ".gitkeep")); !os.IsNotExist(err) {
		t.Fatalf("KnowledgeBase/project must not be written, err=%v", err)
	}
}

func TestBtdGameServerTemplateInventory(t *testing.T) {
	server := NewServer()

	var agents []struct {
		ID              string   `json:"id"`
		Name            string   `json:"name"`
		Slug            string   `json:"slug"`
		ModelTier       string   `json:"modelTier"`
		SourcePaths     []string `json:"sourcePaths"`
		CodexProjection string   `json:"codexProjection"`
		ClaudeSource    string   `json:"claudeSource"`
	}
	getJSON(t, server, "/api/templates/agents", &agents)
	assertTemplateIDs(t, "agents", agents, []string{})
	for _, agent := range agents {
		displayName := "go-" + agent.ID
		if agent.Name != displayName || agent.Slug != displayName {
			t.Fatalf("expected agent template identity to preserve go- filename prefix, got %#v", agent)
		}
		if agent.ModelTier == "" || agent.CodexProjection == "" || agent.ClaudeSource == "" {
			t.Fatalf("expected btd agent model and source metadata, got %#v", agent)
		}
		if !containsString(agent.SourcePaths, "templates/.claude/agents/"+displayName+".md") {
			t.Fatalf("expected copied agent markdown template for %s, got %#v", agent.ID, agent.SourcePaths)
		}
		if !containsString(agent.SourcePaths, "templates/.codex/agents/"+displayName+".toml") {
			t.Fatalf("expected copied agent toml template for %s, got %#v", agent.ID, agent.SourcePaths)
		}
	}

	var rules []struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Slug        string   `json:"slug"`
		SourcePaths []string `json:"sourcePaths"`
		Content     string   `json:"content"`
	}
	getJSON(t, server, "/api/templates/rules", &rules)
	assertTemplateIDs(t, "rules", rules, []string{
		"01-communication", "02-safety", "coding", "go-coding", "knowledge-retrieval", "project-agents", "test-driven-change",
		"unity-01-project-model", "unity-id-bugfix-safety", "unity-id-logic-mod-safety", "unity-id-ui-safety", "unity-coding",
		"dotnet-01-project-model", "dotnet-02-runtime-safety", "dotnet-03-library-compatibility", "dotnet-coding",
	})
	for _, rule := range rules {
		displayName := strings.TrimSuffix(filepath.Base(rule.SourcePaths[0]), ".md")
		if rule.Name != displayName || rule.Slug != displayName {
			t.Fatalf("expected rule template identity to preserve go- filename prefix, got %#v", rule)
		}
		expectedPathPrefix := "templates/.claude/rules/"
		if rule.ID == "project-agents" {
			expectedPathPrefix = "templates/"
		}
		if rule.Content == "" || !hasTemplateMarkdownPath(rule.SourcePaths, expectedPathPrefix) {
			t.Fatalf("expected copied btd rule content and template path, got %#v", rule)
		}
	}

	var skills []struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Slug        string   `json:"slug"`
		SourcePaths []string `json:"sourcePaths"`
		Content     string   `json:"content"`
	}
	getJSON(t, server, "/api/templates/skills", &skills)
	assertTemplateIDs(t, "skills", skills, []string{
		"review-feedback",
		"nexus-knowledge-retrieval", "kb-system-curator", "kb-maintenance",
	})
	for _, skill := range skills {
		if strings.HasPrefix(skill.SourcePaths[0], "templates/.claude/skills/go-") {
			if skill.Name != skill.ID || skill.Slug != skill.ID {
				t.Fatalf("expected skill template identity to use its stable skill ID, got %#v", skill)
			}
		}
		if skill.Content == "" || (!hasTemplateMarkdownPath(skill.SourcePaths, "templates/.claude/skills/") && !hasTemplateMarkdownPath(skill.SourcePaths, "templates/.agents/skills/")) {
			t.Fatalf("expected copied btd skill content and template path, got %#v", skill)
		}
	}

}

func TestTemplateCrudEndpoints(t *testing.T) {
	server := newIsolatedServer(t)

	createResponse := requestJSON(t, server, http.MethodPost, "/api/templates/rules", `{"name":"review-risk","summary":"Check high risk changes before merge.","entry":".claude/rules/review-risk.md","files":[".claude/rules/review-risk.md"]}`)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("expected create status 201, got %d", createResponse.Code)
	}

	var created struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Version int    `json:"version"`
		Summary string `json:"summary"`
	}
	decodeJSON(t, createResponse, &created)
	if created.ID == "" || created.Kind != "rule" || created.Version != 1 {
		t.Fatalf("unexpected created template: %#v", created)
	}

	updateResponse := requestJSON(t, server, http.MethodPut, "/api/templates/rules/"+created.ID, `{"summary":"Updated review checklist."}`)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("expected update status 200, got %d", updateResponse.Code)
	}

	var updated struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		Summary string `json:"summary"`
	}
	decodeJSON(t, updateResponse, &updated)
	if updated.Version != 2 || updated.Summary != "Updated review checklist." {
		t.Fatalf("unexpected updated template: %#v", updated)
	}

	deleteResponse := requestJSON(t, server, http.MethodDelete, "/api/templates/rules/"+created.ID, "")
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("expected delete status 204, got %d", deleteResponse.Code)
	}
}

func TestProjectCopySyncAndDetachEndpoints(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, ".claude/skills/testing.md", "project testing skill")
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		TemplateLibrary: catalog.TemplateLibrary{
			Skills: []catalog.TemplateItem{{ID: "testing", Kind: "skill", Name: "testing", Version: 1, Content: "template testing skill"}},
		},
		Projects:          []catalog.Project{{ID: "sample", Name: "sample", Path: root, LocalPath: root}},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"sample": {{ID: "copy-testing", Kind: "skill", Name: "testing", Path: ".claude/skills/testing.md", LocalVersion: 1, SyncMode: "manual", Status: "template_updated", Diff: "changed", Origin: &catalog.Origin{TemplateID: "testing", BaseVersion: 1, BaseHash: "sha256:test"}}}},
	}, nil, nil)
	server := NewServerWithStore(store)

	syncResponse := requestJSON(t, server, http.MethodPost, "/api/projects/sample/config/copy-testing/sync", "")
	if syncResponse.Code != http.StatusOK {
		t.Fatalf("expected sync status 200, got %d", syncResponse.Code)
	}
	syncedContent, err := os.ReadFile(filepath.Join(root, ".claude", "skills", "testing.md"))
	if err != nil {
		t.Fatalf("expected synced skill file: %v", err)
	}
	if string(syncedContent) != "template testing skill" {
		t.Fatalf("expected sync endpoint to write project file, got %q", string(syncedContent))
	}

	var synced struct {
		Status string `json:"status"`
		Diff   string `json:"diff"`
		Origin *struct {
			TemplateID string `json:"templateId"`
		} `json:"origin"`
	}
	decodeJSON(t, syncResponse, &synced)
	if synced.Status != "synced" || synced.Origin == nil || synced.Diff == "" {
		t.Fatalf("unexpected synced copy: %#v", synced)
	}

	detachResponse := requestJSON(t, server, http.MethodPost, "/api/projects/sample/config/copy-testing/detach", "")
	if detachResponse.Code != http.StatusOK {
		t.Fatalf("expected detach status 200, got %d", detachResponse.Code)
	}

	var detached struct {
		Status string      `json:"status"`
		Origin interface{} `json:"origin"`
	}
	decodeJSON(t, detachResponse, &detached)
	if detached.Status != "detached" || detached.Origin != nil {
		t.Fatalf("unexpected detached copy: %#v", detached)
	}
}

func TestProjectSyncPreviewEndpoint(t *testing.T) {
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		Projects:          []catalog.Project{{ID: "sample", Name: "sample", Path: "D:/sample"}},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"sample": {{ID: "copy-worker", Kind: "agent", Name: "worker", LocalVersion: 1, SyncMode: "manual", Status: "template_updated", Diff: "changed", Origin: &catalog.Origin{TemplateID: "worker", BaseVersion: 1, BaseHash: "sha256:test"}}}},
	}, nil, nil)
	server := NewServerWithStore(store)

	var preview []struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		Status       string `json:"status"`
		LocalVersion int    `json:"localVersion"`
		Origin       *struct {
			TemplateID  string `json:"templateId"`
			BaseVersion int    `json:"baseVersion"`
			BaseHash    string `json:"baseHash"`
		} `json:"origin"`
		Diff string `json:"diff"`
	}
	getJSON(t, server, "/api/projects/sample/sync-preview", &preview)
	if len(preview) != 1 || preview[0].LocalVersion == 0 || preview[0].Diff == "" || preview[0].Origin == nil || !strings.HasPrefix(preview[0].Origin.BaseHash, "sha256:") {
		t.Fatalf("expected sync preview metadata, got %#v", preview)
	}
}

func TestProjectRescanEndpoint(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, ".claude/rules/01-communication.md", "communication")
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		TemplateLibrary: catalog.TemplateLibrary{
			Rules: []catalog.TemplateItem{{
				ID:      "01-communication",
				Kind:    "rule",
				Name:    "01-communication",
				Version: 1,
				Content: "communication",
			}},
			Skills: []catalog.TemplateItem{{
				ID:      "testing",
				Kind:    "skill",
				Name:    "testing",
				Version: 1,
				Content: "template testing skill",
			}},
		},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(catalog.ProjectInput{Name: "sample", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	writeHTTPTestFile(t, root, ".claude/skills/testing.md", "project testing skill")

	response := requestJSON(t, NewServerWithStore(store), http.MethodPost, "/api/projects/"+project.ID+"/rescan", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected rescan status 200, got %d", response.Code)
	}
	var body struct {
		Project struct {
			ID            string `json:"id"`
			ConfigSummary struct {
				Skills int `json:"skills"`
			} `json:"configSummary"`
		} `json:"project"`
		Copies []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"copies"`
	}
	decodeJSON(t, response, &body)
	if body.Project.ID != project.ID || body.Project.ConfigSummary.Skills != 1 {
		t.Fatalf("expected rescanned project summary, got %#v", body.Project)
	}
	foundSkill := false
	for _, copy := range body.Copies {
		foundSkill = foundSkill || (copy.Kind == "skill" && copy.Name == "testing")
	}
	if !foundSkill {
		t.Fatalf("expected rescanned copies to include skill, got %#v", body.Copies)
	}
}

func TestProjectTemplateSyncEndpoint(t *testing.T) {
	nexusRoot := t.TempDir()
	projectRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	writeHTTPTestFile(t, nexusRoot, "templates/.claude/rules/01-communication.md", "template communication")
	writeHTTPTestFile(t, nexusRoot, "templates/.agents/skills/testing/SKILL.md", "template testing skill")
	writeHTTPTestFile(t, nexusRoot, "templates/KnowledgeBase/project/keep.md", "template knowledge")
	writeHTTPTestFile(t, projectRoot, ".claude/rules/01-communication.md", "project communication")
	writeHTTPTestFile(t, projectRoot, "KnowledgeBase/project/keep.md", "project knowledge")
	t.Setenv("NEXUS_TEMPLATES_ROOT", filepath.Join(nexusRoot, "templates"))

	store := catalog.NewStoreFromData(catalog.BootstrapData{
		TemplateLibrary: catalog.TemplateLibrary{
			Rules: []catalog.TemplateItem{{
				ID:      "01-communication",
				Kind:    "rule",
				Name:    "01-communication",
				Version: 1,
				Content: "template communication",
			}},
			Skills: []catalog.TemplateItem{{
				ID:      "testing",
				Kind:    "skill",
				Name:    "testing",
				Version: 1,
				Entry:   filepath.Join(nexusRoot, "templates", ".agents", "skills", "testing", "SKILL.md"),
			}},
		},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(catalog.ProjectInput{Name: "sample", Path: projectRoot})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}

	response := requestJSON(t, NewServerWithStore(store), http.MethodPost, "/api/projects/"+project.ID+"/template-sync", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected template sync status 200, got %d: %s", response.Code, response.Body.String())
	}
	var body catalog.ProjectTemplateSyncResult
	decodeJSON(t, response, &body)
	if body.Overwritten != 1 || body.Created != 1 || body.Skipped != 1 {
		t.Fatalf("unexpected template sync counts: %#v", body)
	}
	data, err := os.ReadFile(filepath.Join(projectRoot, ".claude", "rules", "01-communication.md"))
	if err != nil || string(data) != "template communication" {
		t.Fatalf("expected synchronized rule content, data=%q err=%v", string(data), err)
	}
	data, err = os.ReadFile(filepath.Join(projectRoot, "KnowledgeBase", "project", "keep.md"))
	if err != nil || string(data) != "project knowledge" {
		t.Fatalf("expected protected knowledge content, data=%q err=%v", string(data), err)
	}

	missing := requestJSON(t, NewServerWithStore(store), http.MethodPost, "/api/projects/missing/template-sync", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected missing project 404, got %d", missing.Code)
	}
}

func writeHTTPTestFile(t *testing.T, root string, relative string, content string) {
	t.Helper()
	filePath := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatalf("create test dir: %v", err)
	}
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatalf("write test file %s: %v", relative, err)
	}
}

func TestProjectKnowledgeRetrieveEndpoint(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, "KnowledgeBase/index.md", httpOKFDoc("Index", "Root", "KnowledgeBase/index.md", "# Root\n\n[Project routing](./project/routing.md)"))
	writeHTTPTestFile(t, root, "KnowledgeBase/project/routing.md", httpOKFDoc("Routing", "Project Routing", "KnowledgeBase/project/routing.md", "# Routing\n\nUI tasks read `KnowledgeBase/domains/ui/routing.md`."))
	writeHTTPTestFile(t, root, "KnowledgeBase/domains/ui/routing.md", httpOKFDoc("Routing", "UI Routing", "KnowledgeBase/domains/ui/routing.md", "# UI Routing\n\nRequired:\n- KnowledgeBase/domains/ui/coding_rules.md"))
	writeHTTPTestFile(t, root, "KnowledgeBase/domains/ui/coding_rules.md", httpOKFDoc("CodingRules", "UI Coding Rules", "KnowledgeBase/domains/ui/coding_rules.md", "# Coding\n\n## ViewModel\n\n弹窗 UI 使用 ViewModel 管理状态。"))
	store := catalog.NewStoreFromData(catalog.BootstrapData{Projects: []catalog.Project{{ID: "sample", Name: "sample", Path: root}}}, nil, nil)
	server := NewServerWithStore(store)

	response := requestJSON(t, server, http.MethodGet, "/api/projects/sample/knowledge/retrieve?q=UI&mode=routing&maxTokens=1000", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected retrieve status 200, got %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		MatchedDomain string `json:"matchedDomain"`
		Required      []struct {
			Path    string   `json:"path"`
			Snippet string   `json:"snippet"`
			Reasons []string `json:"reasons"`
		} `json:"required"`
		TokenBudget struct {
			MaxTokens  int `json:"maxTokens"`
			UsedTokens int `json:"usedTokens"`
		} `json:"tokenBudget"`
		LoadedKnowledgeMarkdown string `json:"loadedKnowledgeMarkdown"`
	}
	decodeJSON(t, response, &body)
	if body.MatchedDomain != "ui" || len(body.Required) == 0 || body.TokenBudget.UsedTokens > body.TokenBudget.MaxTokens || !strings.Contains(body.LoadedKnowledgeMarkdown, "Loaded Knowledge") {
		t.Fatalf("unexpected retrieve response: %#v", body)
	}
}

func TestProjectGroupEndpointsAndImportMembership(t *testing.T) {
	root := t.TempDir()
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		ProjectConfigSets: map[string][]catalog.ProjectCopy{},
	}, nil, nil)
	server := NewServerWithStore(store)

	groupResponse := requestJSON(t, server, http.MethodPost, "/api/project-groups", `{"name":"Project A"}`)
	if groupResponse.Code != http.StatusCreated {
		t.Fatalf("create group status=%d body=%s", groupResponse.Code, groupResponse.Body.String())
	}
	var group catalog.ProjectGroup
	decodeJSON(t, groupResponse, &group)
	if group.ID == "" || group.Name != "Project A" {
		t.Fatalf("group = %#v", group)
	}

	importBody, _ := json.Marshal(catalog.ProjectInput{Name: "A1", Path: root, GroupIDs: []string{group.ID}})
	importResponse := requestJSON(t, server, http.MethodPost, "/api/projects/import", string(importBody))
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", importResponse.Code, importResponse.Body.String())
	}
	var project catalog.Project
	decodeJSON(t, importResponse, &project)

	membershipResponse := requestJSON(t, server, http.MethodGet, "/api/projects/"+project.ID+"/groups", "")
	if membershipResponse.Code != http.StatusOK {
		t.Fatalf("membership status=%d body=%s", membershipResponse.Code, membershipResponse.Body.String())
	}
	var memberships []catalog.ProjectGroup
	decodeJSON(t, membershipResponse, &memberships)
	if len(memberships) != 1 || memberships[0].ID != group.ID {
		t.Fatalf("memberships = %#v", memberships)
	}

	clearResponse := requestJSON(t, server, http.MethodPut, "/api/projects/"+project.ID+"/groups", `{"groupIds":[]}`)
	if clearResponse.Code != http.StatusOK {
		t.Fatalf("clear membership status=%d body=%s", clearResponse.Code, clearResponse.Body.String())
	}
	decodeJSON(t, clearResponse, &memberships)
	if len(memberships) != 0 {
		t.Fatalf("cleared memberships = %#v", memberships)
	}
}

func httpOKFDoc(kind, title, resource, body string) string {
	return "---\ntype: " + kind + "\ntitle: " + title + "\ndescription: Test.\nresource: " + resource + "\ntags: [test, ui]\ntimestamp: 2026-07-07T00:00:00+08:00\n---\n\n" + body
}

func TestModelRouteEndpoint(t *testing.T) {
	server := NewServer()

	var routes []struct {
		ID       string `json:"id"`
		Client   string `json:"client"`
		Source   string `json:"source"`
		Target   string `json:"target"`
		Provider string `json:"provider"`
		Status   string `json:"status"`
	}
	getJSON(t, server, "/api/model-routes", &routes)

	if len(routes) != 11 {
		t.Fatalf("expected eleven Codex model routes, got %d routes: %#v", len(routes), routes)
	}

	wantTargets := map[string]string{
		"gpt-5.6-sol":       "gpt-5.6-sol",
		"gpt-5.6-terra":     "gpt-5.6-terra",
		"gpt-5.6-luna":      "gpt-5.6-luna",
		"gpt-6-luna":        "gpt-6-luna",
		"gpt-5.4":           "gpt-5.4",
		"gpt-5.4-mini":      "gpt-5.4-mini",
		"deepseek-v4-pro":   "deepseek-v4-pro",
		"deepseek-v4-flash": "deepseek-v4-flash",
		"glm-5.2":           "glm-5.2",
		"glm-5.1":           "glm-5.1",
		"claude-sonnet-5":   "claude-sonnet-5",
	}
	for _, route := range routes {
		if route.Client != "Codex Responses" {
			t.Fatalf("expected only Codex Responses routes, got %#v", route)
		}
		wantTarget, ok := wantTargets[route.Source]
		if !ok {
			t.Fatalf("unexpected route source %q in %#v", route.Source, route)
		}
		if route.Target != wantTarget {
			t.Fatalf("expected %s to target itself, got %#v", route.Source, route)
		}
		if strings.HasPrefix(route.Source, "gpt-") && route.Provider != "ChatGPT Subscription" {
			t.Fatalf("expected GPT route to use ChatGPT Subscription provider, got %#v", route)
		}
		if strings.HasPrefix(route.Source, "deepseek-") && route.Provider != "Winky DeepSeek" {
			t.Fatalf("expected DeepSeek route to use Winky DeepSeek provider, got %#v", route)
		}
		if strings.HasPrefix(route.Source, "glm-") && route.Provider != "Winky GLM" {
			t.Fatalf("expected GLM route to use Winky GLM provider, got %#v", route)
		}
		if strings.HasPrefix(route.Source, "claude-") && route.Provider != "Winky Claude" {
			t.Fatalf("expected Claude route to use Winky Claude provider, got %#v", route)
		}
		delete(wantTargets, route.Source)
	}
	if len(wantTargets) != 0 {
		t.Fatalf("missing model routes: %#v", wantTargets)
	}
}

func TestInfrastructureEndpoint(t *testing.T) {
	server := NewServerWithInfrastructureService(catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}))

	var items []struct {
		ID             string   `json:"id"`
		Name           string   `json:"name"`
		Kind           string   `json:"kind"`
		Status         string   `json:"status"`
		GitHubURL      string   `json:"githubUrl"`
		InstallCommand string   `json:"installCommand"`
		CommonCommands []string `json:"commonCommands"`
	}
	getJSON(t, server, "/api/infrastructure", &items)

	if len(items) != 4 {
		t.Fatalf("expected exactly 4 infrastructure items, got %#v", items)
	}
	if items[0].ID != "rtk" || items[0].GitHubURL != "https://github.com/rtk-ai/rtk" {
		t.Fatalf("expected first infrastructure item to be RTK with GitHub URL, got %#v", items[0])
	}
	if items[1].ID != "codegraph" || items[1].GitHubURL != "https://github.com/colbymchenry/codegraph" {
		t.Fatalf("expected second infrastructure item to be Codegraph with GitHub URL, got %#v", items[1])
	}
	if items[2].ID != "openwiki" || items[2].InstallCommand != "npm install --global openwiki@0.2.0" {
		t.Fatalf("expected pinned OpenWiki infrastructure metadata, got %#v", items[2])
	}
	if items[3].ID != "gbrain" || items[3].InstallCommand != "bun install --global github:garrytan/gbrain#f72de97943eb9dc1292a80f85d19db7e311855dc" {
		t.Fatalf("expected pinned GBrain infrastructure metadata, got %#v", items[3])
	}
	for _, item := range items {
		if item.Name == "" || item.Kind == "" || item.Status == "" || item.InstallCommand == "" || len(item.CommonCommands) == 0 {
			t.Fatalf("expected complete infrastructure card and drawer metadata, got %#v", item)
		}
	}
}

func TestInfrastructureCatalogExposesCuratedThirdPartyCandidates(t *testing.T) {
	server := NewServerWithInfrastructureService(catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}))

	var items []struct {
		ID             string `json:"id"`
		Name           string `json:"name"`
		Source         string `json:"source"`
		Installable    bool   `json:"installable"`
		GitHubURL      string `json:"githubUrl"`
		InstallCommand string `json:"installCommand"`
	}
	getJSON(t, server, "/api/infrastructure/catalog", &items)

	if len(items) == 0 {
		t.Fatal("expected curated third-party infrastructure catalog items")
	}
	foundRepomix := false
	for _, item := range items {
		if item.ID == "repomix" {
			foundRepomix = true
			if item.Source != "third_party" || !item.Installable {
				t.Fatalf("expected repomix to be installable third-party infra, got %#v", item)
			}
			if item.GitHubURL != "https://github.com/yamadashy/repomix" || item.InstallCommand != "npm install -g repomix" {
				t.Fatalf("expected repomix install metadata, got %#v", item)
			}
		}
		if item.ID == "rtk" || item.ID == "codegraph" {
			t.Fatalf("catalog should contain optional third-party candidates only, got %#v", item)
		}
	}
	if !foundRepomix {
		t.Fatalf("expected repomix in third-party catalog, got %#v", items)
	}
}

func TestInfrastructureInstallUsesAllowlistedThirdPartyCommand(t *testing.T) {
	var calls []string
	runner := catalog.InfrastructureCommandRunnerFunc(func(name string, args ...string) (string, error) {
		call := strings.TrimSpace(name + " " + strings.Join(args, " "))
		calls = append(calls, call)
		switch call {
		case "npm install -g repomix":
			return "added repomix\n", nil
		case "repomix --version":
			return "repomix 1.2.3\n", nil
		default:
			t.Fatalf("unexpected command: %s", call)
			return "", nil
		}
	})
	// A temporary tool root keeps the install registry out of the real home directory.
	server := NewServerWithInfrastructureService(catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{Runner: runner, ToolRoot: t.TempDir()}))

	response := requestJSON(t, server, http.MethodPost, "/api/infrastructure/repomix/install", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected repomix install status 200, got %d", response.Code)
	}
	var installed struct {
		ID          string `json:"id"`
		Source      string `json:"source"`
		Status      string `json:"status"`
		Version     string `json:"version"`
		Output      string `json:"output"`
		Installable bool   `json:"installable"`
	}
	decodeJSON(t, response, &installed)
	if installed.ID != "repomix" || installed.Source != "third_party" || installed.Status != "ready" || installed.Version != "1.2.3" || !installed.Installable {
		t.Fatalf("unexpected installed repomix response: %#v", installed)
	}
	if !strings.Contains(installed.Output, "added repomix") {
		t.Fatalf("expected install output to be preserved, got %#v", installed)
	}
	wantCalls := []string{
		"npm install -g repomix",
		"repomix --version",
	}
	if strings.Join(calls, "|") != strings.Join(wantCalls, "|") {
		t.Fatalf("expected allowlisted install calls %#v, got %#v", wantCalls, calls)
	}
}

func TestInfrastructureCheckAndCodegraphUpdateEndpoints(t *testing.T) {
	var calls []string
	runner := catalog.InfrastructureCommandRunnerFunc(func(name string, args ...string) (string, error) {
		call := strings.TrimSpace(name + " " + strings.Join(args, " "))
		calls = append(calls, call)
		switch call {
		case "codegraph --version":
			return "1.0.1\n", nil
		case "codegraph upgrade --check":
			return "Update available: 1.0.2\n", nil
		case "codegraph upgrade":
			return "Updated CodeGraph to 1.0.2\n", nil
		default:
			t.Fatalf("unexpected command: %s", call)
			return "", nil
		}
	})
	server := NewServerWithInfrastructureService(catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{Runner: runner}))

	checkResponse := requestJSON(t, server, http.MethodPost, "/api/infrastructure/codegraph/check", "")
	if checkResponse.Code != http.StatusOK {
		t.Fatalf("expected codegraph check status 200, got %d", checkResponse.Code)
	}
	var checked struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Output  string `json:"output"`
	}
	decodeJSON(t, checkResponse, &checked)
	if checked.ID != "codegraph" || checked.Version != "1.0.1" || !strings.Contains(checked.Output, "Update available") {
		t.Fatalf("unexpected codegraph check result: %#v", checked)
	}

	updateResponse := requestJSON(t, server, http.MethodPost, "/api/infrastructure/codegraph/update", "")
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("expected codegraph update status 200, got %d", updateResponse.Code)
	}
	var updated struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Output  string `json:"output"`
	}
	decodeJSON(t, updateResponse, &updated)
	if updated.ID != "codegraph" || updated.Version != "1.0.1" || !strings.Contains(updated.Output, "Updated CodeGraph") {
		t.Fatalf("unexpected codegraph update result: %#v", updated)
	}
	wantCalls := []string{
		"codegraph --version",
		"codegraph upgrade --check",
		"codegraph upgrade",
		"codegraph --version",
	}
	if strings.Join(calls, "|") != strings.Join(wantCalls, "|") {
		t.Fatalf("expected allowlisted codegraph calls %#v, got %#v", wantCalls, calls)
	}
}

func TestInfrastructureRTKUpdateUsesDedicatedUpdater(t *testing.T) {
	rtkUpdater := catalog.InfrastructureUpdaterFunc(func() (string, error) {
		return "Downloaded GitHub release asset and replaced rtk.exe\nrtk 0.43.0", nil
	})
	server := NewServerWithInfrastructureService(catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{RTKUpdater: rtkUpdater}))

	response := requestJSON(t, server, http.MethodPost, "/api/infrastructure/rtk/update", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected rtk update status 200, got %d", response.Code)
	}
	var body struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Output  string `json:"output"`
	}
	decodeJSON(t, response, &body)
	if body.ID != "rtk" || body.Version != "0.43.0" || !strings.Contains(body.Output, "GitHub release asset") {
		t.Fatalf("unexpected rtk update response: %#v", body)
	}
}

func TestLocalDirectoriesEndpointListsOnlyDirectories(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, "btd-game-server/.keep", "")
	writeHTTPTestFile(t, root, "nexus-agents/.keep", "")
	writeHTTPTestFile(t, root, "notes.txt", "not a directory")

	server := NewServer()
	var body struct {
		Path    string `json:"path"`
		Parent  string `json:"parent"`
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	getJSON(t, server, "/api/local-directories?path="+url.QueryEscape(root), &body)

	if body.Path != root {
		t.Fatalf("expected current path %q, got %#v", root, body)
	}
	if body.Parent == "" {
		t.Fatalf("expected parent path, got %#v", body)
	}
	names := []string{}
	for _, entry := range body.Entries {
		names = append(names, entry.Name)
		if entry.Path == "" {
			t.Fatalf("expected entry path, got %#v", entry)
		}
	}
	if !containsString(names, "btd-game-server") || !containsString(names, "nexus-agents") {
		t.Fatalf("expected child directories, got %#v", names)
	}
	if containsString(names, "notes.txt") {
		t.Fatalf("expected files to be hidden, got %#v", names)
	}
}

func TestLocalDirectoriesEndpointWithoutPathListsChooserRoots(t *testing.T) {
	server := NewServer()
	var body struct {
		Path   string `json:"path"`
		Parent string `json:"parent"`
		Roots  []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"roots"`
		Shortcuts []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"shortcuts"`
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	getJSON(t, server, "/api/local-directories", &body)

	if body.Path != "" || body.Parent != "" {
		t.Fatalf("expected root chooser response without selected path, got %#v", body)
	}
	if len(body.Roots) == 0 {
		t.Fatalf("expected at least one chooser root entry, got %#v", body)
	}
	if len(body.Shortcuts) == 0 {
		t.Fatalf("expected chooser shortcuts for Explorer-style navigation, got %#v", body)
	}
	for _, entry := range body.Roots {
		if entry.Name == "" || entry.Path == "" {
			t.Fatalf("expected chooser root entries to include name and path, got %#v", body)
		}
		if strings.Contains(strings.ToLower(entry.Path), `workspace\src`) {
			t.Fatalf("expected root chooser not to default to workspace src, got %#v", body)
		}
	}
}

func TestLocalDirectoriesEndpointIncludesExplorerNavigationMetadata(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, "project-a/.keep", "")

	server := NewServer()
	var body struct {
		Path  string `json:"path"`
		Roots []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"roots"`
		Shortcuts []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"shortcuts"`
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	getJSON(t, server, "/api/local-directories?path="+url.QueryEscape(root), &body)

	if body.Path != root {
		t.Fatalf("expected current path %q, got %#v", root, body)
	}
	if len(body.Roots) == 0 {
		t.Fatalf("expected roots on directory browsing response, got %#v", body)
	}
	if len(body.Shortcuts) == 0 {
		t.Fatalf("expected shortcuts on directory browsing response, got %#v", body)
	}
}

func TestLocalDirectoryPickerEndpointReturnsNativeSelection(t *testing.T) {
	root := t.TempDir()
	server := NewServerWithLocalDirectoryPicker(LocalDirectoryPickerFunc(func() (string, bool, error) {
		return root, true, nil
	}))

	response := requestJSON(t, server, http.MethodPost, "/api/local-directory-picker", "")
	if response.Code != http.StatusOK {
		t.Fatalf("expected native picker status 200, got %d", response.Code)
	}
	var body struct {
		Path     string `json:"path"`
		Selected bool   `json:"selected"`
	}
	decodeJSON(t, response, &body)
	if body.Path != root || !body.Selected {
		t.Fatalf("expected selected native folder path, got %#v", body)
	}
}

func TestLocalDirectoryPickerEndpointNoSelection(t *testing.T) {
	server := NewServerWithLocalDirectoryPicker(LocalDirectoryPickerFunc(func() (string, bool, error) {
		return "", false, nil
	}))

	response := requestJSON(t, server, http.MethodPost, "/api/local-directory-picker", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("expected canceled native picker status 204, got %d", response.Code)
	}
}

func TestDefaultLocalDirectoryPickerHasShortTimeout(t *testing.T) {
	if defaultLocalDirectoryPickerTimeout <= 0 || defaultLocalDirectoryPickerTimeout > 5*time.Second {
		t.Fatalf("expected native picker timeout to be short enough for Web fallback, got %s", defaultLocalDirectoryPickerTimeout)
	}
}

func TestModelRouteResolveEndpoint(t *testing.T) {
	server := NewServer()

	tests := []struct {
		name            string
		path            string
		wantProvider    string
		wantTarget      string
		wantPassthrough bool
	}{
		{
			name:            "codex gpt-5.6 sol passthrough",
			path:            "/api/model-routes/resolve?client=codex&model=gpt-5.6-sol",
			wantProvider:    "ChatGPT Subscription",
			wantTarget:      "gpt-5.6-sol",
			wantPassthrough: true,
		},
		{
			name:            "codex gpt-5.6 terra passthrough",
			path:            "/api/model-routes/resolve?client=codex&model=gpt-5.6-terra",
			wantProvider:    "ChatGPT Subscription",
			wantTarget:      "gpt-5.6-terra",
			wantPassthrough: true,
		},
		{
			name:            "codex gpt-5.6 luna passthrough",
			path:            "/api/model-routes/resolve?client=codex&model=gpt-5.6-luna",
			wantProvider:    "ChatGPT Subscription",
			wantTarget:      "gpt-5.6-luna",
			wantPassthrough: true,
		},
		{
			name:            "codex gpt-6-luna passthrough",
			path:            "/api/model-routes/resolve?client=codex&model=gpt-6-luna",
			wantProvider:    "ChatGPT Subscription",
			wantTarget:      "gpt-6-luna",
			wantPassthrough: true,
		},
		{
			name:            "codex gpt-5.4-mini subscription passthrough",
			path:            "/api/model-routes/resolve?client=codex&model=gpt-5.4-mini",
			wantProvider:    "ChatGPT Subscription",
			wantTarget:      "gpt-5.4-mini",
			wantPassthrough: true,
		},
		{
			name:         "codex deepseek flash to winky",
			path:         "/api/model-routes/resolve?client=codex&model=deepseek-v4-flash",
			wantProvider: "Winky DeepSeek",
			wantTarget:   "deepseek-v4-flash",
		},
		{
			name:         "codex glm 5.2 to winky",
			path:         "/api/model-routes/resolve?client=codex&model=glm-5.2",
			wantProvider: "Winky GLM",
			wantTarget:   "glm-5.2",
		},
		{
			name:         "codex glm 5.1 to winky",
			path:         "/api/model-routes/resolve?client=codex&model=glm-5.1",
			wantProvider: "Winky GLM",
			wantTarget:   "glm-5.1",
		},
		{
			name:         "codex claude sonnet 5 to winky",
			path:         "/api/model-routes/resolve?client=codex&model=claude-sonnet-5",
			wantProvider: "Winky Claude",
			wantTarget:   "claude-sonnet-5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body struct {
				Provider    string `json:"provider"`
				TargetModel string `json:"targetModel"`
				Passthrough bool   `json:"passthrough"`
			}
			getJSON(t, server, tt.path, &body)
			if body.Provider != tt.wantProvider {
				t.Fatalf("expected provider %q, got %q", tt.wantProvider, body.Provider)
			}
			if body.TargetModel != tt.wantTarget {
				t.Fatalf("expected target model %q, got %q", tt.wantTarget, body.TargetModel)
			}
			if body.Passthrough != tt.wantPassthrough {
				t.Fatalf("expected passthrough %v, got %v", tt.wantPassthrough, body.Passthrough)
			}
		})
	}
}

func TestModelRouteResolveMissReturnsNotFound(t *testing.T) {
	server := NewServer()
	response := requestJSON(t, server, http.MethodGet, "/api/model-routes/resolve?client=codex&model=unknown-model", "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected unknown route to return 404, got %d", response.Code)
	}
}

func TestCodexRouterCatalogAndModelsEndpoints(t *testing.T) {
	server := NewServer()

	var catalogBody struct {
		Models []struct {
			Slug                  string `json:"slug"`
			DisplayName           string `json:"display_name"`
			ApplyPatchToolType    string `json:"apply_patch_tool_type"`
			DefaultReasoningLevel string `json:"default_reasoning_level"`
		} `json:"models"`
	}
	getJSON(t, server, "/proxy/codex/model-catalog.json", &catalogBody)
	if len(catalogBody.Models) == 0 {
		t.Fatal("expected Codex model catalog entries")
	}
	foundGPT := false
	foundDeepSeek := false
	foundGLM := false
	foundClaude := false
	for _, model := range catalogBody.Models {
		if model.Slug == "gpt-5.6-sol" {
			foundGPT = model.DisplayName != "" && model.ApplyPatchToolType == "freeform"
		}
		// Hybrid mode: DeepSeek is exposed under a built-in GPT slug so the
		// Codex picker renders it; the DisplayName carries the real model name.
		if model.Slug == "deepseek-v4-pro" {
			foundDeepSeek = model.DisplayName == "DeepSeek V4 Pro" && model.DefaultReasoningLevel == "high"
		}
		if model.Slug == "glm-5.2" {
			foundGLM = model.DisplayName == "GLM-5.2" && model.DefaultReasoningLevel == "none"
		}
		if model.Slug == "claude-sonnet-5" {
			foundClaude = model.DisplayName == "Claude Sonnet 5" && model.DefaultReasoningLevel == "high"
		}
	}
	if !foundGPT || !foundDeepSeek || !foundGLM || !foundClaude {
		t.Fatalf("expected catalog to include GPT subscription, DeepSeek, GLM, and Claude models, got %#v", catalogBody.Models)
	}

	var modelsBody struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	getJSON(t, server, "/proxy/codex/v1/models", &modelsBody)
	foundModelGPT := false
	foundModelDeepSeek := false
	foundModelGLM := false
	foundModelClaude := false
	for _, model := range modelsBody.Data {
		foundModelGPT = foundModelGPT || model.ID == "gpt-5.6-sol"
		foundModelDeepSeek = foundModelDeepSeek || model.ID == "deepseek-v4-flash"
		foundModelGLM = foundModelGLM || model.ID == "glm-5.2"
		foundModelClaude = foundModelClaude || model.ID == "claude-sonnet-5"
	}
	if modelsBody.Object != "list" || !foundModelGPT || !foundModelDeepSeek || !foundModelGLM || !foundModelClaude {
		t.Fatalf("expected OpenAI-compatible model list with GPT, DeepSeek, GLM, and Claude models, got %#v", modelsBody)
	}
}

func TestCodexRouterResponsesConvertsDeepSeekChatCompletion(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("expected chat completions upstream path, got %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer provider-key" {
			t.Fatalf("expected provider authorization header, got %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode upstream request: %v", err)
		}
		if body.Model != "deepseek-v4-pro" || body.Stream {
			t.Fatalf("unexpected upstream body: %#v", body)
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "hello" {
			t.Fatalf("expected system instructions and user input messages, got %#v", body.Messages)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":     "chatcmpl_test",
			"object": "chat.completion",
			"choices": []map[string]any{{
				"message": map[string]any{
					"role":    "assistant",
					"content": "hello from deepseek",
				},
			}},
			"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 4, "total_tokens": 7},
		})
	}))
	defer upstream.Close()

	server := NewServerWithCodexRouter(codexrouter.NewService(codexrouter.Config{
		DefaultModel: "deepseek-v4-pro",
		Routes: []codexrouter.Route{{
			ID:          "deepseek-v4-pro",
			DisplayName: "DeepSeek V4 Pro",
			API:         "chat_completions",
			BaseURL:     upstream.URL + "/v1",
			Model:       "deepseek-v4-pro",
			Provider:    "Winky DeepSeek",
			AuthMode:    "api_key",
			APIKey:      "provider-key",
		}},
	}))

	response := requestJSON(t, server, http.MethodPost, "/proxy/codex/v1/responses", `{"model":"deepseek-v4-pro","instructions":"be brief","input":"hello","stream":true}`)
	if response.Code != http.StatusOK {
		t.Fatalf("expected responses status 200, got %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected event-stream response, got %q", response.Header().Get("Content-Type"))
	}
	body := response.Body.String()
	if !strings.Contains(body, "response.completed") || !strings.Contains(body, "hello from deepseek") || !strings.Contains(body, `"total_tokens":7`) {
		t.Fatalf("expected SSE response event with converted text and usage, got %s", body)
	}
}

func TestCodexRouterResponsesPassesGPTSubscriptionBearer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" {
			t.Fatalf("expected Codex backend responses path, got %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer codex-token" {
			t.Fatalf("expected Codex bearer passthrough, got %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Model string `json:"model"`
			Input string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode upstream request: %v", err)
		}
		if body.Model != "gpt-6-luna" || body.Input != "hello gpt" {
			t.Fatalf("unexpected passthrough body: %#v", body)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":          "resp_subscription",
			"object":      "response",
			"status":      "completed",
			"model":       "gpt-6-luna",
			"output_text": "hello from subscription",
		})
	}))
	defer upstream.Close()

	server := NewServerWithCodexRouter(codexrouter.NewService(codexrouter.Config{
		DefaultModel: "gpt-6-luna",
		Routes: []codexrouter.Route{{
			ID:          "gpt-6-luna",
			DisplayName: "GPT-6 Luna",
			API:         "responses",
			BaseURL:     upstream.URL + "/backend-api/codex",
			Model:       "gpt-6-luna",
			Provider:    "Codex subscription",
			AuthMode:    "codex_openai",
		}},
	}))

	request := httptest.NewRequest(http.MethodPost, "/proxy/codex/v1/responses", strings.NewReader(`{"model":"gpt-6-luna","input":"hello gpt"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer codex-token")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected passthrough status 200, got %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "hello from subscription") {
		t.Fatalf("expected passthrough body, got %s", response.Body.String())
	}
}

func TestCodexModelProbeRequiresLocalRequest(t *testing.T) {
	server := NewServer()

	remote := httptest.NewRequest(http.MethodPost, "/api/debug/codex-model-probe", strings.NewReader(`{"models":["gpt-5.6-luna"]}`))
	remote.RemoteAddr = "203.0.113.9:12345"
	remote.Header.Set("Content-Type", "application/json")
	remote.Header.Set("Authorization", "Bearer codex-token")
	remoteResponse := httptest.NewRecorder()
	server.ServeHTTP(remoteResponse, remote)
	if remoteResponse.Code != http.StatusForbidden {
		t.Fatalf("expected remote status 403, got %d", remoteResponse.Code)
	}
}

func TestCodexModelProbeEndpointProbesCandidates(t *testing.T) {
	var capturedModels []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" {
			t.Fatalf("expected Codex backend responses path, got %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer codex-token" {
			t.Fatalf("expected Codex bearer passthrough, got %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode upstream request: %v", err)
		}
		capturedModels = append(capturedModels, body["model"].(string))
		if body["model"] == "gpt-5.6-luna-preview" {
			writeJSON(w, http.StatusOK, map[string]any{"status": "completed"})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Model not found"})
	}))
	defer upstream.Close()

	server := NewServerWithCodexRouter(codexrouter.NewService(codexrouter.Config{
		DefaultModel: "gpt-6-luna",
		Routes: []codexrouter.Route{{
			ID:       "gpt-6-luna",
			API:      "responses",
			BaseURL:  upstream.URL + "/backend-api/codex",
			Model:    "gpt-6-luna",
			AuthMode: "codex_openai",
		}},
	}))

	request := httptest.NewRequest(http.MethodPost, "/api/debug/codex-model-probe", strings.NewReader(`{"models":["gpt-5.6-luna","gpt-5.6-luna-preview"]}`))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer codex-token")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected probe status 200, got %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Results []struct {
			Model      string `json:"model"`
			StatusCode int    `json:"statusCode"`
			Body       string `json:"body"`
		} `json:"results"`
	}
	decodeJSON(t, response, &body)
	if len(body.Results) != 2 || body.Results[0].StatusCode != http.StatusNotFound || body.Results[1].StatusCode != http.StatusOK {
		t.Fatalf("unexpected probe response: %#v", body)
	}
	if strings.Join(capturedModels, ",") != "gpt-5.6-luna,gpt-5.6-luna-preview" {
		t.Fatalf("unexpected probed models: %#v", capturedModels)
	}
}

func numberValueForHTTPTest(value any) float64 {
	switch typed := value.(type) {
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case float64:
		return typed
	case json.Number:
		result, _ := typed.Float64()
		return result
	default:
		return 0
	}
}

func assertTemplateIDs[T any](t *testing.T, label string, items []T, want []string) {
	t.Helper()
	if len(items) != len(want) {
		t.Fatalf("expected %d %s templates, got %d", len(want), label, len(items))
	}
	found := make(map[string]bool, len(items))
	for _, item := range items {
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatalf("marshal %s template item: %v", label, err)
		}
		var body struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatalf("unmarshal %s template item id: %v", label, err)
		}
		found[body.ID] = true
	}
	for _, id := range want {
		if !found[id] {
			t.Fatalf("expected %s template %s, got %#v", label, id, found)
		}
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func hasTemplateMarkdownPath(values []string, prefix string) bool {
	for _, value := range values {
		if strings.HasPrefix(value, prefix) && strings.HasSuffix(value, ".md") {
			return true
		}
	}
	return false
}

func TestUserSkillEndpointsInstallAndUninstall(t *testing.T) {
	skillsRoot := t.TempDir()
	home := t.TempDir()
	writeHTTPTestFile(t, skillsRoot, "demo/SKILL.md", "---\nname: demo\ndescription: Demo user skill\n---\n# Demo\n")
	service := catalog.NewUserSkillService(catalog.UserSkillServiceOptions{SkillsRoot: skillsRoot, HomeDir: home})
	server := NewServerWithUserSkillService(service)

	var items []catalog.UserSkillItem
	getJSON(t, server, "/api/user-skills", &items)
	if len(items) != 1 || items[0].ID != "demo" {
		t.Fatalf("unexpected user skill list: %#v", items)
	}

	response := requestJSON(t, server, http.MethodPost, "/api/user-skills/demo/install", "")
	if response.Code != http.StatusOK {
		t.Fatalf("install user skill: expected status 200, got %d: %s", response.Code, response.Body.String())
	}
	var installed catalog.UserSkillItem
	decodeJSON(t, response, &installed)
	for _, target := range installed.Targets {
		if target.Status != "installed" {
			t.Fatalf("expected target %s installed, got %q", target.ID, target.Status)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo", "SKILL.md")); err != nil {
		t.Fatalf("expected claude copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "demo", "SKILL.md")); err != nil {
		t.Fatalf("expected codex copy: %v", err)
	}

	response = requestJSON(t, server, http.MethodPost, "/api/user-skills/demo/uninstall", "")
	if response.Code != http.StatusOK {
		t.Fatalf("uninstall user skill: expected status 200, got %d: %s", response.Code, response.Body.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("expected claude copy removed, got %v", err)
	}
}

func TestProjectCodeGraphEnsureRejectsGraphifyProvider(t *testing.T) {
	root := t.TempDir()
	store := catalog.NewStore()
	project, err := store.ImportProject(catalog.ProjectInput{Name: "graphify-project", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	profile := knowledgesync.DefaultProfile()
	profile.CodeGraph.Provider = "graphify"
	if err := knowledgesync.SaveProfile(root, profile); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	var calls []string
	infrastructure := catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{
		Runner: catalog.InfrastructureCommandRunnerFunc(func(name string, args ...string) (string, error) {
			calls = append(calls, strings.Join(append([]string{name}, args...), " "))
			return "", nil
		}),
	})
	server := newServer(store, infrastructure, codexrouter.NewService(codexrouter.DefaultConfig()))
	response := requestJSON(t, server, http.MethodPost, "/api/projects/"+project.ID+"/codegraph/ensure", "")
	if response.Code == http.StatusOK {
		t.Fatalf("expected graphify project to reject CodeGraph ensure: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "使用 Graphify") {
		t.Fatalf("expected a clear Graphify message, got %s", response.Body.String())
	}
	if len(calls) != 0 {
		t.Fatalf("CodeGraph commands must not run for a graphify project: %#v", calls)
	}
}
