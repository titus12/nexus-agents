package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/codexrouter"
	"nexus-agents/internal/knowledgesync"
)

func TestRemovedLegacyRoutes(t *testing.T) {
	root := t.TempDir()
	writeHTTPTestFile(t, root, "docs/guide.md", "# Guide\n\nlegacy-route-marker\n")
	writeHTTPTestFile(t, root, "KnowledgeBase/Setting.yaml", "version: 1\n")
	if err := knowledgesync.SaveProfile(root, knowledgesync.DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	store := catalog.NewStoreFromData(catalog.BootstrapData{
		Projects:          []catalog.Project{{ID: "p1", Name: "P1", Path: root, LocalPath: root}},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"p1": {}},
	}, nil, nil)
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	handler := newServerWithKnowledgeSyncOptions(store, catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}),
		codexrouter.NewService(codexrouter.DefaultConfig()), defaultLocalDirectoryPicker{}, service)

	for _, legacy := range []string{
		"/api/projects/p1/knowledge",
		"/api/projects/p1/knowledge/sync-profile",
		"/api/projects/p1/knowledge/sync-status",
		"/api/projects/p1/knowledge/discovery-preview",
		"/api/projects/p1/knowledge/initialize-preview",
		"/api/projects/p1/knowledge/check-updates",
		"/api/projects/p1/knowledge/runs",
		"/api/projects/p1/knowledge/proposals",
		"/api/projects/p1/knowledge/directory",
		"/api/projects/p1/knowledge/validate",
		"/api/projects/p1/knowledge/route",
		"/api/projects/p1/knowledge/render",
		"/api/projects/p1/knowledge/maintenance",
		"/api/projects/p1/knowledge/export",
		"/api/projects/p1/knowledge/graph/status",
		"/api/projects/p1/knowledge/graph/sync",
		"/api/projects/p1/knowledge/graph/rebuild",
	} {
		response := requestJSON(t, handler, http.MethodGet, legacy, "")
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404: %s", legacy, response.Code, response.Body.String())
		}
	}

	for _, kept := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/api/projects/p1/knowledge/global-relations"},
		{method: http.MethodGet, path: "/api/projects/p1/knowledge/retrieve?q=legacy-route-marker&mode=context"},
		{method: http.MethodGet, path: "/api/projects/p1/knowledge/status"},
		{method: http.MethodGet, path: "/api/projects/p1/knowledge/map/replace-preview"},
		{method: http.MethodPost, path: "/api/projects/p1/rescan"},
	} {
		response := requestJSON(t, handler, kept.method, kept.path, kept.body)
		if response.Code < 200 || response.Code >= 300 {
			t.Fatalf("kept route %s %s status = %d: %s", kept.method, kept.path, response.Code, response.Body.String())
		}
	}

	// The service wiring no longer starts a legacy scheduler or knowledge graph service.
	status := handler.(*Server).knowledgeSync.KnowledgeStatus(context.Background(), knowledgesync.ProjectRequest{ProjectID: "p1", ProjectRoot: root})
	if status.Migrated {
		t.Fatalf("project without a migration marker reported as migrated: %#v", status)
	}
}

func TestProjectsJSONNoKnowledgeSummary(t *testing.T) {
	server := NewServerWithStore(catalog.NewStore())
	response := requestJSON(t, server, http.MethodGet, "/api/projects", "")
	if response.Code != http.StatusOK {
		t.Fatalf("projects status = %d", response.Code)
	}
	if strings.Contains(response.Body.String(), "knowledgeSummary") {
		t.Fatalf("project JSON still exposes knowledgeSummary: %s", response.Body.String())
	}
}
