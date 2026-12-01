package knowledgesync

import (
	"context"
	"strings"
	"testing"

	"nexus-agents/internal/knowledgemap"
)

const mapHitFixture = `---
managedBy: nexus-map
id: example
description: Example map domain
navigation:
  - id: refunds
    title: Refund flow
    status: fresh
    basis: c1
    queries:
      - refundflowmarker
    searchText:
      - refund handler
    targets:
      - kind: source
        path: docs/refund.go
        symbol: RefundFlow
        purpose: Start here
        hash: abc
  - id: stale
    title: Stale flow
    status: stale
    basis: c1
    queries:
      - staleflowmarker
    targets:
      - kind: source
        path: docs/stale.go
        symbol: StaleFlow
        purpose: Old entry
        hash: abc
  - id: gone
    title: Gone flow
    status: fresh
    basis: c1
    queries:
      - goneflowmarker
    targets:
      - kind: source
        path: docs/gone.go
        symbol: GoneFlow
        purpose: Removed entry
        hash: abc
---
`

func TestFindMapHits(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root := t.TempDir()
	writeRepoFile(t, root, "docs/refund.go", "package p\n\nfunc RefundFlow() {}\n")
	writeRepoFile(t, root, "docs/stale.go", "package p\n\nfunc StaleFlow() {}\n")
	writeRepoFile(t, root, "KnowledgeBase/project/domains/example/index.md", mapHitFixture)
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	service := NewService(ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "map", ProjectRoot: root}

	refund, err := service.FindKnowledge(context.Background(), request, nil, "refundflowmarker", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refund.LoadedKnowledgeMarkdown, "## 地图命中") ||
		!strings.Contains(refund.LoadedKnowledgeMarkdown, "Refund flow") ||
		!strings.Contains(refund.LoadedKnowledgeMarkdown, "docs/refund.go::RefundFlow") ||
		strings.Contains(refund.LoadedKnowledgeMarkdown, "可能过期") {
		t.Fatalf("fresh map hit = %q", refund.LoadedKnowledgeMarkdown)
	}
	if refund.Diagnostics.Searched[0].Hits.Knowledge != 1 {
		t.Fatalf("knowledge hit count = %#v", refund.Diagnostics.Searched[0].Hits)
	}

	stale, err := service.FindKnowledge(context.Background(), request, nil, "staleflowmarker", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stale.LoadedKnowledgeMarkdown, "可能过期") {
		t.Fatalf("stale map hit = %q", stale.LoadedKnowledgeMarkdown)
	}

	gone, err := service.FindKnowledge(context.Background(), request, nil, "goneflowmarker", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gone.LoadedKnowledgeMarkdown, "部分入口已失效") {
		t.Fatalf("missing target label = %q", gone.LoadedKnowledgeMarkdown)
	}
	if strings.Contains(gone.LoadedKnowledgeMarkdown, "docs/gone.go") {
		t.Fatalf("missing target was rendered: %q", gone.LoadedKnowledgeMarkdown)
	}

	domains, err := knowledgemap.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for index := range domains {
		for entryIndex := range domains[index].Entries {
			if domains[index].Entries[entryIndex].ID == "stale" {
				domains[index].Entries[entryIndex].Status = knowledgemap.StatusFresh
			}
		}
	}
	if err := knowledgemap.SaveDomain(root, domains[0], domains[0].Revision); err != nil {
		t.Fatal(err)
	}
	rewritten, err := service.FindKnowledge(context.Background(), request, nil, "staleflowmarker", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rewritten.LoadedKnowledgeMarkdown, "可能过期") {
		t.Fatalf("rewritten entry still marked stale = %q", rewritten.LoadedKnowledgeMarkdown)
	}
}
