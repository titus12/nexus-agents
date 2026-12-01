package knowledgemap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"nexus-agents/internal/sourceindex"
)

var ErrNavigatorNotConfigured = errors.New("OpenWiki navigator is not configured")

// Progress phases reported while a map is generated.
const (
	PhaseScan     = "scan"
	PhasePlan     = "plan"
	PhaseGenerate = "generate"
	PhaseConvert  = "convert"
	PhaseWrite    = "write"
	PhaseDone     = "done"
)

// DefaultLanguage is the language the map is written in when the project does
// not configure one. Titles, summaries, purposes, queries and searchText all
// follow it; code identifiers, symbols and paths keep their original form.
const DefaultLanguage = "zh-CN"

// ProgressEvent is a coarse progress update for a map generation run. Done and
// Total are only meaningful for phases that can count their work; either being
// zero means the phase has no measurable progress.
type ProgressEvent struct {
	Phase   string
	Message string
	Done    int
	Total   int
}

type ProgressFunc func(event ProgressEvent)

type DomainRef struct {
	ID          string
	Description string
}

type NavigationRequest struct {
	ProjectID   string
	ProjectRoot string
	Revision    string
	Language    string
	Candidates  []string
	Existing    map[string][]byte
	Affected    []string
	Timeout     time.Duration
	Progress    ProgressFunc
}

type NavigationBundle struct {
	Files    map[string][]byte
	Warnings []string
}

type Navigator interface {
	Generate(ctx context.Context, request NavigationRequest) (NavigationBundle, error)
	Rewrite(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error)
}

type Generator struct {
	Root        string
	Head        string
	Navigator   Navigator
	Existing    []Domain
	Cap         int
	Language    string
	ScanOptions sourceindex.Options
	Warnings    []string
	Progress    ProgressFunc
}

// language reports the language the map is written in, falling back to
// DefaultLanguage so an unconfigured project never produces English output by
// accident.
func (g *Generator) language() string {
	if g == nil {
		return DefaultLanguage
	}
	if language := strings.TrimSpace(g.Language); language != "" {
		return language
	}
	return DefaultLanguage
}

func (g *Generator) report(event ProgressEvent) {
	if g == nil || g.Progress == nil {
		return
	}
	g.Progress(event)
}

func (g *Generator) cap() int {
	if g.Cap <= 0 {
		return DefaultEntryCap
	}
	return g.Cap
}

func (g *Generator) GenerateDomains(ctx context.Context, existing []DomainRef) ([]Domain, error) {
	g.report(ProgressEvent{Phase: PhaseScan, Message: "正在扫描源文件"})
	candidates, _, err := sourceindex.ScanFiles(g.Root, g.ScanOptions)
	if err != nil {
		return nil, err
	}
	g.report(ProgressEvent{Phase: PhaseScan, Message: fmt.Sprintf("已扫描到 %d 个候选文件", len(candidates)), Done: 1, Total: 1})
	bundle, err := g.Navigator.Generate(ctx, NavigationRequest{
		ProjectRoot: g.Root,
		Revision:    g.Head,
		Language:    g.language(),
		Candidates:  candidates,
		Existing:    readExistingMapPages(g.Root),
		Progress:    g.Progress,
	})
	if err != nil {
		return nil, err
	}
	g.Warnings = append(g.Warnings, bundle.Warnings...)

	g.report(ProgressEvent{Phase: PhaseConvert, Message: "正在把 OpenWiki 导航页转换为轻量地图"})
	byID := map[string]int{}
	domains := make([]Domain, 0, len(bundle.Files))
	paths := make([]string, 0, len(bundle.Files))
	for relative := range bundle.Files {
		paths = append(paths, relative)
	}
	sort.Strings(paths)
	for index, relative := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		domain, err := g.domainFromNavigation(relative, bundle.Files[relative], candidates)
		g.report(ProgressEvent{
			Phase:   PhaseConvert,
			Message: fmt.Sprintf("正在转换 %d/%d 个领域", index+1, len(paths)),
			Done:    index + 1,
			Total:   len(paths),
		})
		if err != nil {
			g.Warnings = append(g.Warnings, fmt.Sprintf("skipped %s: %v", relative, err))
			continue
		}
		if len(domain.Entries) == 0 {
			g.Warnings = append(g.Warnings, fmt.Sprintf("skipped %s: no valid entries", relative))
			continue
		}
		domain = g.trimCap(domain)
		if merged, ok := g.mergeIntoExisting(domain); ok {
			domain = merged
		}
		if err := Gate(g.Root, domain, g.Existing, g.cap()); err != nil {
			g.Warnings = append(g.Warnings, fmt.Sprintf("skipped %s: %v", relative, err))
			continue
		}
		if index, ok := byID[domain.ID]; ok {
			domains[index].Entries = append(domains[index].Entries, domain.Entries...)
			domains[index] = g.trimCap(domains[index])
			continue
		}
		byID[domain.ID] = len(domains)
		domains = append(domains, domain)
	}
	if len(domains) == 0 {
		return nil, fmt.Errorf("OpenWiki produced no valid map domains")
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].ID < domains[j].ID })
	entries := 0
	for _, domain := range domains {
		entries += len(domain.Entries)
	}
	g.report(ProgressEvent{Phase: PhaseConvert, Message: fmt.Sprintf("已生成 %d 个领域、%d 个条目", len(domains), entries), Done: 1, Total: 1})
	return domains, nil
}

func (g *Generator) RewriteEntries(ctx context.Context, domain Domain, staleIDs []string) (Domain, error) {
	stale := map[string]bool{}
	affected := make([]string, 0, len(staleIDs))
	for _, id := range staleIDs {
		stale[id] = true
	}
	for _, entry := range domain.Entries {
		if !stale[entry.ID] {
			continue
		}
		for _, target := range entry.Targets {
			if path := strings.TrimSpace(target.Path); path != "" {
				affected = append(affected, path)
			}
		}
	}
	if len(affected) == 0 {
		return Domain{}, fmt.Errorf("no affected paths for stale entries")
	}
	candidates, _, err := sourceindex.ScanFiles(g.Root, g.ScanOptions)
	if err != nil {
		return Domain{}, err
	}
	g.report(ProgressEvent{Phase: PhaseGenerate, Message: fmt.Sprintf("正在重写 %d 个过期条目", len(staleIDs))})
	bundle, err := g.Navigator.Rewrite(ctx, NavigationRequest{
		ProjectRoot: g.Root,
		Revision:    g.Head,
		Language:    g.language(),
		Candidates:  candidates,
		Existing:    readExistingMapPages(g.Root),
		Affected:    affected,
		Progress:    g.Progress,
	}, domain, staleIDs)
	if err != nil {
		return Domain{}, err
	}
	g.Warnings = append(g.Warnings, bundle.Warnings...)
	rewritten, err := g.pickRewrittenDomain(bundle, domain, candidates)
	if err != nil {
		return Domain{}, err
	}
	byKey := map[string]Entry{}
	byTarget := map[string]Entry{}
	byPath := map[string]Entry{}
	for _, entry := range rewritten.Entries {
		byKey[entry.ID] = entry
		byKey[stableSlug(entry.Title)] = entry
		for _, target := range entry.Targets {
			byTarget[target.Path+"\x00"+target.Symbol] = entry
			byPath[target.Path] = entry
		}
	}
	result := domain
	result.Entries = make([]Entry, 0, len(domain.Entries))
	replaced := false
	for _, original := range domain.Entries {
		if !stale[original.ID] {
			result.Entries = append(result.Entries, original)
			continue
		}
		if replacement, ok := byKey[original.ID]; ok {
			result.Entries = append(result.Entries, replacement)
			replaced = true
			continue
		}
		if replacement, ok := byKey[stableSlug(original.Title)]; ok {
			replacement.ID = original.ID
			result.Entries = append(result.Entries, replacement)
			replaced = true
			continue
		}
		if replacement, ok := matchRewrittenByTarget(byTarget, byPath, original); ok {
			replacement.ID = original.ID
			result.Entries = append(result.Entries, replacement)
			replaced = true
			continue
		}
		result.Entries = append(result.Entries, original)
	}
	if !replaced {
		return Domain{}, fmt.Errorf("OpenWiki did not rewrite any stale entry")
	}
	effectiveCap := g.cap()
	if len(result.Entries) > effectiveCap {
		effectiveCap = len(result.Entries)
	}
	if err := Gate(g.Root, result, g.Existing, effectiveCap); err != nil {
		return Domain{}, err
	}
	return result, nil
}

func (g *Generator) domainFromNavigation(relative string, data []byte, candidates []string) (Domain, error) {
	frontmatter, ok := splitFrontmatter(data)
	if !ok {
		return Domain{}, fmt.Errorf("missing frontmatter")
	}
	var parsed struct {
		Title       string      `yaml:"title"`
		Description string      `yaml:"description"`
		Navigation  []entryFile `yaml:"navigation"`
	}
	if err := yaml.Unmarshal(frontmatter, &parsed); err != nil {
		return Domain{}, err
	}
	id := stableSlug(parsed.Title)
	if parts := strings.Split(filepath.ToSlash(relative), "/"); len(parts) >= 3 {
		for index, part := range parts {
			if part == "domains" && index+1 < len(parts) && parts[index+1] != "index.md" {
				id = stableSlug(parts[index+1])
				break
			}
		}
	}
	if id == "" {
		id = stableSlug(filepath.Base(filepath.Dir(filepath.FromSlash(relative))))
	}
	domain := Domain{ID: id, Description: strings.TrimSpace(parsed.Description)}
	allowed := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		allowed[candidate] = true
	}
	entryIDs := map[string]int{}
	for _, rawEntry := range parsed.Navigation {
		entry := Entry{
			Title:      strings.TrimSpace(rawEntry.Title),
			Status:     StatusFresh,
			Basis:      strings.TrimSpace(g.Head),
			Queries:    copyStrings(rawEntry.Queries),
			SearchText: copyStrings(rawEntry.SearchText),
			Targets:    make([]Target, 0, len(rawEntry.Targets)),
		}
		entry.ID = stableSlug(entry.Title)
		if entry.ID == "" {
			continue
		}
		if count := entryIDs[entry.ID]; count > 0 {
			entryIDs[entry.ID] = count + 1
			entry.ID = fmt.Sprintf("%s-%d", entry.ID, count+1)
		} else {
			entryIDs[entry.ID] = 1
		}
		for _, rawTarget := range rawEntry.Targets {
			normalized, ok := normalizeMapPath(rawTarget.Path)
			if !ok || !allowed[normalized] {
				g.Warnings = append(g.Warnings, fmt.Sprintf("dropped target path %q from entry %q", rawTarget.Path, entry.Title))
				continue
			}
			info := readTargetFile(map[string]targetFileInfo{}, g.Root, normalized)
			if !info.exists {
				g.Warnings = append(g.Warnings, fmt.Sprintf("dropped missing target %q from entry %q", rawTarget.Path, entry.Title))
				continue
			}
			symbol := strings.TrimSpace(rawTarget.Symbol)
			if symbol != "" && !identifierSymbol(symbol) {
				g.Warnings = append(g.Warnings, fmt.Sprintf("dropped non-identifier symbol %q from %s", symbol, rawTarget.Path))
				symbol = ""
			}
			if symbol != "" && !fileContainsSymbol(info.content, symbol) {
				g.Warnings = append(g.Warnings, fmt.Sprintf("dropped missing symbol %q from %q in entry %q", symbol, rawTarget.Path, entry.Title))
				continue
			}
			kind := strings.TrimSpace(rawTarget.Kind)
			if kind == "" {
				kind = KindSource
			}
			entry.Targets = append(entry.Targets, Target{
				Kind: kind, Path: normalized, Symbol: symbol,
				Purpose: strings.TrimSpace(rawTarget.Purpose), Hash: info.hash,
			})
		}
		if len(entry.Targets) > 0 {
			domain.Entries = append(domain.Entries, entry)
		}
	}
	return domain, nil
}

func (g *Generator) pickRewrittenDomain(bundle NavigationBundle, original Domain, candidates []string) (Domain, error) {
	best := Domain{}
	found := false
	for relative, data := range bundle.Files {
		domain, err := g.domainFromNavigation(relative, data, candidates)
		if err != nil {
			continue
		}
		if !found || domain.ID == original.ID {
			best = domain
			found = true
		}
	}
	if !found || len(best.Entries) == 0 {
		return Domain{}, fmt.Errorf("OpenWiki returned no usable rewritten domain")
	}
	best.ID = original.ID
	if best.Description == "" {
		best.Description = original.Description
	}
	return best, nil
}

func (g *Generator) trimCap(domain Domain) Domain {
	if len(domain.Entries) <= g.cap() {
		return domain
	}
	dropped := len(domain.Entries) - g.cap()
	g.Warnings = append(g.Warnings, fmt.Sprintf("domain %s exceeded %d entries; dropped %d lower-priority entries", domain.ID, g.cap(), dropped))
	domain.Entries = domain.Entries[:g.cap()]
	return domain
}

func (g *Generator) mergeIntoExisting(generated Domain) (Domain, bool) {
	generatedFiles := entryTargetFiles(generated)
	if len(generatedFiles) == 0 {
		return Domain{}, false
	}
	bestIndex, bestRatio := -1, 0.0
	for index, existing := range g.Existing {
		existingFiles := entryTargetFiles(existing)
		if len(existingFiles) == 0 {
			continue
		}
		intersection := 0
		for file := range generatedFiles {
			if existingFiles[file] {
				intersection++
			}
		}
		ratio := float64(intersection) / float64(len(generatedFiles))
		if ratio >= 0.5 && ratio > bestRatio {
			bestIndex, bestRatio = index, ratio
		}
	}
	if bestIndex < 0 {
		return Domain{}, false
	}
	merged := g.Existing[bestIndex]
	merged.Entries = append(append([]Entry{}, merged.Entries...), generated.Entries...)
	if len(merged.Entries) > g.cap() {
		dropped := len(merged.Entries) - g.cap()
		g.Warnings = append(g.Warnings, fmt.Sprintf("domain %s exceeded %d entries after merging; dropped %d entries", merged.ID, g.cap(), dropped))
		merged.Entries = merged.Entries[:g.cap()]
	}
	return merged, true
}

func entryTargetFiles(domain Domain) map[string]bool {
	files := map[string]bool{}
	for _, entry := range domain.Entries {
		for _, target := range entry.Targets {
			if normalized, ok := normalizeMapPath(target.Path); ok {
				files[normalized] = true
			}
		}
	}
	return files
}

func identifierSymbol(value string) bool {
	if value == "" {
		return true
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		switch r {
		case '_', '.', '$', '<', '>', '`':
			continue
		default:
			return false
		}
	}
	return true
}

func readExistingMapPages(root string) map[string][]byte {
	pages := map[string][]byte{}
	domainsRoot := filepath.Join(root, "KnowledgeBase", "project", "domains")
	_ = filepath.Walk(domainsRoot, func(current string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if !strings.EqualFold(info.Name(), "index.md") {
			return nil
		}
		data, readErr := os.ReadFile(current)
		if readErr != nil {
			return nil
		}
		relative, relErr := filepath.Rel(root, current)
		if relErr != nil {
			return nil
		}
		pages[filepath.ToSlash(relative)] = data
		return nil
	})
	return pages
}

func matchRewrittenByTarget(byTarget, byPath map[string]Entry, entry Entry) (Entry, bool) {
	for _, target := range entry.Targets {
		if replacement, ok := byTarget[target.Path+"\x00"+target.Symbol]; ok {
			return replacement, true
		}
		if replacement, ok := byPath[target.Path]; ok {
			return replacement, true
		}
	}
	return Entry{}, false
}
