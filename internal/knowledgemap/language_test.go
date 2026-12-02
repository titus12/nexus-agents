package knowledgemap

import (
	"strings"
	"testing"
)

func languageDomains() []Domain {
	return []Domain{
		{ID: "zh", Description: "推送投递的导航", Entries: []Entry{{ID: "a", SearchText: []string{"离线推送在重连后补发 RTCClient"}}}},
		{ID: "en", Description: "Navigation for the QA catalog", Entries: []Entry{{ID: "b", SearchText: []string{"The inventory groups entries by client type."}}}},
	}
}

// Chinese queries cannot match English map text, so a zh-CN project must be told which domains are
// effectively English instead of silently losing them.
func TestLanguageWarningsFlagDomainsBelowThreshold(t *testing.T) {
	warnings := LanguageWarnings("zh-CN", languageDomains())
	if len(warnings) != 1 || !strings.Contains(warnings[0], "domain en:") || strings.Contains(warnings[0], "domain zh:") {
		t.Fatalf("warnings = %#v, want only the English domain", warnings)
	}
}

func TestLanguageWarningsIgnoreNonChineseProjects(t *testing.T) {
	if warnings := LanguageWarnings("en", languageDomains()); warnings != nil {
		t.Fatalf("warnings = %#v, want none for an English project", warnings)
	}
}
