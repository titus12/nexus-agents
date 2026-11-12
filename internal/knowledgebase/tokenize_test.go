package knowledgebase

import (
	"strings"
	"testing"
)

func TestSplitIdentifier(t *testing.T) {
	cases := map[string]string{
		"ResetAuthContext": "reset auth context",
		"HTTPServer":       "http server",
		"snake_case_name":  "snake case name",
		"Base64Decode":     "base 64 decode",
		"plain":            "",
	}
	for input, want := range cases {
		if got := strings.Join(splitIdentifier(input), " "); got != want {
			t.Errorf("splitIdentifier(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSectionSearchMatchesChineseSubstringsAndIdentifierWords(t *testing.T) {
	index, err := NewSectionSearchIndex([]KnowledgeSection{
		{ID: "zh", Path: "a.md", Title: "t", Heading: "h", Body: "兑换码用于领取奖励，由服务端校验。"},
		{ID: "id", Path: "b.md", Title: "t", Heading: "h", Body: "Call `ResetAuthContext` before switching accounts."},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	for query, want := range map[string]string{
		"兑换码":              "zh",
		"服务端校验":            "zh",
		"校验":               "zh",
		"reset auth context": "id",
		"ResetAuthContext": "id",
		"authcontext":      "",
	} {
		hits, err := index.Search(query, 5)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(hits) > 0 {
			got = hits[0].SectionID
		}
		if got != want {
			t.Errorf("Search(%q) top hit = %q, want %q", query, got, want)
		}
	}
}

func TestSectionSearchIndexesRoutingMetadata(t *testing.T) {
	section := KnowledgeSection{
		ID: "meta", Path: "c.md", Title: "t", Heading: "h", Body: "Unrelated prose.",
		Frontmatter: Frontmatter{
			Symbols: []string{"EntrixRanking.Send"},
			Routing: RoutingMetadata{Aliases: RoutingAliases{ZH: []string{"排行榜"}}},
		},
	}
	index, err := NewSectionSearchIndex([]KnowledgeSection{section})
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	for _, query := range []string{"排行榜", "EntrixRanking", "ranking send"} {
		if hits, _ := index.Search(query, 5); len(hits) != 1 {
			t.Errorf("Search(%q) found %d hits, want the metadata match", query, len(hits))
		}
	}
}
