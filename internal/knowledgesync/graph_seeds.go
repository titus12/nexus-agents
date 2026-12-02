package knowledgesync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nexus-agents/internal/knowledgemap"
)

// maxSeedWarnings bounds the per-target warnings of one regeneration; the rest are summarized.
const maxSeedWarnings = 10

// graphSeedWarnings reports map targets that graphify cannot resolve to exactly one node. An agent
// passes a target's path::symbol to graphify as the seed for a structural query; an ambiguous or
// unresolved seed sends it back to text search. A graphify node is matched the way graphify resolves
// a path-scoped seed: same file, label equal to the symbol once the trailing "()" is dropped. A
// project without a graph, and targets without a symbol, produce no warnings.
func graphSeedWarnings(projectRoot string, domains []knowledgemap.Domain) []string {
	data, err := os.ReadFile(filepath.Join(projectRoot, "graphify-out", "graph.json"))
	if err != nil {
		return nil
	}
	var graph struct {
		Nodes []struct {
			Label      string `json:"label"`
			SourceFile string `json:"source_file"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &graph); err != nil {
		return nil
	}
	type nodeKey struct{ file, label string }
	counts := make(map[nodeKey]int, len(graph.Nodes))
	for _, node := range graph.Nodes {
		counts[nodeKey{filepath.ToSlash(node.SourceFile), strings.TrimSuffix(node.Label, "()")}]++
	}

	var warnings []string
	unusable := 0
	for _, domain := range domains {
		for _, entry := range domain.Entries {
			for _, target := range entry.Targets {
				symbol := strings.TrimSpace(target.Symbol)
				if symbol == "" {
					continue
				}
				count := counts[nodeKey{filepath.ToSlash(target.Path), symbol}]
				if count == 1 {
					continue
				}
				unusable++
				if len(warnings) >= maxSeedWarnings {
					continue
				}
				seed := filepath.ToSlash(target.Path) + "::" + symbol
				if count == 0 {
					warnings = append(warnings, fmt.Sprintf("graphify has no node for map target %s; agents will fall back to text search", seed))
				} else {
					warnings = append(warnings, fmt.Sprintf("graphify matches %d nodes for map target %s; agents must disambiguate", count, seed))
				}
			}
		}
	}
	if unusable > len(warnings) {
		warnings = append(warnings, fmt.Sprintf("%d more map targets are not unique graphify seeds", unusable-len(warnings)))
	}
	return warnings
}
