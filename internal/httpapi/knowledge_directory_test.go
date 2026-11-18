package httpapi

import (
	"net/http"
	"net/url"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgedirectory"
	"nexus-agents/internal/knowledgesync"
)

func TestKnowledgeDirectoryFindsValidatedGlobalRelationsOutsideLocalProject(t *testing.T) {
	client, service := t.TempDir(), t.TempDir()
	writeHTTPTestFile(t, client, "sdk.cs", "client")
	writeHTTPTestFile(t, service, "handler.go", "server")
	writeHTTPTestFile(t, service, "docs/protocol.md", "# 接口契约")
	store := catalog.NewStoreFromData(catalog.BootstrapData{Projects: []catalog.Project{
		{ID: "sdk", Name: "SDK", Path: client, LocalPath: client},
		{ID: "server", Name: "Server", Path: service, LocalPath: service},
	}}, nil, nil)
	server := NewServerWithStore(store)
	const globalURL = "/api/projects/server/knowledge/global-relations"
	created := requestJSON(t, server, http.MethodPut, globalURL, `{
		"feature":"event-upload","fromProject":"sdk","toProject":"server",
		"interface":"POST /events","title":"事件上报接口",
		"targets":[
			{"projectId":"sdk","kind":"source","path":"sdk.cs","symbol":"Send"},
			{"projectId":"server","kind":"source","path":"handler.go","symbol":"handlePostEvents"},
			{"projectId":"server","kind":"contract","path":"docs/protocol.md"}
		],
		"evidence":[
			{"projectId":"sdk","kind":"source","path":"sdk.cs"},
			{"projectId":"server","kind":"source","path":"handler.go"}
		]
	}`)
	if created.Code != http.StatusOK {
		t.Fatalf("save: %d %s", created.Code, created.Body.String())
	}
	var relation knowledgedirectory.StoredRelation
	decodeJSON(t, created, &relation)
	lookup := "/api/projects/sdk/knowledge/directory?q=" + url.QueryEscape("测试事件上报接口")
	found := requestJSON(t, server, http.MethodGet, lookup, "")
	if found.Code != http.StatusOK {
		t.Fatalf("find: %d %s", found.Code, found.Body.String())
	}
	var result knowledgesync.DirectoryResult
	decodeJSON(t, found, &result)
	if len(result.Entries) != 1 || result.Entries[0].Targets[0].Kind != "contract" || result.Entries[0].RelationID != relation.ID {
		t.Fatalf("directory result: %+v", result)
	}
	deleted := requestJSON(t, server, http.MethodDelete, globalURL+"?id="+url.QueryEscape(relation.ID), "")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	decodeJSON(t, requestJSON(t, server, http.MethodGet, lookup, ""), &result)
	if len(result.Entries) != 0 {
		t.Fatalf("deleted relation remains visible: %+v", result)
	}
}
