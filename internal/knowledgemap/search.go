package knowledgemap

import (
	"sort"
	"strings"

	"nexus-agents/internal/sourceindex"
)

type Hit struct {
	Domain string
	Entry  Entry
	Score  int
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
			searchable := strings.ToLower(strings.Join([]string{
				entry.Title,
				strings.Join(entry.Queries, " "),
				strings.Join(entry.SearchText, " "),
			}, " "))
			score := 0
			for _, unit := range units {
				if strings.Contains(searchable, unit) {
					score++
				}
			}
			if score == 0 {
				continue
			}
			hits = append(hits, Hit{Domain: domain.ID, Entry: entry, Score: score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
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
