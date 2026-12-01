package httpapi

import (
	"testing"

	"nexus-agents/internal/catalog"
)

func TestQueryReferencesProjectUsesWordBoundaries(t *testing.T) {
	gate := catalog.Project{ID: "gate", Name: "gate"}
	cases := []struct {
		query string
		want  bool
	}{
		{"how does gate route requests", true},
		{"aggregate navigate gateway timeout rules", false},
		{"gate-service timeout", true},
		{"gate_v2 config", false},
	}
	for _, tc := range cases {
		if got := queryReferencesProject(tc.query, gate); got != tc.want {
			t.Errorf("queryReferencesProject(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
	cjk := catalog.Project{ID: "livetopia-m", Name: "直播乌托邦"}
	if !queryReferencesProject("直播乌托邦 的登录流程", cjk) {
		t.Error("CJK project name should match as a substring")
	}
}
