package knowledgesync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexus-agents/internal/knowledgedirectory"
)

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
