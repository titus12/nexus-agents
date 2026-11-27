package knowledgesync

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexus-agents/internal/knowledgebase"
	"nexus-agents/internal/knowledgedirectory"
)

func TestMergeNavigationIndexPreservesExistingPagesAndRelocatesCollisions(t *testing.T) {
	const knowledgeRoot = "KnowledgeBase/project"
	fullPagePath := knowledgeRoot + "/domains/client-session-authentication/index.md"
	overviewPath := knowledgeRoot + "/domains/project-network-quality-overview/index.md"
	navigationPath := fullPagePath
	fullPage := []byte("---\ntype: Domain\ntitle: Client Session Authentication\ndescription: Full authentication guide.\nresource: " + fullPagePath + "\ntags: [client-api]\ntimestamp: 2026-11-13T03:21:33Z\n---\n\n# Full authentication guide\n")
	overview := []byte("---\ntype: Domain\ntitle: Project Network Quality Overview\ndescription: Project quality overview.\nresource: " + overviewPath + "\ntags: [project-overview]\ntimestamp: 2026-11-17T15:12:30Z\n---\n\n# Project overview\n")
	navigation := []byte("---\ntype: Domain\ntitle: Client Session Authentication — Source Navigation\ndescription: Routes client authentication to source files.\nresource: " + navigationPath + "\ntags: [navigation]\nnavigation:\n  - title: Login\n    queries: [client login]\n    targets:\n      - kind: source\n        path: auth.go\n        symbol: Authenticate\n---\n\n# Client Session Authentication — Source Navigation\n")
	generated := map[string][]byte{navigationPath: navigation}
	fullPageSnapshot := append([]byte(nil), fullPage...)
	existing := map[string][]byte{fullPagePath: append([]byte(nil), fullPage...), overviewPath: overview}

	if err := mergeNavigationIndex(generated, existing, knowledgeRoot); err != nil {
		t.Fatal(err)
	}

	if _, ok := generated[fullPagePath]; ok {
		t.Fatal("generated bundle should not overwrite the existing full page")
	}
	if !bytes.Equal(existing[fullPagePath], fullPageSnapshot) {
		t.Fatal("existing full page was mutated")
	}
	if _, ok := generated[navigationPath]; ok {
		t.Fatal("colliding navigation page retained its original destination")
	}
	relocatedPath := knowledgeRoot + "/domains/client-session-authentication-source-navigation/index.md"
	if entries, err := knowledgedirectory.ParsePage(generated[relocatedPath]); err != nil || len(entries) != 1 {
		t.Fatalf("relocated page = %s, %v", generated[relocatedPath], err)
	}
	metadata, _, ok := knowledgebase.ParseFrontmatter(string(generated[relocatedPath]))
	if !ok || metadata.Resource != relocatedPath {
		t.Fatalf("relocated page resource = %q, parsed = %v", metadata.Resource, ok)
	}
	index := string(generated[knowledgeRoot+"/index.md"])
	for _, expected := range []string{
		"domains/client-session-authentication/index.md",
		"domains/client-session-authentication-source-navigation/index.md",
		"domains/project-network-quality-overview/index.md",
	} {
		if !strings.Contains(index, expected) {
			t.Fatalf("project index omitted %s: %s", expected, index)
		}
	}
}

func TestGlobalRelationsUpdateOneRecordAndEnforceLimit(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for _, root := range []string{src, dst} {
		if err := os.WriteFile(filepath.Join(root, "endpoint.go"), []byte("endpoint"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{}
	projects := []knowledgedirectory.Project{{ID: "sdk", Root: src}, {ID: "api", Root: dst}}
	targets := []knowledgedirectory.Target{{Project: "sdk", Path: "endpoint.go", Kind: "source"}, {Project: "api", Path: "endpoint.go", Kind: "source"}}
	input := knowledgedirectory.Relation{
		From: "sdk", To: "api", Feature: "events", Interface: "POST /events",
		Entry: knowledgedirectory.Entry{Title: "事件上报", Targets: targets}, Evidence: targets,
	}
	initial, err := service.SaveGlobalRelation("api", projects, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Title = "事件上报接口"
	replacement, err := service.SaveGlobalRelation("api", projects, input)
	if err != nil || initial.ID != replacement.ID {
		t.Fatalf("update = %+v, %v", replacement, err)
	}
	if _, err := service.SaveGlobalRelation("sdk", projects, input); err == nil {
		t.Fatal("same relationship was accepted in both repositories")
	}
	for i := 1; i < knowledgedirectory.MaxRelationsPerFeature; i++ {
		input.Interface = fmt.Sprintf("POST /events/%d", i)
		if _, err := service.SaveGlobalRelation("api", projects, input); err != nil {
			t.Fatal(err)
		}
	}
	input.Interface = "POST /events/overflow"
	if _, err := service.SaveGlobalRelation("api", projects, input); err == nil || !strings.Contains(err.Error(), "limit reached") {
		t.Fatalf("capacity = %v", err)
	}
	records, err := service.GlobalRelations("sdk", projects)
	if err != nil || len(records) != knowledgedirectory.MaxRelationsPerFeature {
		t.Fatalf("from the SDK: %d, %v", len(records), err)
	}
	if err = os.Remove(filepath.Join(dst, "endpoint.go")); err != nil {
		t.Fatal(err)
	}
	search, err := service.FindDirectory("sdk", projects[:1], projects, "事件上报接口", 5)
	if err != nil || len(search.Entries) != 0 {
		t.Fatalf("stale evidence was served: %+v, %v", search, err)
	}
}
