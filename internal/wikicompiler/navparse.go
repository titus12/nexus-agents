package wikicompiler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const (
	ProjectDirectory       = "KnowledgeBase/project/domains"
	GlobalPath             = "KnowledgeBase/global/relations.json"
	MaxRelationsPerFeature = 3
	MaxGlobalRelations     = 100
	MaxPageBytes           = 8 * 1024
)

type Target struct {
	Project string `json:"projectId,omitempty" yaml:"project,omitempty"`
	Path    string `json:"path" yaml:"path"`
	Symbol  string `json:"symbol,omitempty" yaml:"symbol,omitempty"`
	Kind    string `json:"kind" yaml:"kind"`
	Purpose string `json:"purpose,omitempty" yaml:"purpose,omitempty"`
	Date    string `json:"date,omitempty" yaml:"-"`
	Status  string `json:"status,omitempty" yaml:"-"`
}

type Entry struct {
	Title      string   `json:"title" yaml:"title"`
	Queries    []string `json:"queries,omitempty" yaml:"queries,omitempty"`
	SearchText []string `json:"searchText,omitempty" yaml:"searchText,omitempty"`
	Targets    []Target `json:"targets" yaml:"targets"`
}

type Relation struct {
	ID        string `json:"id"`
	Feature   string `json:"feature"`
	From      string `json:"fromProject"`
	To        string `json:"toProject"`
	Interface string `json:"interface"`
	Entry
	Evidence []Target `json:"evidence"`
}

func (r Relation) Key() string {
	return strings.ToLower(strings.Join([]string{r.From, r.Feature, r.To}, "\x00")) + "\x00" + r.Interface
}

func (r Relation) FeatureKey() string {
	return strings.ToLower(r.From + "\x00" + r.Feature)
}

var ErrLegacyPage = errors.New("no navigation entries")

// ParsePage only reads the navigation contract. Other frontmatter belongs to OKF.
func ParsePage(data []byte) ([]Entry, error) {
	return parsePage(data, MaxPageBytes)
}

// ParseExistingPage reads a map page that may carry extra fields (id/status/basis/hash).
func ParseExistingPage(data []byte) ([]Entry, error) {
	normalized := bytes.ReplaceAll(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(normalized, []byte("---\n")) {
		return nil, ErrLegacyPage
	}
	frontmatter, _, found := bytes.Cut(normalized[4:], []byte("\n---\n"))
	if !found {
		return nil, ErrLegacyPage
	}
	var metadata struct {
		Navigation yaml.Node `yaml:"navigation"`
	}
	if err := yaml.Unmarshal(frontmatter, &metadata); err != nil {
		return nil, fmt.Errorf("invalid navigation frontmatter: %w", err)
	}
	if metadata.Navigation.Kind == 0 {
		return nil, ErrLegacyPage
	}
	raw, err := yaml.Marshal(&metadata.Navigation)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := yaml.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// ParseGeneratedPage admits a bounded draft for compaction before publication.
func ParseGeneratedPage(data []byte) ([]Entry, error) {
	return parsePage(data, 8*MaxPageBytes)
}

func parsePage(data []byte, maxBytes int) ([]Entry, error) {
	normalized := bytes.ReplaceAll(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(normalized, []byte("---\n")) {
		return nil, ErrLegacyPage
	}
	frontmatter, _, found := bytes.Cut(normalized[4:], []byte("\n---\n"))
	if !found {
		return nil, ErrLegacyPage
	}
	if maxBytes > MaxPageBytes && len(frontmatter) > maxBytes {
		return nil, fmt.Errorf("navigation draft exceeds %d bytes", maxBytes)
	}
	var metadata struct {
		Navigation yaml.Node `yaml:"navigation"`
	}
	if err := yaml.Unmarshal(frontmatter, &metadata); err != nil {
		return nil, fmt.Errorf("invalid navigation frontmatter: %w", err)
	}
	if metadata.Navigation.Kind == 0 {
		return nil, ErrLegacyPage
	}
	if len(frontmatter) > maxBytes {
		return nil, fmt.Errorf("navigation page exceeds %d bytes", maxBytes)
	}
	raw, err := yaml.Marshal(&metadata.Navigation)
	if err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	var entries []Entry
	if err := decoder.Decode(&entries); err != nil {
		return nil, err
	}
	if len(entries) == 0 || len(entries) > 8 {
		return nil, fmt.Errorf("navigation must contain 1鈥? entries")
	}
	titles := map[string]bool{}
	for _, entry := range entries {
		if err := ValidateEntry(entry); err != nil {
			return nil, err
		}
		key := strings.ToLower(strings.TrimSpace(entry.Title))
		if titles[key] {
			return nil, fmt.Errorf("duplicate navigation title %q", entry.Title)
		}
		titles[key] = true
		for _, target := range entry.Targets {
			if target.Project != "" {
				return nil, fmt.Errorf("project navigation must reference local files: %s", target.Path)
			}
		}
	}
	return entries, nil
}

func ValidateEntry(entry Entry) error {
	if !shortText(entry.Title, 120) || len(entry.Queries) > 12 || len(entry.SearchText) > 4 || len(entry.Targets) == 0 || len(entry.Targets) > 8 {
		return fmt.Errorf("entry needs a short title, up to 12 queries, up to 4 search text fragments, and 1鈥? targets")
	}
	for _, query := range entry.Queries {
		if !shortText(query, 160) {
			return fmt.Errorf("invalid search query in %q", entry.Title)
		}
	}
	for _, text := range entry.SearchText {
		if !shortText(text, 400) {
			return fmt.Errorf("invalid search text in %q", entry.Title)
		}
	}
	seen := map[string]bool{}
	for _, target := range entry.Targets {
		if err := ValidateTarget(target); err != nil {
			return err
		}
		key := target.Project + "\x00" + target.Path + "\x00" + target.Symbol
		if seen[key] {
			return fmt.Errorf("duplicate target %s in %q", target.Path, entry.Title)
		}
		seen[key] = true
	}
	return nil
}

func ValidateTarget(target Target) error {
	switch target.Kind {
	case "source", "test", "requirement", "implementation", "acceptance", "contract", "document":
	default:
		return fmt.Errorf("invalid target kind %q", target.Kind)
	}
	if !ValidPath(target.Path) {
		return fmt.Errorf("invalid repository-relative target %q", target.Path)
	}
	if target.Symbol != "" && !shortText(target.Symbol, 150) || target.Purpose != "" && !shortText(target.Purpose, 160) {
		return fmt.Errorf("target symbol or purpose is too long or invalid: %s", target.Path)
	}
	return nil
}

func shortText(value string, maxRunes int) bool {
	return strings.TrimSpace(value) != "" && len([]rune(value)) <= maxRunes && strings.IndexFunc(value, unicode.IsControl) == -1
}

func ValidPath(value string) bool {
	return value != "" && len(value) <= 512 && value == strings.TrimSpace(value) && path.Clean(value) == value &&
		value != "." && value != ".." && !strings.HasPrefix(value, "../") && !strings.HasPrefix(value, "/") &&
		!strings.ContainsAny(value, "\\:*?<>|\"#") && strings.IndexFunc(value, unicode.IsControl) == -1
}

// RepositoryPath rejects symlink components, including for global index writes.
func RepositoryPath(root, relative string) (string, error) {
	if !ValidPath(relative) {
		return "", fmt.Errorf("invalid repository path %q", relative)
	}
	current := root
	for _, component := range strings.Split(relative, "/") {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symbolic links are not supported: %s", relative)
		}
	}
	return current, nil
}

func FileExists(root, relative string) bool {
	full, err := RepositoryPath(root, relative)
	if err != nil {
		return false
	}
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular()
}

// VerifyTarget checks path and identifier evidence. Identifier presence is a
// lexical check, so it does not assert that an overload or call graph is valid.
func VerifyTarget(root string, target Target) error {
	if !FileExists(root, target.Path) {
		return fmt.Errorf("target does not exist: %s", target.Path)
	}
	if target.Symbol == "" || (target.Kind != "source" && target.Kind != "test") {
		return nil
	}
	isIdentifier := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	parts := strings.Split(target.Symbol, ".")
	for _, part := range parts {
		if part == "" || strings.IndexFunc(part, func(r rune) bool { return !isIdentifier(r) }) >= 0 {
			return fmt.Errorf("invalid symbol %q in %s; use an identifier or Type.member", target.Symbol, target.Path)
		}
	}
	file, err := RepositoryPath(root, target.Path)
	if err != nil {
		return err
	}
	data, err := readPrefix(file, 10*1024*1024)
	if err != nil {
		return err
	}
	leaf := parts[len(parts)-1]
	for _, word := range strings.FieldsFunc(string(data), func(r rune) bool { return !isIdentifier(r) }) {
		if word == leaf {
			return nil
		}
	}
	return fmt.Errorf("symbol %q was not found in %s", target.Symbol, target.Path)
}

func readPrefix(file string, limit int) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit)))
}
