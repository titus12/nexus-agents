package knowledgemap

import (
	"fmt"
	"strings"
	"unicode"
)

// minChineseRatio is the share of Chinese among the letters of a domain's description and searchText
// below which a zh project's domain is reported as effectively English.
const minChineseRatio = 0.3

// LanguageWarnings reports the domains of a Chinese-language map whose description and searchText are
// mostly not Chinese. Retrieval matches the query text against that wording, so Chinese queries
// cannot find such a domain; the warning makes that visible without failing the domain.
func LanguageWarnings(language string, domains []Domain) []string {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "zh") {
		return nil
	}
	var warnings []string
	for _, domain := range domains {
		text := []string{domain.Description}
		for _, entry := range domain.Entries {
			text = append(text, entry.SearchText...)
		}
		han, letters := 0, 0
		for _, r := range strings.Join(text, " ") {
			switch {
			case unicode.Is(unicode.Han, r):
				han++
				letters++
			case unicode.IsLetter(r):
				letters++
			}
		}
		if letters == 0 {
			continue
		}
		if ratio := float64(han) / float64(letters); ratio < minChineseRatio {
			warnings = append(warnings, fmt.Sprintf(
				"domain %s: description and searchText are %.0f%% Chinese (below %.0f%%); Chinese queries may not find it",
				domain.ID, ratio*100, minChineseRatio*100))
		}
	}
	return warnings
}
