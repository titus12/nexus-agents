package wikicompiler

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var aliasLinePattern = regexp.MustCompile(`^(\s+)(zh|en)\s*:\s*\[(.*)\]\s*$`)

type aliasLine struct {
	index  int
	prefix string
	lang   string
	items  []string
}

type aliasPage struct {
	path  string
	lines []string
	crlf  bool
	body  string
	alias []aliasLine
}

// dedupeDomainAliases removes routing aliases claimed by more than one Domain
// so deterministic routing has a single owner per term. The owner is the Domain
// whose page mentions the alias most (ties go to the earlier planned Domain).
// An alias is only dropped when its Domain keeps at least one alias in that
// language. Pages are edited in place at openwiki/domains/<slug>/domain.md.
func dedupeDomainAliases(repositoryRoot string, plan domainPlan) error {
	var pages []*aliasPage
	for _, domain := range plan.Domains {
		path := filepath.Join(repositoryRoot, "openwiki", "domains", domain.Slug, "domain.md")
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		pages = append(pages, parseAliasPage(path, string(data)))
	}
	owners := map[string]int{}
	counts := map[string]int{}
	for index, page := range pages {
		for _, line := range page.alias {
			for _, item := range line.items {
				key := strings.ToLower(item)
				count := strings.Count(strings.ToLower(page.body), key)
				if owner, ok := owners[key]; !ok || count > counts[key] {
					if !ok || owner != index {
						owners[key] = index
						counts[key] = count
					}
				}
			}
		}
	}
	for index, page := range pages {
		changed := false
		for i := range page.alias {
			line := &page.alias[i]
			var kept []string
			for _, item := range line.items {
				if owners[strings.ToLower(item)] == index {
					kept = append(kept, item)
				}
			}
			if len(kept) == 0 || len(kept) == len(line.items) {
				continue
			}
			line.items = kept
			page.lines[line.index] = line.prefix + line.lang + ": [" + strings.Join(kept, ", ") + "]"
			changed = true
		}
		if changed {
			sep := "\n"
			if page.crlf {
				sep = "\r\n"
			}
			if err := os.WriteFile(page.path, []byte(strings.Join(page.lines, sep)), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseAliasPage(path, text string) *aliasPage {
	page := &aliasPage{path: path, crlf: strings.Contains(text, "\r\n")}
	page.lines = strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	inFront, inAliases := false, false
	var body []string
	for i, line := range page.lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case i == 0 && trimmed == "---":
			inFront = true
			continue
		case inFront && trimmed == "---":
			inFront, inAliases = false, false
			continue
		case !inFront:
			body = append(body, line)
			continue
		}
		if trimmed == "aliases:" {
			inAliases = true
			continue
		}
		if match := aliasLinePattern.FindStringSubmatch(line); inAliases && match != nil {
			var items []string
			for _, item := range strings.Split(match[3], ",") {
				if item = strings.Trim(strings.TrimSpace(item), `"'`); item != "" {
					items = append(items, item)
				}
			}
			page.alias = append(page.alias, aliasLine{index: i, prefix: match[1], lang: match[2], items: items})
			continue
		}
		if inAliases && !strings.HasPrefix(line, "   ") {
			inAliases = false
		}
	}
	page.body = strings.Join(body, "\n")
	return page
}
