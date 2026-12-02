package wikicompiler

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// existingDomain summarizes one Domain already present in the project map. Its
// slug is the directory name, so it is also the link target, the retrieval key
// and the identity a regeneration must preserve.
type existingDomain struct {
	Slug    string
	Title   string
	Sources []string
}

// existingDomains summarizes the approved map pages in input.ExistingKnowledge.
// Only directories the map owns count: other files in a Domain directory say
// nothing about its identity.
func existingDomains(input CompileInput) []existingDomain {
	bySlug := map[string]*existingDomain{}
	for relative, data := range input.ExistingKnowledge {
		if !isDomainIndexDestination(relative, input.KnowledgeRoot) {
			continue
		}
		slug := path.Base(path.Dir(relative))
		if !domainSlugPattern.MatchString(slug) || slug == "domains" || slug == "index" {
			continue
		}
		domain := bySlug[slug]
		if domain == nil {
			domain = &existingDomain{Slug: slug}
			bySlug[slug] = domain
		}
		metadata, _, ok := ParseFrontmatter(string(data))
		if !ok {
			continue
		}
		if domain.Title == "" {
			domain.Title = strings.TrimSpace(metadata.Title)
		}
		if len(metadata.SourcePaths) > 0 {
			domain.Sources = append(domain.Sources, metadata.SourcePaths...)
			continue
		}
		// Older map pages carry their sources only in the navigation entries.
		entries, err := ParseExistingPage(data)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			for _, target := range entry.Targets {
				domain.Sources = append(domain.Sources, target.Path)
			}
		}
	}
	domains := make([]existingDomain, 0, len(bySlug))
	for _, domain := range bySlug {
		domain.Sources = dedupeSorted(domain.Sources)
		domains = append(domains, *domain)
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].Slug < domains[j].Slug })
	return domains
}

// writeExistingDomains tells the planner which slugs already exist. Without it
// the planner worded a capability afresh each run and a renamed slug deleted
// the old directory, its inbound links, and its cache entry.
func writeExistingDomains(b *strings.Builder, domains []existingDomain) {
	if len(domains) == 0 {
		return
	}
	const (
		maxListedDomains = 40
		maxListedSources = 6
	)
	b.WriteString("\n## Existing Domains\n\n")
	b.WriteString("These Domains are already in the map. Their slugs are directory names, link targets and retrieval keys. Reuse a slug when its capability still exists, even if you would word the title differently; add a new slug only for a capability none of them covers. If the manifest still supports a listed Domain, plan it so its page and links are not deleted.\n\n")
	listed := domains
	if len(listed) > maxListedDomains {
		listed = listed[:maxListedDomains]
	}
	for _, domain := range listed {
		b.WriteString("- `" + domain.Slug + "`")
		if domain.Title != "" {
			b.WriteString(" — " + domain.Title)
		}
		if len(domain.Sources) > 0 {
			sources := domain.Sources
			if len(sources) > maxListedSources {
				sources = sources[:maxListedSources]
			}
			b.WriteString(" (source paths: " + strings.Join(sources, ", "))
			if len(domain.Sources) > len(sources) {
				b.WriteString(", …")
			}
			b.WriteString(")")
		}
		b.WriteByte('\n')
	}
	if len(domains) > len(listed) {
		fmt.Fprintf(b, "- … and %d more\n", len(domains)-len(listed))
	}
	b.WriteByte('\n')
}

// slugReuseOverlap is how much of a planned Domain's sources must already belong
// to an existing Domain before the existing slug wins. It mirrors the overlap
// the map merger uses when it folds a regenerated page back into its Domain.
const slugReuseOverlap = 0.5

// stabilizePlanSlugs keeps Domain identity stable across regenerations. A plan
// that rewords a capability proposes a new slug for sources an existing Domain
// already owns; that existing slug is restored, and every other planned Domain
// keeps its own slug so a genuine split or addition still comes through.
func stabilizePlanSlugs(plan domainPlan, existing []existingDomain, changes []SourcePathChange) domainPlan {
	if len(existing) == 0 {
		return plan
	}
	known := make(map[string]bool, len(existing))
	sources := make(map[string]map[string]bool, len(existing))
	for _, domain := range existing {
		known[domain.Slug] = true
		sources[domain.Slug] = pathSet(renamePaths(domain.Sources, changes))
	}
	// Planned Domains that already use a listed slug own it: a reworded Domain
	// must never take the slug of a Domain the plan still contains.
	claimed := map[string]bool{}
	for _, domain := range plan.Domains {
		if known[domain.Slug] {
			claimed[domain.Slug] = true
		}
	}
	for index := range plan.Domains {
		domain := &plan.Domains[index]
		if known[domain.Slug] {
			continue
		}
		bestSlug, bestRatio := "", 0.0
		for _, candidate := range existing {
			if claimed[candidate.Slug] {
				continue
			}
			ratio := pathOverlap(domain.Paths, sources[candidate.Slug])
			if ratio < slugReuseOverlap || ratio <= bestRatio {
				continue
			}
			bestSlug, bestRatio = candidate.Slug, ratio
		}
		if bestSlug == "" {
			continue
		}
		plan.Warnings = append(plan.Warnings, fmt.Sprintf(
			"domain %q now uses the existing slug %q because %.0f%% of its planned sources already belong to it",
			domain.Slug, bestSlug, bestRatio*100))
		domain.Slug = bestSlug
		claimed[bestSlug] = true
	}
	return plan
}

// renamePaths follows Git renames so a Domain still matches its sources after
// the files move.
func renamePaths(paths []string, changes []SourcePathChange) []string {
	if len(changes) == 0 {
		return paths
	}
	renames := make(map[string]string, len(changes))
	for _, change := range changes {
		if change.From != "" && change.To != "" {
			renames[change.From] = change.To
		}
	}
	result := make([]string, 0, len(paths))
	for _, value := range paths {
		if replacement := renames[value]; replacement != "" {
			value = replacement
		}
		result = append(result, value)
	}
	return result
}

func pathSet(paths []string) map[string]bool {
	set := make(map[string]bool, len(paths))
	for _, value := range paths {
		if value != "" {
			set[value] = true
		}
	}
	return set
}

func pathOverlap(planned []string, existing map[string]bool) float64 {
	if len(planned) == 0 || len(existing) == 0 {
		return 0
	}
	shared := 0
	for _, value := range planned {
		if existing[value] {
			shared++
		}
	}
	return float64(shared) / float64(len(planned))
}

func dedupeSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
