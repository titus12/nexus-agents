package knowledgedirectory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchUsesNavigationAndRanksCrossProjectInterfacesAndDocuments(t *testing.T) {
	client, server := t.TempDir(), t.TempDir()
	write := func(root, relative, content string) {
		t.Helper()
		name := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(client, ProjectDirectory+"/events/index.md", `---
type: Domain
navigation:
  - title: Telemetry intake
    searchText: ["用户问事件上报时，查看事件入队和上报入口"]
    targets:
      - kind: source
        path: src/NqpSdk.cs
        symbol: NqpSdk.Report
      - kind: source
        path: src/Upload.cs
        symbol: UploadCoordinator
  - title: 事件没发出去
    queries: ["为什么事件没有发出去"]
    targets:
      - kind: source
        path: src/Upload.cs
        symbol: UploadCoordinator
---
# 事件上报
`)
	write(client, ProjectDirectory+"/old/index.md", "---\ntitle: Event upload delivery\n---\nLegacy prose is not a search dependency.")
	write(client, "src/NqpSdk.cs", "entry")
	write(client, "src/Upload.cs", "client")
	write(client, "Docs/requirement/protocol.md", "# 域名协议类型下发需求")
	write(client, "Docs/implementation/protocol.md", "# 域名协议类型下发实施文档")
	write(server, "app/events.go", "route")
	write(server, "docs/protocol.md", "contract")
	write(server, "test/events_test.go", "test")
	roots := map[string]string{"sdk": client, "server": server}
	scoped := []Project{{ID: "sdk", Root: client}}
	relation := Relation{ID: "events", From: "sdk", To: "server", Feature: "event-upload", Interface: "POST /events",
		Entry: Entry{Title: "事件上报接口", Queries: []string{"事件上报"}, Targets: []Target{
			{Project: "sdk", Kind: "source", Path: "src/Upload.cs", Symbol: "UploadCoordinator"},
			{Project: "server", Kind: "source", Path: "app/events.go", Symbol: "handlePostEvents"},
			{Project: "server", Kind: "contract", Path: "docs/protocol.md"},
			{Project: "server", Kind: "test", Path: "test/events_test.go"},
		}},
	}
	find := func(query string) []Result {
		t.Helper()
		result := Search("sdk", scoped, roots, []Relation{relation}, query, 4)
		if len(result) == 0 || len(result[0].Targets) == 0 {
			t.Fatalf("%s: no results", query)
		}
		return result
	}
	overview := Search("sdk", scoped, roots, nil, "帮我查看事件上报", 4)
	if len(overview) == 0 || overview[0].Targets[0].Symbol != "NqpSdk.Report" {
		t.Fatalf("overview first target = %+v", overview)
	}
	if got := find("为什么事件没发出去")[0].Targets[0].Symbol; got != "UploadCoordinator" {
		t.Fatalf("failure investigation first target = %q", got)
	}
	if got := find("帮我测试事件上报接口")[0]; got.Scope != "global" || got.Targets[0].Kind != "contract" || got.Targets[1].Project != "sdk" || got.Targets[2].Symbol != "handlePostEvents" || got.Targets[3].Kind != "test" {
		t.Fatalf("cross-project results = %+v", got)
	}
	docs := find("帮我找域名协议类型下发的需求和实施")
	var kinds []string
	for _, result := range docs {
		kinds = append(kinds, result.Targets[0].Kind)
	}
	if got := strings.Join(kinds, ","); !strings.Contains(got, "requirement") || !strings.Contains(got, "implementation") {
		t.Fatalf("document results = %s", got)
	}
	if got := Search("unrelated", nil, roots, []Relation{relation}, "事件上报接口", 4); len(got) != 0 {
		t.Fatalf("unrelated scope received global relation: %+v", got)
	}
}
