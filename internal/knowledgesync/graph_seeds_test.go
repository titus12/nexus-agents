package knowledgesync

import (
	"fmt"
	"strings"
	"testing"

	"nexus-agents/internal/knowledgemap"
)

const seedGraphFixture = `{"nodes":[
  {"id":"a","label":"Client.Login()","source_file":"src/Client.cs"},
  {"id":"b","label":"Client.Login()","source_file":"src/Client.cs"},
  {"id":"c","label":"Client.Start()","source_file":"src/Client.cs"},
  {"id":"d","label":"Client","source_file":"src\\Client.cs"}
],"links":[]}`

func seedDomain(targets ...knowledgemap.Target) []knowledgemap.Domain {
	return []knowledgemap.Domain{{ID: "d", Entries: []knowledgemap.Entry{{ID: "e", Title: "Entry", Targets: targets}}}}
}

// An agent hands the map's path::symbol to graphify; a seed graphify cannot resolve to one node sends
// it back to text search, so the map should say which seeds are unusable.
func TestGraphSeedWarnings(t *testing.T) {
	root := t.TempDir()
	writeRepoFile(t, root, "graphify-out/graph.json", seedGraphFixture)
	domains := seedDomain(
		knowledgemap.Target{Path: "src/Client.cs", Symbol: "Client.Start"},
		knowledgemap.Target{Path: "src/Client.cs", Symbol: "Client"},
		knowledgemap.Target{Path: "src/Client.cs"},
		knowledgemap.Target{Path: "src/Client.cs", Symbol: "Client.Login"},
		knowledgemap.Target{Path: "src/Client.cs", Symbol: "Login"},
	)
	warnings := graphSeedWarnings(root, domains)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %#v, want ambiguous and unresolved only", warnings)
	}
	if !strings.Contains(warnings[0], "src/Client.cs::Client.Login") || !strings.Contains(warnings[0], "2 nodes") {
		t.Fatalf("ambiguous warning = %q", warnings[0])
	}
	if !strings.Contains(warnings[1], "src/Client.cs::Login") || !strings.Contains(warnings[1], "no node") {
		t.Fatalf("unresolved warning = %q", warnings[1])
	}
}

func TestGraphSeedWarningsSkipWithoutGraph(t *testing.T) {
	root := t.TempDir()
	if warnings := graphSeedWarnings(root, seedDomain(knowledgemap.Target{Path: "a.cs", Symbol: "A"})); warnings != nil {
		t.Fatalf("a project without a graph must not warn: %#v", warnings)
	}
}

func TestGraphSeedWarningsAreBounded(t *testing.T) {
	root := t.TempDir()
	writeRepoFile(t, root, "graphify-out/graph.json", seedGraphFixture)
	targets := make([]knowledgemap.Target, 0, 30)
	for index := 0; index < 30; index++ {
		targets = append(targets, knowledgemap.Target{Path: "src/Client.cs", Symbol: fmt.Sprintf("Missing%d", index)})
	}
	warnings := graphSeedWarnings(root, seedDomain(targets...))
	if len(warnings) != maxSeedWarnings+1 || !strings.Contains(warnings[len(warnings)-1], "more") {
		t.Fatalf("warnings = %d entries, last %q", len(warnings), warnings[len(warnings)-1])
	}
}
