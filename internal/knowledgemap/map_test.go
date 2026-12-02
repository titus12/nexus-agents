package knowledgemap

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const newFormatFixture = `---
managedBy: nexus-map
id: billing
description: Billing entrypoints
navigation:
  - id: refunds
    title: Refund flow
    status: fresh
    basis: abc123
    queries:
      - how refunds work
    searchText:
      - refund handler chain
    targets:
      - kind: source
        path: src/billing/refund.go
        symbol: Refunds.Apply
        purpose: Start here
        hash: 1111111111111111111111111111111111111111111111111111111111111111
---

`

const oldNavigationFixture = `---
type: Domain
title: Legacy Domain
description: Old navigation page
navigation:
  - title: Legacy checkout
    queries:
      - old checkout question
    searchText:
      - old checkout flow
    targets:
      - kind: source
        path: src/legacy/checkout.go
        symbol: Checkout.Run
        purpose: Old entry point
---

# Legacy checkout
`

func writeMapFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMapStore(t *testing.T) {
	root := t.TempDir()
	writeMapFixture(t, root, "KnowledgeBase/project/domains/billing/index.md", newFormatFixture)
	writeMapFixture(t, root, "KnowledgeBase/project/domains/legacy/old.md", oldNavigationFixture)
	writeMapFixture(t, root, "KnowledgeBase/project/domains/legacy/notes.md", "# Notes\n\nNo navigation here.\n")

	domains, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 2 {
		t.Fatalf("domains = %#v", domains)
	}
	byID := map[string]Domain{}
	for _, domain := range domains {
		byID[domain.ID] = domain
	}
	billing, ok := byID["billing"]
	if !ok {
		t.Fatalf("billing domain missing: %#v", domains)
	}
	if billing.Description != "Billing entrypoints" || billing.Revision == "" {
		t.Fatalf("billing domain = %#v", billing)
	}
	if len(billing.Entries) != 1 || billing.Entries[0].ID != "refunds" ||
		billing.Entries[0].Status != "fresh" || billing.Entries[0].Basis != "abc123" {
		t.Fatalf("billing entry = %#v", billing.Entries)
	}

	legacy, ok := byID["legacy-domain"]
	if !ok {
		t.Fatalf("legacy domain missing: %#v", domains)
	}
	if len(legacy.Entries) != 1 || legacy.Entries[0].Status != "stale" || legacy.Entries[0].ID == "" {
		t.Fatalf("legacy entry = %#v", legacy.Entries)
	}
	firstID := legacy.Entries[0].ID
	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, domain := range again {
		if domain.ID == "legacy-domain" && domain.Entries[0].ID != firstID {
			t.Fatalf("legacy entry id changed between loads: %q -> %q", firstID, domain.Entries[0].ID)
		}
	}

	modified := billing
	modified.Description = "Billing entrypoints, rewritten"
	modified.Entries[0].Title = "Refund flow (updated)"
	if err := SaveDomain(root, modified, billing.Revision); err != nil {
		t.Fatalf("save domain: %v", err)
	}
	reloaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Domain
	for _, domain := range reloaded {
		if domain.ID == "billing" {
			roundTrip = domain
		}
	}
	modified.Revision = roundTrip.Revision
	if !reflect.DeepEqual(modified, roundTrip) {
		t.Fatalf("round trip mismatch:\nwant=%#v\n got=%#v", modified, roundTrip)
	}
	path := filepath.Join(root, "KnowledgeBase", "project", "domains", "billing", "index.md")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := roundTrip
	stale.Description = "Should not be written"
	if err := SaveDomain(root, stale, billing.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("conflicting save changed the file")
	}

	index, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "index.md"))
	if err != nil {
		t.Fatalf("read domain index: %v", err)
	}
	if !containsAll(string(index), "billing", "legacy-domain") {
		t.Fatalf("domain index missing entries:\n%s", index)
	}
	if !containsAll(string(index), "managedBy: nexus-map") {
		t.Fatalf("domain index is not marked as Nexus managed:\n%s", index)
	}
}

func TestDomainIndexIsNotADomain(t *testing.T) {
	root := t.TempDir()
	writeMapFixture(t, root, "KnowledgeBase/project/domains/billing/index.md", newFormatFixture)
	writeMapFixture(t, root, "KnowledgeBase/project/index.md", "---\nmanagedBy: nexus-map\n---\n# Project Domains\n")

	domains, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "billing" {
		t.Fatalf("root index leaked into domains: %#v", domains)
	}
}

// The Markdown body is what graph builders index: only headings become nodes, so every entry
// title and every query must be a heading, and targets must stay readable as `path::symbol` lines.
func TestSaveDomainRendersSearchableBody(t *testing.T) {
	root := t.TempDir()
	domain := Domain{
		ID:          "billing",
		Description: "账单入口",
		Entries: []Entry{{
			ID:         "refunds",
			Title:      "退款流程",
			Basis:      "abc123",
			Queries:    []string{"退款怎么处理", "# 退款失败\n怎么排查"},
			SearchText: []string{"退款处理链路"},
			Targets: []Target{
				{Kind: KindSource, Path: "src/billing/refund.go", Symbol: "Refunds.Apply", Purpose: "从这里开始", Hash: "h1"},
				{Kind: KindSource, Path: "src/billing/refund_test.go", Purpose: "回归用例", Hash: "h2"},
			},
		}},
	}
	if err := SaveDomain(root, domain, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "domains", "billing", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	_, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok {
		t.Fatalf("frontmatter not closed:\n%s", text)
	}
	for _, want := range []string{
		"## 退款流程\n",
		"### 退款怎么处理\n",
		"### 退款失败 怎么排查\n",
		"- `src/billing/refund.go::Refunds.Apply` - 从这里开始\n",
		"- `src/billing/refund_test.go` - 回归用例\n",
		"退款处理链路",
		"### 退款怎么处理\n\n- `src/billing/refund.go::Refunds.Apply` - 从这里开始\n",
		"### 退款失败 怎么排查\n\n- `src/billing/refund.go::Refunds.Apply` - 从这里开始\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	loaded, err := Load(root)
	if err != nil || len(loaded) != 1 || len(loaded[0].Entries) != 1 || loaded[0].Entries[0].Title != "退款流程" {
		t.Fatalf("body must not change what Load returns: %v %#v", err, loaded)
	}
}

func containsAll(text string, values ...string) bool {
	for _, value := range values {
		if !strings.Contains(text, value) {
			return false
		}
	}
	return true
}
