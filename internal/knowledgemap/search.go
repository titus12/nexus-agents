package knowledgemap

import (
	"sort"
	"strings"

	"nexus-agents/internal/sourceindex"
)

// Field weights: a query unit scores the weight of the strongest field that contains it. Titles and
// queries state what an entry is for; target symbols and paths name the code; searchText only
// summarizes, so a passing mention there must not outrank an entry that is about the term.
const (
	titleWeight      = 3
	queryWeight      = 3
	symbolWeight     = 2
	pathWeight       = 2
	searchTextWeight = 1
	// purposeWeight covers a target's purpose: the map's own wording for what the file does, as loose as searchText.
	purposeWeight = 1
)

type Hit struct {
	Domain  string
	Entry   Entry
	Score   int
	Matched int
}

type weightedField struct {
	text   string
	weight int
}

func Search(domains []Domain, query string, limit int) []Hit {
	units := sourceindex.SearchUnits(query)
	if len(units) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 5
	}
	hits := make([]Hit, 0)
	for _, domain := range domains {
		for _, entry := range domain.Entries {
			fields := entryFields(entry)
			score, matched := 0, 0
			for _, unit := range units {
				best := 0
				for _, field := range fields {
					if field.weight > best && strings.Contains(field.text, unit) {
						best = field.weight
					}
				}
				if best > 0 {
					score += best
					matched++
				}
			}
			if matched == 0 {
				continue
			}
			hits = append(hits, Hit{Domain: domain.ID, Entry: entry, Score: score, Matched: matched})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Matched != hits[j].Matched {
			return hits[i].Matched > hits[j].Matched
		}
		if fresh := hits[i].Entry.Status == StatusFresh; fresh != (hits[j].Entry.Status == StatusFresh) {
			return fresh
		}
		// IDs only keep the order deterministic once relevance is equal.
		if hits[i].Domain != hits[j].Domain {
			return hits[i].Domain < hits[j].Domain
		}
		return hits[i].Entry.ID < hits[j].Entry.ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func entryFields(entry Entry) []weightedField {
	fields := []weightedField{
		{text: strings.ToLower(entry.Title), weight: titleWeight},
		{text: strings.ToLower(strings.Join(entry.Queries, " ")), weight: queryWeight},
		{text: strings.ToLower(strings.Join(entry.SearchText, " ")), weight: searchTextWeight},
	}
	for _, target := range entry.Targets {
		fields = append(fields,
			weightedField{text: strings.ToLower(target.Symbol), weight: symbolWeight},
			weightedField{text: strings.ToLower(target.Path), weight: pathWeight},
			weightedField{text: strings.ToLower(target.Purpose), weight: purposeWeight},
		)
	}
	return fields
}
