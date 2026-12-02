package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/projectjobs"
)

type statusGraphifyClient struct {
	status knowledgesync.GraphStatus
}

func (c statusGraphifyClient) Status(projectRoot string) knowledgesync.GraphStatus {
	return c.status
}

func (c statusGraphifyClient) Refresh(ctx context.Context, projectRoot string) (knowledgesync.GraphStatus, error) {
	return c.status, nil
}

func writeStatusFixture(t *testing.T, root string) {
	t.Helper()
	writeHTTPTestFile(t, root, "graphify-out/graph.json", "{}\n")
	writeHTTPTestFile(t, root, "docs/guide.md", "# Guide\n\nStatus fixture.\n")
}

func TestKnowledgeStatus(t *testing.T) {
	t.Setenv("WINKY_API_KEY", "super-secret-status-key")
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")

	migratedRoot := t.TempDir()
	writeStatusFixture(t, migratedRoot)
	profile := knowledgesync.DefaultProfile()
	profile.Migration.Version = knowledgesync.CurrentMigrationVersion
	if err := knowledgesync.SaveProfile(migratedRoot, profile); err != nil {
		t.Fatal(err)
	}
	domain := knowledgemap.Domain{ID: "demo", Entries: []knowledgemap.Entry{{
		ID: "e1", Title: "Old entry", Status: knowledgemap.StatusStale, Basis: "c1",
		Targets: []knowledgemap.Target{{Path: "docs/guide.md", Symbol: "", Hash: "abc"}},
	}}}
	if err := knowledgemap.SaveDomain(migratedRoot, domain, ""); err != nil {
		t.Fatal(err)
	}

	notMigratedRoot := t.TempDir()
	writeHTTPTestFile(t, notMigratedRoot, "docs/guide.md", "# Guide\n")
	if err := knowledgesync.SaveProfile(notMigratedRoot, knowledgesync.DefaultProfile()); err != nil {
		t.Fatal(err)
	}

	noGraphifyRoot := t.TempDir()
	writeStatusFixture(t, noGraphifyRoot)
	noGraphifyProfile := knowledgesync.DefaultProfile()
	noGraphifyProfile.Migration.Version = knowledgesync.CurrentMigrationVersion
	if err := knowledgesync.SaveProfile(noGraphifyRoot, noGraphifyProfile); err != nil {
		t.Fatal(err)
	}

	oldProjectRoot := t.TempDir()
	writeStatusFixture(t, oldProjectRoot)
	if err := knowledgesync.SaveProfile(oldProjectRoot, knowledgesync.DefaultProfile()); err != nil {
		t.Fatal(err)
	}

	// A project migrated by the CodeGraph-era version (migration.version 1) still runs the retired
	// setup, so it is offered the upgrade instead of being reported as migrated.
	codeGraphEraRoot := t.TempDir()
	writeStatusFixture(t, codeGraphEraRoot)
	codeGraphEraProfile := knowledgesync.DefaultProfile()
	codeGraphEraProfile.Migration.Version = 1
	if err := knowledgesync.SaveProfile(codeGraphEraRoot, codeGraphEraProfile); err != nil {
		t.Fatal(err)
	}

	historyStateDir := t.TempDir()
	history := projectjobs.NewHistory(historyStateDir)
	history.Record("migrated", projectjobs.HistoryEntry{Kind: "graph", Commit: "c1", At: time.Now().Add(-time.Minute), OK: true, Summary: "refreshed"})
	history.Record("migrated", projectjobs.HistoryEntry{Kind: "map", Commit: "c1", At: time.Now(), OK: false, Reason: "model missing"})

	store := catalog.NewStoreFromData(catalog.BootstrapData{
		Projects: []catalog.Project{
			{ID: "migrated", Name: "Migrated", Path: migratedRoot, LocalPath: migratedRoot},
			{ID: "not-migrated", Name: "Not migrated", Path: notMigratedRoot, LocalPath: notMigratedRoot},
			{ID: "no-graphify", Name: "No graphify", Path: noGraphifyRoot, LocalPath: noGraphifyRoot},
			{ID: "old-project", Name: "Old", Path: oldProjectRoot, LocalPath: oldProjectRoot},
			{ID: "codegraph-era", Name: "CodeGraph era", Path: codeGraphEraRoot, LocalPath: codeGraphEraRoot},
		},
		ProjectConfigSets: map[string][]catalog.ProjectCopy{"migrated": {}, "not-migrated": {}, "no-graphify": {}, "old-project": {}, "codegraph-era": {}},
	}, nil, nil)
	service := knowledgesync.NewService(knowledgesync.ServiceOptions{
		SourceIndexDir: t.TempDir(),
		History:        history,
		Graphify:       statusGraphifyClient{status: knowledgesync.GraphStatus{Installed: true, Version: "graphify 0.9.123", RefreshedAt: "2026-12-01T00:00:00Z"}},
		MCPCheck:       func(ctx context.Context) (bool, string) { return true, "" },
	})
	t.Cleanup(func() { _ = service.Close() })
	server := NewServerWithStoreAndKnowledgeSync(store, service)

	response := requestJSON(t, server, http.MethodGet, "/api/projects/migrated/knowledge/status", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d: %s", response.Code, response.Body.String())
	}
	var status knowledgesync.KnowledgeStatus
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Migrated || !status.Graph.Installed || status.Map.Domains != 1 || status.Map.Entries != 1 || status.Map.Stale != 1 {
		t.Fatalf("migrated status = %#v", status)
	}
	if len(status.History["graph"]) != 1 || len(status.History["map"]) != 1 || status.History["map"][0].OK {
		t.Fatalf("status history = %#v", status.History)
	}
	if strings.Contains(response.Body.String(), "super-secret-status-key") {
		t.Fatalf("status response leaked an environment value")
	}

	notMigrated := requestStatus(t, server, "not-migrated")
	if notMigrated.Migrated {
		t.Fatalf("project without migration marker reported as migrated: %#v", notMigrated)
	}
	oldProject := requestStatus(t, server, "old-project")
	if oldProject.Migrated {
		t.Fatalf("old project without marker reported as migrated")
	}
	if codeGraphEra := requestStatus(t, server, "codegraph-era"); codeGraphEra.Migrated {
		t.Fatalf("a migration.version 1 project must be offered the upgrade: %#v", codeGraphEra)
	}

	noGraphifyService := knowledgesync.NewService(knowledgesync.ServiceOptions{
		SourceIndexDir: t.TempDir(),
		Graphify:       statusGraphifyClient{status: knowledgesync.GraphStatus{Installed: false, Reason: "graphify 未安装"}},
		MCPCheck:       func(ctx context.Context) (bool, string) { return true, "" },
	})
	t.Cleanup(func() { _ = noGraphifyService.Close() })
	noGraphify := requestStatus(t, NewServerWithStoreAndKnowledgeSync(store, noGraphifyService), "no-graphify")
	if noGraphify.Graph.Installed || noGraphify.Graph.Reason == "" {
		t.Fatalf("missing graphify status = %#v", noGraphify.Graph)
	}

	// A new service instance keeps reading the persisted history.
	rebuildService := knowledgesync.NewService(knowledgesync.ServiceOptions{
		SourceIndexDir: t.TempDir(),
		History:        projectjobs.NewHistory(historyStateDir),
		MCPCheck:       func(ctx context.Context) (bool, string) { return true, "" },
	})
	t.Cleanup(func() { _ = rebuildService.Close() })
	rebuildServer := NewServerWithStoreAndKnowledgeSync(store, rebuildService)
	rebuilt := requestStatus(t, rebuildServer, "migrated")
	if len(rebuilt.History["graph"]) != 1 || len(rebuilt.History["map"]) != 1 {
		t.Fatalf("history was not restored: %#v", rebuilt.History)
	}
}

func requestStatus(t *testing.T, server http.Handler, projectID string) knowledgesync.KnowledgeStatus {
	t.Helper()
	response := requestJSON(t, server, http.MethodGet, "/api/projects/"+projectID+"/knowledge/status", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d: %s", response.Code, response.Body.String())
	}
	var status knowledgesync.KnowledgeStatus
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	return status
}
