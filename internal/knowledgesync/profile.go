package knowledgesync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"nexus-agents/internal/knowledgemap"
)

const (
	ProfileVersion           = 1
	ProfileRelativePath      = "KnowledgeBase/Setting.yaml"
	DefaultKnowledgeRoot     = "KnowledgeBase/project"
	DefaultMaxFilesPerUpdate = 200
)

var ErrProfileNotFound = errors.New("knowledge sync profile not found")

var DefaultScanExtensions = []string{"cs", "go"}

type Profile struct {
	Version   int               `json:"version" yaml:"version"`
	Knowledge KnowledgeSettings `json:"knowledge" yaml:"knowledge"`
	Scan      ScanSettings      `json:"scan" yaml:"scan"`
	CodeGraph CodeGraphSettings `json:"codeGraph" yaml:"codeGraph"`
	Migration MigrationSettings `json:"migration,omitempty" yaml:"migration,omitempty"`

	parseWarnings []string `json:"-" yaml:"-"`
}

type MigrationSettings struct {
	Version int `json:"version" yaml:"version"`
}

type KnowledgeSettings struct {
	Root          string `json:"root" yaml:"root"`
	Language      string `json:"language" yaml:"language"`
	UpdateMode    string `json:"updateMode" yaml:"updateMode"`
	DefaultBranch string `json:"defaultBranch" yaml:"defaultBranch"`
}

type ScanSettings struct {
	Source     string     `json:"source" yaml:"source"`
	Extensions []string   `json:"extensions,omitempty" yaml:"extensions,omitempty"`
	Rules      []ScanRule `json:"rules" yaml:"rules"`
	Limits     ScanLimits `json:"limits" yaml:"limits"`
}

type ScanRule struct {
	Pattern    string  `json:"pattern" yaml:"pattern"`
	Action     string  `json:"action" yaml:"action"`
	Category   string  `json:"category,omitempty" yaml:"category,omitempty"`
	Priority   string  `json:"priority,omitempty" yaml:"priority,omitempty"`
	Reason     string  `json:"reason,omitempty" yaml:"reason,omitempty"`
	Confidence float64 `json:"confidence,omitempty" yaml:"confidence,omitempty"`
	Hard       bool    `json:"hard,omitempty" yaml:"-"`
}

type ScanLimits struct {
	MaxFileSizeKB     int `json:"maxFileSizeKB" yaml:"maxFileSizeKB"`
	MaxFilesPerRun    int `json:"maxFilesPerRun" yaml:"maxFilesPerRun"`
	MaxFilesPerUpdate int `json:"maxFilesPerUpdate" yaml:"maxFilesPerUpdate"`
}

type CodeGraphSettings struct {
	Enabled             bool `json:"enabled" yaml:"enabled"`
	ImpactDepth         int  `json:"impactDepth" yaml:"impactDepth"`
	IncludeCallers      bool `json:"includeCallers" yaml:"includeCallers"`
	IncludeCallees      bool `json:"includeCallees" yaml:"includeCallees"`
	IncludeRelatedTests bool `json:"includeRelatedTests" yaml:"includeRelatedTests"`
}

func DefaultProfile() Profile {
	return Profile{
		Version: ProfileVersion,
		Knowledge: KnowledgeSettings{
			Root:          DefaultKnowledgeRoot,
			Language:      knowledgemap.DefaultLanguage,
			UpdateMode:    "proposal",
			DefaultBranch: "develop",
		},
		Scan: ScanSettings{
			Source:     "git-tracked",
			Extensions: append([]string(nil), DefaultScanExtensions...),
			Rules:      []ScanRule{},
			Limits:     ScanLimits{MaxFileSizeKB: 512, MaxFilesPerRun: 3000, MaxFilesPerUpdate: DefaultMaxFilesPerUpdate},
		},
		CodeGraph: CodeGraphSettings{
			Enabled: true, ImpactDepth: 2,
			IncludeCallers: true, IncludeCallees: true, IncludeRelatedTests: true,
		},
	}
}

// MapLanguage reports the language project knowledge is written in. It comes
// from knowledge.language in KnowledgeBase/Setting.yaml; a missing or unreadable
// profile falls back to knowledgemap.DefaultLanguage.
func MapLanguage(projectRoot string) string {
	profile, err := LoadProfile(projectRoot)
	if err != nil {
		return knowledgemap.DefaultLanguage
	}
	if language := strings.TrimSpace(profile.Knowledge.Language); language != "" {
		return language
	}
	return knowledgemap.DefaultLanguage
}

func LoadProfile(projectRoot string) (Profile, error) {
	data, err := os.ReadFile(filepath.Join(projectRoot, filepath.FromSlash(ProfileRelativePath)))
	if os.IsNotExist(err) {
		return Profile{}, ErrProfileNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	return ParseProfile(data)
}

func ParseProfile(data []byte) (Profile, error) {
	issues := inspectProfileDocument(data)
	if len(issues.typeErrors) > 0 {
		return Profile{}, fmt.Errorf("parse %s: %s", ProfileRelativePath, strings.Join(issues.typeErrors, "; "))
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var profile Profile
	if err := decoder.Decode(&profile); err != nil {
		return Profile{}, fmt.Errorf("parse %s: %w", ProfileRelativePath, err)
	}
	for _, key := range issues.unknown {
		profile.parseWarnings = append(profile.parseWarnings, fmt.Sprintf("忽略了未知配置项：%s", key))
	}
	normalizeProfile(&profile)
	if err := ValidateProfile(profile); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

func SerializeProfile(profile Profile) ([]byte, error) {
	normalizeProfile(&profile)
	if err := ValidateProfile(profile); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)
	if err := encoder.Encode(profile); err != nil {
		return nil, err
	}
	_ = encoder.Close()
	return buffer.Bytes(), nil
}

func SaveProfile(projectRoot string, profile Profile) error {
	data, err := SerializeProfile(profile)
	if err != nil {
		return err
	}
	target, err := SafeProjectPath(projectRoot, ProfileRelativePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(target, data, 0o644)
}

func ValidateProfile(profile Profile) error {
	if profile.Version != ProfileVersion {
		return fmt.Errorf("unsupported profile version %d", profile.Version)
	}
	if profile.Knowledge.Root != DefaultKnowledgeRoot {
		return fmt.Errorf("knowledge.root must be %s", DefaultKnowledgeRoot)
	}
	if profile.Knowledge.UpdateMode != "proposal" {
		return fmt.Errorf("knowledge.updateMode must be proposal")
	}
	if profile.Scan.Source != "git-tracked" {
		return fmt.Errorf("scan.source must be git-tracked")
	}
	if len(profile.Scan.Extensions) > 32 {
		return fmt.Errorf("scan.extensions exceeds the 32 extension limit")
	}
	for index, extension := range profile.Scan.Extensions {
		if !scanExtensionPattern.MatchString(extension) {
			return fmt.Errorf("scan.extensions[%d] must be a simple lowercase extension like cs or go", index)
		}
	}
	if profile.Scan.Limits.MaxFileSizeKB < 1 || profile.Scan.Limits.MaxFileSizeKB > 10240 {
		return fmt.Errorf("scan.limits.maxFileSizeKB must be between 1 and 10240")
	}
	if profile.Scan.Limits.MaxFilesPerRun < 1 || profile.Scan.Limits.MaxFilesPerRun > 50000 {
		return fmt.Errorf("scan.limits.maxFilesPerRun must be between 1 and 50000")
	}
	if profile.Scan.Limits.MaxFilesPerUpdate < 1 || profile.Scan.Limits.MaxFilesPerUpdate > 50000 {
		return fmt.Errorf("scan.limits.maxFilesPerUpdate must be between 1 and 50000")
	}
	for index, rule := range profile.Scan.Rules {
		if err := validateRelativePattern(rule.Pattern); err != nil {
			return fmt.Errorf("scan.rules[%d]: %w", index, err)
		}
	}
	if profile.CodeGraph.ImpactDepth < 0 || profile.CodeGraph.ImpactDepth > 5 {
		return fmt.Errorf("codeGraph.impactDepth must be between 0 and 5")
	}
	if profile.Migration.Version < 0 || profile.Migration.Version > 1 {
		return fmt.Errorf("migration.version must be 0 or 1")
	}
	return nil
}

func normalizeProfile(profile *Profile) {
	profile.Knowledge.Root = normalizeRelativePath(profile.Knowledge.Root)
	profile.Knowledge.Language = strings.TrimSpace(profile.Knowledge.Language)
	if profile.Knowledge.Language == "" {
		// Project knowledge defaults to Chinese; an empty or absent setting is
		// treated as the default rather than "no language".
		profile.Knowledge.Language = knowledgemap.DefaultLanguage
	}
	profile.Knowledge.UpdateMode = strings.ToLower(strings.TrimSpace(profile.Knowledge.UpdateMode))
	profile.Knowledge.DefaultBranch = strings.TrimSpace(profile.Knowledge.DefaultBranch)
	profile.Scan.Source = strings.ToLower(strings.TrimSpace(profile.Scan.Source))
	profile.Scan.Extensions = normalizeExtensions(profile.Scan.Extensions)
	if profile.Scan.Limits.MaxFilesPerUpdate <= 0 {
		profile.Scan.Limits.MaxFilesPerUpdate = DefaultMaxFilesPerUpdate
	}
	for index := range profile.Scan.Rules {
		profile.Scan.Rules[index].Pattern = normalizeRelativePath(profile.Scan.Rules[index].Pattern)
		profile.Scan.Rules[index].Action = strings.ToLower(strings.TrimSpace(profile.Scan.Rules[index].Action))
		profile.Scan.Rules[index].Category = strings.ToLower(strings.TrimSpace(profile.Scan.Rules[index].Category))
		profile.Scan.Rules[index].Priority = strings.ToLower(strings.TrimSpace(profile.Scan.Rules[index].Priority))
		profile.Scan.Rules[index].Reason = strings.TrimSpace(profile.Scan.Rules[index].Reason)
	}
	if profile.Scan.Rules == nil {
		profile.Scan.Rules = []ScanRule{}
	}
}

func atomicWriteFile(target string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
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
	if err := os.Chmod(tmpName, perm); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

var scanExtensionPattern = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

func normalizeExtensions(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		extension := strings.ToLower(strings.TrimSpace(value))
		extension = strings.TrimPrefix(extension, ".")
		if extension == "" || seen[extension] {
			continue
		}
		seen[extension] = true
		result = append(result, extension)
	}
	if len(result) == 0 {
		return append([]string(nil), DefaultScanExtensions...)
	}
	sort.Strings(result)
	return result
}

// EffectiveExtensions returns the normalized scan extension allowlist (no leading dots).
func EffectiveExtensions(profile Profile) []string {
	return normalizeExtensions(profile.Scan.Extensions)
}

// ExtensionAllowed reports whether a file extension (".cs", "cs") is in the allowlist.
func ExtensionAllowed(allowlist []string, extension string) bool {
	extension = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(extension), "."))
	if extension == "" {
		return false
	}
	for _, allowed := range allowlist {
		if allowed == extension {
			return true
		}
	}
	return false
}

// RankScanPriority orders scan rule priorities so higher ranks are kept longer
// when scan.limits.maxFilesPerRun truncates the manifest.
func RankScanPriority(value string) int {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "high":
		return 4
	case "medium":
		return 3
	case "low":
		return 1
	default:
		return 2
	}
}

// ManifestPriority returns the highest priority of any include rule matching the path.
func ManifestPriority(profile Profile, candidate string) int {
	rank := 0
	for _, rule := range profile.Scan.Rules {
		if rule.Action != "include" || !matchScanPattern(rule.Pattern, candidate) {
			continue
		}
		if value := RankScanPriority(rule.Priority); value > rank {
			rank = value
		}
	}
	if rank == 0 {
		rank = RankScanPriority("")
	}
	return rank
}

// LimitManifest enforces scan.limits.maxFilesPerRun on the final manifest,
// keeping the highest-priority matches first. It returns the kept paths and
// the number of dropped paths.
func LimitManifest(profile Profile, paths []string, limit int) ([]string, int) {
	if limit <= 0 || len(paths) <= limit {
		return paths, 0
	}
	ranked := append([]string(nil), paths...)
	sort.SliceStable(ranked, func(i, j int) bool {
		left := ManifestPriority(profile, ranked[i])
		right := ManifestPriority(profile, ranked[j])
		if left != right {
			return left > right
		}
		return ranked[i] < ranked[j]
	})
	return ranked[:limit], len(paths) - limit
}

// ProfileWarnings reports non-fatal scan rule problems: patterns that carry
// both actions and include rules that can never win because an exclude rule
// shadows them (exclude wins in the current semantics).
func ProfileWarnings(profile Profile) []string {
	warnings := append([]string(nil), profile.parseWarnings...)
	actions := map[string]map[string]bool{}
	for _, rule := range profile.Scan.Rules {
		if actions[rule.Pattern] == nil {
			actions[rule.Pattern] = map[string]bool{}
		}
		actions[rule.Pattern][rule.Action] = true
	}
	for _, pattern := range sortedMapKeys(actions) {
		if actions[pattern]["include"] && actions[pattern]["exclude"] {
			warnings = append(warnings, fmt.Sprintf("scan.rules: pattern %q has both include and exclude actions; the exclude wins", pattern))
		}
	}
	for index, rule := range profile.Scan.Rules {
		if rule.Action != "include" {
			continue
		}
		for otherIndex, other := range profile.Scan.Rules {
			if otherIndex == index || other.Action != "exclude" {
				continue
			}
			if excludeShadowsPattern(other.Pattern, rule.Pattern) {
				warnings = append(warnings, fmt.Sprintf("scan.rules[%d]: include %q is shadowed by exclude %q and never takes effect", index, rule.Pattern, other.Pattern))
				break
			}
		}
	}
	return warnings
}

func excludeShadowsPattern(excludePattern, includePattern string) bool {
	if excludePattern == includePattern {
		return true
	}
	if !strings.HasSuffix(excludePattern, "/**") {
		return false
	}
	prefix := strings.TrimSuffix(excludePattern, "/**")
	return includePattern == prefix || strings.HasPrefix(includePattern, prefix+"/")
}

func EffectiveRules(profile Profile) []ScanRule {
	rules := append([]ScanRule(nil), profile.Scan.Rules...)
	for _, pattern := range HardExclusionPatterns() {
		rules = append(rules, ScanRule{
			Pattern: pattern, Action: "exclude", Category: "safety", Priority: "critical",
			Reason: "Nexus hard safety exclusion.", Confidence: 1, Hard: true,
		})
	}
	return rules
}

func HardExclusionPatterns() []string {
	return []string{
		".git/**", ".env", ".env.*", "**/*.pem", "**/*.key", "**/credentials*",
		"**/secrets/**", "**/node_modules/**", "**/vendor/**", "**/dist/**",
		"**/build/**", "**/target/**", "**/bin/**", "**/obj/**", "**/.cache/**",
		"**/coverage/**",
	}
}

func IsHardExcluded(relative string) bool {
	relative = normalizeRelativePath(relative)
	lower := strings.ToLower(relative)
	base := strings.ToLower(path.Base(relative))
	if lower == ".git" || strings.HasPrefix(lower, ".git/") ||
		lower == ".env" || strings.HasPrefix(base, ".env.") ||
		strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") ||
		strings.Contains(base, "credential") ||
		strings.Contains(lower, "/secrets/") || strings.HasPrefix(lower, "secrets/") {
		return true
	}
	for _, segment := range []string{"node_modules", "vendor", "dist", "build", "target", "bin", "obj", ".cache", "coverage"} {
		if lower == segment || strings.HasPrefix(lower, segment+"/") || strings.Contains(lower, "/"+segment+"/") {
			return true
		}
	}
	return false
}

func IncludedPaths(profile Profile, candidates []string) []string {
	rules := EffectiveRules(profile)
	hasInclude := false
	for _, rule := range profile.Scan.Rules {
		if rule.Action == "include" {
			hasInclude = true
			break
		}
	}
	var included []string
	for _, candidate := range candidates {
		candidate = normalizeRelativePath(candidate)
		if candidate == "" || IsHardExcluded(candidate) {
			continue
		}
		include := !hasInclude
		excluded := false
		for _, rule := range rules {
			if !matchScanPattern(rule.Pattern, candidate) {
				continue
			}
			if rule.Action == "exclude" {
				excluded = true
			} else if !rule.Hard {
				include = true
			}
		}
		if include && !excluded {
			included = append(included, candidate)
		}
	}
	sort.Strings(included)
	return included
}

func matchScanPattern(patternValue, candidate string) bool {
	patternValue = normalizeRelativePath(patternValue)
	candidate = normalizeRelativePath(candidate)
	var expression strings.Builder
	expression.WriteString("^")
	for index := 0; index < len(patternValue); {
		switch {
		case index+1 < len(patternValue) && patternValue[index:index+2] == "**":
			expression.WriteString(".*")
			index += 2
		case patternValue[index] == '*':
			expression.WriteString("[^/]*")
			index++
		case patternValue[index] == '?':
			expression.WriteString("[^/]")
			index++
		default:
			expression.WriteString(regexp.QuoteMeta(string(patternValue[index])))
			index++
		}
	}
	expression.WriteString("$")
	matched, err := regexp.MatchString(expression.String(), candidate)
	return err == nil && matched
}

func ProfileHash(profile Profile) (string, error) {
	data, err := SerializeProfile(profile)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func SafeProjectPath(projectRoot, relative string) (string, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return "", fmt.Errorf("project root is empty")
	}
	if err := validateRelativePattern(relative); err != nil {
		return "", err
	}
	absoluteRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", err
	}
	if resolvedRoot, resolveErr := filepath.EvalSymlinks(absoluteRoot); resolveErr == nil {
		absoluteRoot = resolvedRoot
	}
	target := filepath.Join(absoluteRoot, filepath.FromSlash(normalizeRelativePath(relative)))
	resolved, err := filepath.Rel(absoluteRoot, target)
	if err != nil || resolved == ".." || strings.HasPrefix(resolved, ".."+string(filepath.Separator)) || filepath.IsAbs(resolved) {
		return "", fmt.Errorf("path escapes project root: %s", relative)
	}
	current := absoluteRoot
	for _, component := range strings.Split(filepath.Clean(resolved), string(filepath.Separator)) {
		if component == "." || component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if os.IsNotExist(statErr) {
			break
		}
		if statErr != nil {
			return "", statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("path contains a symbolic link: %s", relative)
		}
	}
	return target, nil
}

func validateRelativePattern(value string) error {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if value == "" {
		return fmt.Errorf("path is empty")
	}
	if filepath.IsAbs(value) || strings.HasPrefix(value, "/") {
		return fmt.Errorf("absolute paths are not allowed")
	}
	clean := path.Clean(value)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("path traversal is not allowed")
	}
	return nil
}

func normalizeRelativePath(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	value = strings.TrimPrefix(value, "./")
	if value == "" {
		return ""
	}
	return path.Clean(value)
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
