package knowledgemap

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type domainFile struct {
	ManagedBy   string      `yaml:"managedBy,omitempty"`
	ID          string      `yaml:"id,omitempty"`
	Type        string      `yaml:"type,omitempty"`
	Title       string      `yaml:"title,omitempty"`
	Description string      `yaml:"description,omitempty"`
	Navigation  []entryFile `yaml:"navigation,omitempty"`
}

type entryFile struct {
	ID         string       `yaml:"id,omitempty"`
	Title      string       `yaml:"title,omitempty"`
	Status     string       `yaml:"status,omitempty"`
	Basis      string       `yaml:"basis,omitempty"`
	Queries    []string     `yaml:"queries,omitempty"`
	SearchText []string     `yaml:"searchText,omitempty"`
	Targets    []targetFile `yaml:"targets,omitempty"`
}

type targetFile struct {
	Kind    string `yaml:"kind,omitempty"`
	Path    string `yaml:"path"`
	Symbol  string `yaml:"symbol,omitempty"`
	Purpose string `yaml:"purpose,omitempty"`
	Hash    string `yaml:"hash,omitempty"`
}

func Load(projectRoot string) ([]Domain, error) {
	projectDir := filepath.Join(projectRoot, filepath.FromSlash(projectRelative))
	var files []string
	err := filepath.Walk(projectDir, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info == nil || info.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(current), ".md") {
			return nil
		}
		files = append(files, current)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	sort.Strings(files)

	domains := make([]Domain, 0)
	seen := map[string]int{}
	for _, filePath := range files {
		data, readErr := os.ReadFile(filePath)
		if readErr != nil {
			continue
		}
		parsed, ok := parseDomainFile(data)
		if !ok {
			continue
		}
		if parsed.ManagedBy != managedByNexusMap && len(parsed.Navigation) == 0 {
			continue
		}
		relative, relErr := filepath.Rel(projectDir, filePath)
		if relErr != nil {
			continue
		}
		// The project root index is a navigation list, not a domain page.
		if filepath.ToSlash(relative) == "index.md" {
			continue
		}
		domain := convertDomainFile(parsed, filepath.ToSlash(relative))
		domain.Revision = contentRevision(data)
		if domain.ID == "" {
			continue
		}
		if count := seen[domain.ID]; count > 0 {
			seen[domain.ID] = count + 1
			domain.ID = fmt.Sprintf("%s-%d", domain.ID, count+1)
		} else {
			seen[domain.ID] = 1
		}
		domains = append(domains, domain)
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].ID < domains[j].ID })
	return domains, nil
}

func SaveDomain(projectRoot string, domain Domain, expectedRevision string) error {
	if !validDomainID(domain.ID) {
		return fmt.Errorf("invalid domain id %q", domain.ID)
	}
	target := filepath.Join(projectRoot, filepath.FromSlash(domainRelativePath(domain.ID)))
	data, err := marshalDomainFile(domain)
	if err != nil {
		return err
	}
	existing, readErr := os.ReadFile(target)
	switch {
	case readErr == nil:
		actual := contentRevision(existing)
		if expectedRevision == "" || expectedRevision != actual {
			return ErrConflict
		}
	case os.IsNotExist(readErr):
		if expectedRevision != "" {
			return ErrConflict
		}
	default:
		return readErr
	}
	if len(domain.Entries) == 0 {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
		_ = os.Remove(filepath.Dir(target))
		return regenerateDomainIndex(projectRoot)
	}
	if err := writeMapFileAtomic(target, data); err != nil {
		return err
	}
	return regenerateDomainIndex(projectRoot)
}

func parseDomainFile(data []byte) (domainFile, bool) {
	frontmatter, ok := splitFrontmatter(data)
	if !ok {
		return domainFile{}, false
	}
	var parsed domainFile
	if err := yaml.Unmarshal(frontmatter, &parsed); err != nil {
		return domainFile{}, false
	}
	return parsed, true
}

func convertDomainFile(parsed domainFile, relativePath string) Domain {
	domain := Domain{
		ID:          strings.TrimSpace(parsed.ID),
		Description: strings.TrimSpace(parsed.Description),
		Entries:     make([]Entry, 0, len(parsed.Navigation)),
	}
	if domain.ID == "" {
		domain.ID = stableSlug(parsed.Title)
	}
	if domain.ID == "" {
		domain.ID = domainIDFromPath(relativePath)
	}
	entryIDs := map[string]int{}
	for _, rawEntry := range parsed.Navigation {
		entry := Entry{
			ID:         strings.TrimSpace(rawEntry.ID),
			Title:      strings.TrimSpace(rawEntry.Title),
			Status:     strings.TrimSpace(rawEntry.Status),
			Basis:      strings.TrimSpace(rawEntry.Basis),
			Queries:    copyStrings(rawEntry.Queries),
			SearchText: copyStrings(rawEntry.SearchText),
			Targets:    make([]Target, 0, len(rawEntry.Targets)),
		}
		if entry.ID == "" {
			entry.ID = stableSlug(entry.Title)
		}
		if entry.ID == "" {
			entry.ID = "entry"
		}
		if count := entryIDs[entry.ID]; count > 0 {
			entryIDs[entry.ID] = count + 1
			entry.ID = fmt.Sprintf("%s-%d", entry.ID, count+1)
		} else {
			entryIDs[entry.ID] = 1
		}
		missingHash := false
		for _, rawTarget := range rawEntry.Targets {
			targetPath, ok := normalizeMapPath(rawTarget.Path)
			if !ok {
				missingHash = true
				continue
			}
			hash := strings.TrimSpace(rawTarget.Hash)
			if hash == "" {
				missingHash = true
			}
			entry.Targets = append(entry.Targets, Target{
				Path:    targetPath,
				Symbol:  strings.TrimSpace(rawTarget.Symbol),
				Kind:    strings.TrimSpace(rawTarget.Kind),
				Purpose: strings.TrimSpace(rawTarget.Purpose),
				Hash:    hash,
			})
		}
		if entry.Status != StatusFresh || entry.Basis == "" || missingHash {
			entry.Status = StatusStale
		}
		domain.Entries = append(domain.Entries, entry)
	}
	return domain
}

func marshalDomainFile(domain Domain) ([]byte, error) {
	file := domainFile{
		ManagedBy:   managedByNexusMap,
		ID:          domain.ID,
		Description: strings.TrimSpace(domain.Description),
		Navigation:  make([]entryFile, 0, len(domain.Entries)),
	}
	entryIDs := map[string]int{}
	for _, entry := range domain.Entries {
		status := entry.Status
		if status == "" {
			status = StatusFresh
		}
		id := entry.ID
		if id == "" {
			id = stableSlug(entry.Title)
		}
		if id == "" {
			id = "entry"
		}
		if count := entryIDs[id]; count > 0 {
			entryIDs[id] = count + 1
			id = fmt.Sprintf("%s-%d", id, count+1)
		} else {
			entryIDs[id] = 1
		}
		converted := entryFile{
			ID:         id,
			Title:      strings.TrimSpace(entry.Title),
			Status:     status,
			Basis:      strings.TrimSpace(entry.Basis),
			Queries:    copyStrings(entry.Queries),
			SearchText: copyStrings(entry.SearchText),
			Targets:    make([]targetFile, 0, len(entry.Targets)),
		}
		for _, target := range entry.Targets {
			targetPath, ok := normalizeMapPath(target.Path)
			if !ok {
				return nil, fmt.Errorf("invalid target path %q in entry %s", target.Path, entry.Title)
			}
			converted.Targets = append(converted.Targets, targetFile{
				Kind:    strings.TrimSpace(target.Kind),
				Path:    targetPath,
				Symbol:  strings.TrimSpace(target.Symbol),
				Purpose: strings.TrimSpace(target.Purpose),
				Hash:    strings.TrimSpace(target.Hash),
			})
		}
		file.Navigation = append(file.Navigation, converted)
	}
	body, err := yaml.Marshal(file)
	if err != nil {
		return nil, err
	}
	var builder strings.Builder
	builder.WriteString("---\n")
	builder.Write(body)
	builder.WriteString("---\n")
	writeDomainBody(&builder, file.Navigation)
	return []byte(builder.String()), nil
}

// writeDomainBody renders the entries as Markdown so graph builders can index them: they turn only
// headings into nodes, so each entry title and each query becomes a heading, while targets stay in
// the entry's section as `path::symbol` lines that a section lookup returns. Load reads the
// frontmatter only, so the body never changes what a domain means.
func writeDomainBody(builder *strings.Builder, entries []entryFile) {
	for _, entry := range entries {
		title := headingText(entry.Title)
		if title == "" {
			title = headingText(entry.ID)
		}
		builder.WriteString("\n## " + title + "\n")
		for _, text := range entry.SearchText {
			if line := headingText(text); line != "" {
				builder.WriteString("\n" + line + "\n")
			}
		}
		if len(entry.Targets) > 0 {
			builder.WriteString("\n")
			writeTargetLines(builder, entry.Targets)
		}
		for _, query := range entry.Queries {
			if heading := headingText(query); heading != "" {
				builder.WriteString("\n### " + heading + "\n\n")
				writeTargetLines(builder, entry.Targets)
			}
		}
	}
}

// writeTargetLines lists an entry's targets as `path::symbol` lines. Each query heading repeats them
// so a graph node for a question links directly to its code, not only to the entry above.
func writeTargetLines(builder *strings.Builder, targets []targetFile) {
	for _, target := range targets {
		reference := strings.ReplaceAll(target.Path, "`", "")
		if symbol := strings.ReplaceAll(target.Symbol, "`", ""); symbol != "" {
			reference += "::" + symbol
		}
		line := "- `" + reference + "`"
		if purpose := headingText(target.Purpose); purpose != "" {
			line += " - " + purpose
		}
		builder.WriteString(line + "\n")
	}
}

// headingText folds text onto one line and drops leading '#', so model-written text can neither
// break a heading across lines nor open a heading of its own.
func headingText(value string) string {
	return strings.TrimLeft(strings.Join(strings.Fields(value), " "), "# ")
}

func regenerateDomainIndex(projectRoot string) error {
	domains, err := Load(projectRoot)
	if err != nil {
		return err
	}
	var body strings.Builder
	body.WriteString("# Project Domains\n\n")
	for _, domain := range domains {
		description := strings.TrimSpace(domain.Description)
		if description == "" {
			body.WriteString(fmt.Sprintf("- [%s](domains/%s/index.md)\n", domain.ID, domain.ID))
			continue
		}
		body.WriteString(fmt.Sprintf("- [%s](domains/%s/index.md) - %s\n", domain.ID, domain.ID, description))
	}
	// The project index is written by Nexus, so it carries the same marker as
	// domain pages. Without it, a later regenerate would treat the file as a
	// hand-written document and refuse to replace it.
	content := fmt.Sprintf("---\nmanagedBy: %s\n---\n%s", managedByNexusMap, body.String())
	target := filepath.Join(projectRoot, filepath.FromSlash(projectRelative), "index.md")
	if existing, readErr := os.ReadFile(target); readErr == nil && string(existing) == content {
		return nil
	}
	return writeMapFileAtomic(target, []byte(content))
}

func splitFrontmatter(data []byte) ([]byte, bool) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.TrimLeft(text, " \t\n")
	if !strings.HasPrefix(text, "---\n") {
		return nil, false
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, false
	}
	return []byte(rest[:end]), true
}

func normalizeMapPath(value string) (string, bool) {
	value = filepath.ToSlash(strings.TrimSpace(value))
	if value == "" || strings.HasPrefix(value, "/") || strings.Contains(value, ":") {
		return "", false
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return "", false
	}
	return cleaned, true
}

func validDomainID(value string) bool {
	if value == "" || len(value) > 120 {
		return false
	}
	for index, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.':
			if index == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func stableSlug(value string) string {
	lowered := strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	lastDash := false
	for _, r := range lowered {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && builder.Len() > 0 {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug != "" {
		return slug
	}
	sum := sha256.Sum256([]byte(value))
	return "n" + hex.EncodeToString(sum[:4])
}

func domainIDFromPath(relativePath string) string {
	parts := strings.Split(relativePath, "/")
	for index, part := range parts {
		if part == domainsRelative && index+1 < len(parts) {
			return stableSlug(parts[index+1])
		}
	}
	base := strings.TrimSuffix(path.Base(relativePath), path.Ext(relativePath))
	return stableSlug(base)
}

func domainRelativePath(domainID string) string {
	return projectRelative + "/" + domainsRelative + "/" + domainID + "/" + domainFileName
}

func contentRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func copyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		result = append(result, trimmed)
	}
	return result
}

func writeMapFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
