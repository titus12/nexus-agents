package knowledgebase

import (
	"strings"
	"unicode"
)

// SQLite's unicode61 tokenizer treats a run of CJK characters as one token and
// keeps camelCase identifiers whole, so "兑换码" never matches "兑换码用于领取" and
// "reset auth context" never matches ResetAuthContext. The helpers here make
// both sides of the index agree on finer tokens:
//
//   - indexText spaces every CJK character apart (a phrase of characters is then
//     an exact substring search) and appends the words of each identifier.
//   - ftsOperands turns a query term into phrase operands: character bigrams for
//     CJK runs and whole words for ASCII runs.

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func isWordRune(r rune) bool {
	return !isCJKRune(r) && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

// cjkStopRunes are function characters whose bigrams carry no topic signal.
const cjkStopRunes = "的了是在和与及吗呢吧么该其把被"

// splitIdentifier splits camelCase, snake_case, and letter/digit boundaries into
// lowercase words. It returns nil for a token that is a single word.
func splitIdentifier(token string) []string {
	runes := []rune(token)
	var words []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			words = append(words, strings.ToLower(string(current)))
			current = nil
		}
	}
	for i, r := range runes {
		if r == '_' {
			flush()
			continue
		}
		if len(current) > 0 {
			previous := runes[i-1]
			boundary := false
			switch {
			case unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)):
				boundary = true
			case unicode.IsUpper(r) && unicode.IsUpper(previous) && i+1 < len(runes) && unicode.IsLower(runes[i+1]):
				boundary = true
			case unicode.IsDigit(r) != unicode.IsDigit(previous):
				boundary = true
			}
			if boundary {
				flush()
			}
		}
		current = append(current, r)
	}
	flush()
	if len(words) < 2 {
		return nil
	}
	return words
}

// indexText prepares text for the FTS index.
func indexText(text string) string {
	var out strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case isCJKRune(r):
			out.WriteRune(' ')
			out.WriteRune(r)
			out.WriteRune(' ')
			i++
		case isWordRune(r):
			j := i
			for j < len(runes) && isWordRune(runes[j]) {
				j++
			}
			token := string(runes[i:j])
			out.WriteString(" " + token + " ")
			if words := splitIdentifier(token); len(words) > 0 {
				out.WriteString(strings.Join(words, " ") + " ")
			}
			i = j
		default:
			out.WriteRune(r)
			i++
		}
	}
	return out.String()
}

// textRuns splits text into maximal CJK runs and ASCII word runs.
func textRuns(text string) (cjk [][]rune, words []string) {
	runes := []rune(text)
	for i := 0; i < len(runes); {
		switch {
		case isCJKRune(runes[i]):
			j := i
			for j < len(runes) && isCJKRune(runes[j]) {
				j++
			}
			cjk = append(cjk, runes[i:j])
			i = j
		case isWordRune(runes[i]):
			j := i
			for j < len(runes) && isWordRune(runes[j]) {
				j++
			}
			words = append(words, string(runes[i:j]))
			i = j
		default:
			i++
		}
	}
	return cjk, words
}

// cjkBigrams returns the overlapping character pairs of a CJK run, skipping
// pairs that contain a function character. A one-character run is returned as is.
func cjkBigrams(run []rune) []string {
	if len(run) == 1 {
		if strings.ContainsRune(cjkStopRunes, run[0]) {
			return nil
		}
		return []string{string(run)}
	}
	var out []string
	for i := 0; i+1 < len(run); i++ {
		if strings.ContainsRune(cjkStopRunes, run[i]) || strings.ContainsRune(cjkStopRunes, run[i+1]) {
			continue
		}
		out = append(out, string(run[i:i+2]))
	}
	return out
}

// ftsOperands returns FTS5 phrase operands for one query term.
func ftsOperands(term string) []string {
	cjk, words := textRuns(term)
	var operands []string
	for _, run := range cjk {
		for _, gram := range cjkBigrams(run) {
			operands = append(operands, `"`+indexPhrase(gram)+`"`)
		}
	}
	for _, word := range words {
		operands = append(operands, `"`+strings.ToLower(word)+`"`)
	}
	return operands
}

// indexPhrase spaces CJK characters apart so a phrase matches indexText output.
func indexPhrase(text string) string {
	var parts []string
	for _, r := range text {
		parts = append(parts, string(r))
	}
	return strings.Join(parts, " ")
}

// queryUnits are the matchable pieces of a query: whole terms, CJK bigrams,
// ASCII words, and the words of camelCase identifiers found in the original
// query. They are used where plain substring matching on whole terms would miss
// (an unsegmented Chinese sentence never appears inside a heading).
func queryUnits(query string, terms []string) []string {
	seen := map[string]bool{}
	var units []string
	add := func(unit string) {
		unit = strings.ToLower(strings.TrimSpace(unit))
		if unit == "" || seen[unit] {
			return
		}
		seen[unit] = true
		units = append(units, unit)
	}
	for _, term := range terms {
		add(term)
		cjk, words := textRuns(term)
		for _, run := range cjk {
			for _, gram := range cjkBigrams(run) {
				add(gram)
			}
		}
		for _, word := range words {
			if len([]rune(word)) >= 3 {
				add(word)
			}
		}
	}
	_, originalWords := textRuns(query)
	for _, word := range originalWords {
		for _, part := range splitIdentifier(word) {
			if len([]rune(part)) >= 3 {
				add(part)
			}
		}
	}
	return units
}

// compactIdentifier lowercases and drops everything except letters and digits,
// so "EntrixCdkey.Verify" and "entrixcdkey verify" compare equal.
func compactIdentifier(value string) string {
	var out []rune
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return string(out)
}
