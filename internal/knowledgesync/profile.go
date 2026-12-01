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
	"unicode"

	"nexus-agents/internal/knowledgegraph/gbrain"

	"gopkg.in/yaml.v3"
)

const (
	ProfileVersion                = 1
	ProfileRelativePath           = "KnowledgeBase/Setting.yaml"
	DefaultKnowledgeRoot          = "KnowledgeBase/project"
	TestedOpenWikiVersion         = "0.3.3"
	TestedKnowledgeGraphProvider  = "gbrain"
	TestedGBrainVersion           = gbrain.TestedVersion
	DefaultMaxFilesPerUpdate      = 200
	DefaultOpenWikiTimeoutMinutes = 60
)

var ErrProfileNotFound = errors.New("knowledge sync profile not found")

// DefaultScanExtensions is the legacy direct-scan scope: git-managed source
// code files. Projects can widen it through scan.extensions.
var DefaultScanExtensions = []string{"cs", "go"}

// DefaultPolicyDiscoveryExtensions is used only while proposing a new scan
// policy. The reviewed profile still decides which of these candidates are
// included in normal OpenWiki runs.
var DefaultPolicyDiscoveryExtensions = []string{
	"cs", "go", "md", "mdx", "rst", "adoc", "json", "asmdef",
	"csproj", "sln", "mod", "toml", "xml", "gradle",
}

type Profile struct {
	Version        int                    `json:"version" yaml:"version"`
	Knowledge      KnowledgeSettings      `json:"knowledge" yaml:"knowledge"`
	Discovery      DiscoverySettings      `json:"discovery" yaml:"discovery"`
	Scan           ScanSettings           `json:"scan" yaml:"scan"`
	Instructions   InstructionSettings    `json:"instructions" yaml:"instructions"`
	CodeGraph      CodeGraphSettings      `json:"codeGraph" yaml:"codeGraph"`
	OpenWiki       OpenWikiSettings       `json:"openWiki" yaml:"openWiki"`
	KnowledgeGraph KnowledgeGraphSettings `json:"knowledgeGraph" yaml:"knowledgeGraph"`
	Schedule       ScheduleSettings       `json:"schedule" yaml:"schedule"`
	Ownership      OwnershipSettings      `json:"ownership" yaml:"ownership"`
}

type KnowledgeSettings struct {
	Root          string `json:"root" yaml:"root"`
	Language      string `json:"language" yaml:"language"`
	UpdateMode    string `json:"updateMode" yaml:"updateMode"`
	DefaultBranch string `json:"defaultBranch" yaml:"defaultBranch"`
}

type DiscoverySettings struct {
	Strategy              string `json:"strategy" yaml:"strategy"`
	GeneratedFromRevision string `json:"generatedFromRevision" yaml:"generatedFromRevision"`
	GeneratedAt           string `json:"generatedAt" yaml:"generatedAt"`
	Reviewed              bool   `json:"reviewed" yaml:"reviewed"`
	ReviewedBy            string `json:"reviewedBy" yaml:"reviewedBy"`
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

type InstructionSettings struct {
	RequiredTopics []string `json:"requiredTopics" yaml:"requiredTopics"`
	Additional     string   `json:"additional" yaml:"additional"`
}

const (
	CodeGraphProviderCodeGraph = "codegraph"
	CodeGraphProviderGraphify  = "graphify"
)

type CodeGraphSettings struct {
	Enabled             bool   `json:"enabled" yaml:"enabled"`
	Provider            string `json:"provider,omitempty" yaml:"provider,omitempty"`
	ImpactDepth         int    `json:"impactDepth" yaml:"impactDepth"`
	IncludeCallers      bool   `json:"includeCallers" yaml:"includeCallers"`
	IncludeCallees      bool   `json:"includeCallees" yaml:"includeCallees"`
	IncludeRelatedTests bool   `json:"includeRelatedTests" yaml:"includeRelatedTests"`
}

// ProviderValue returns the effective structure tool. An absent provider keeps
// the legacy CodeGraph behaviour without rewriting the stored profile.
func (s CodeGraphSettings) ProviderValue() string {
	value := strings.ToLower(strings.TrimSpace(s.Provider))
	if value == "" {
		return CodeGraphProviderCodeGraph
	}
	return value
}

func (p Profile) UsesCodeGraph() bool {
	return p.CodeGraph.ProviderValue() == CodeGraphProviderCodeGraph
}

func (p Profile) UsesGraphify() bool {
	return p.CodeGraph.ProviderValue() == CodeGraphProviderGraphify
}

type OpenWikiSettings struct {
	Enabled        bool   `json:"enabled" yaml:"enabled"`
	Version        string `json:"version" yaml:"version"`
	TimeoutMinutes int    `json:"timeoutMinutes" yaml:"timeoutMinutes"`
}

type KnowledgeGraphSettings struct {
	Enabled   bool                            `json:"enabled" yaml:"enabled"`
	Provider  string                          `json:"provider" yaml:"provider"`
	Version   string                          `json:"version" yaml:"version"`
	Brain     string                          `json:"brain" yaml:"brain"`
	SourceID  string                          `json:"sourceId" yaml:"sourceId"`
	Engine    string                          `json:"engine" yaml:"engine"`
	Transport string                          `json:"transport" yaml:"transport"`
	Sync      KnowledgeGraphSyncSettings      `json:"sync" yaml:"sync"`
	Export    KnowledgeGraphExportSettings    `json:"export" yaml:"export"`
	Query     KnowledgeGraphQuerySettings     `json:"query" yaml:"query"`
	Synthesis KnowledgeGraphSynthesisSettings `json:"synthesis" yaml:"synthesis"`
	Gaps      KnowledgeGraphGapSettings       `json:"gaps" yaml:"gaps"`
}

type KnowledgeGraphSyncSettings struct {
	OnProposalApplied    bool `json:"onProposalApplied" yaml:"onProposalApplied"`
	CommittedChangesOnly bool `json:"committedChangesOnly" yaml:"committedChangesOnly"`
	RetryMinutes         int  `json:"retryMinutes" yaml:"retryMinutes"`
	MaxRetries           int  `json:"maxRetries" yaml:"maxRetries"`
}

type KnowledgeGraphExportSettings struct {
	IncludeDomains          bool `json:"includeDomains" yaml:"includeDomains"`
	IncludeFeatures         bool `json:"includeFeatures" yaml:"includeFeatures"`
	IncludeCodeFacts        bool `json:"includeCodeFacts" yaml:"includeCodeFacts"`
	IncludeExternalEvidence bool `json:"includeExternalEvidence" yaml:"includeExternalEvidence"`
}

type KnowledgeGraphQuerySettings struct {
	TimeoutSeconds int  `json:"timeoutSeconds" yaml:"timeoutSeconds"`
	MaxResults     int  `json:"maxResults" yaml:"maxResults"`
	MaxGraphDepth  int  `json:"maxGraphDepth" yaml:"maxGraphDepth"`
	ShadowEnabled  bool `json:"shadowEnabled" yaml:"shadowEnabled"`
}

type KnowledgeGraphSynthesisSettings struct {
	Enabled   bool `json:"enabled" yaml:"enabled"`
	Automatic bool `json:"automatic" yaml:"automatic"`
}

type KnowledgeGraphGapSettings struct {
	Enabled        bool `json:"enabled" yaml:"enabled"`
	CreateProposal bool `json:"createProposal" yaml:"createProposal"`
}

type ScheduleSettings struct {
	Enabled              bool `json:"enabled" yaml:"enabled"`
	IntervalMinutes      int  `json:"intervalMinutes" yaml:"intervalMinutes"`
	CommittedChangesOnly bool `json:"committedChangesOnly" yaml:"committedChangesOnly"`
}

type OwnershipSettings struct {
	Owners          []string `json:"owners" yaml:"owners"`
	RequireApproval bool     `json:"requireApproval" yaml:"requireApproval"`
}

func DefaultProfile() Profile {
	return Profile{
		Version: ProfileVersion,
		Knowledge: KnowledgeSettings{
			Root:          DefaultKnowledgeRoot,
			Language:      "zh-CN",
			UpdateMode:    "proposal",
			DefaultBranch: "develop",
		},
		Discovery: DiscoverySettings{Strategy: "ai-assisted"},
		Scan: ScanSettings{
			Source:     "git-tracked",
			Extensions: append([]string(nil), DefaultScanExtensions...),
			Rules:      []ScanRule{},
			Limits:     ScanLimits{MaxFileSizeKB: 512, MaxFilesPerRun: 3000, MaxFilesPerUpdate: DefaultMaxFilesPerUpdate},
		},
		Instructions: InstructionSettings{
			RequiredTopics: []string{"service-responsibility", "integration-boundaries", "data-ownership", "verification-paths"},
		},
		CodeGraph: CodeGraphSettings{
			Enabled: true, Provider: CodeGraphProviderCodeGraph, ImpactDepth: 2,
			IncludeCallers: true, IncludeCallees: true, IncludeRelatedTests: true,
		},
		OpenWiki: OpenWikiSettings{Enabled: true, Version: TestedOpenWikiVersion, TimeoutMinutes: DefaultOpenWikiTimeoutMinutes},
		KnowledgeGraph: KnowledgeGraphSettings{
			Enabled:   true,
			Provider:  TestedKnowledgeGraphProvider,
			Version:   TestedGBrainVersion,
			Brain:     "nexus-development",
			SourceID:  "project:auto",
			Engine:    "pglite",
			Transport: "stdio",
			Sync: KnowledgeGraphSyncSettings{
				OnProposalApplied: true, CommittedChangesOnly: true, RetryMinutes: 5, MaxRetries: 5,
			},
			Export: KnowledgeGraphExportSettings{
				IncludeDomains: true, IncludeFeatures: true,
			},
			Query: KnowledgeGraphQuerySettings{
				TimeoutSeconds: 10, MaxResults: 20, MaxGraphDepth: 3, ShadowEnabled: true,
			},
			Gaps: KnowledgeGraphGapSettings{CreateProposal: true},
		},
		Schedule:  ScheduleSettings{Enabled: false, IntervalMinutes: 30, CommittedChangesOnly: true},
		Ownership: OwnershipSettings{Owners: []string{}, RequireApproval: true},
	}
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
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var profile Profile
	if err := decoder.Decode(&profile); err != nil {
		return Profile{}, fmt.Errorf("parse %s: %w", ProfileRelativePath, err)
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
		return fmt.Errorf("knowledge.root must be %s in the first release", DefaultKnowledgeRoot)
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
	if profile.OpenWiki.TimeoutMinutes < 5 || profile.OpenWiki.TimeoutMinutes > 120 {
		return fmt.Errorf("openWiki.timeoutMinutes must be between 5 and 120")
	}
	if profile.Schedule.IntervalMinutes < 1 || profile.Schedule.IntervalMinutes > 10080 {
		return fmt.Errorf("schedule.intervalMinutes must be between 1 and 10080")
	}
	if !profile.Schedule.CommittedChangesOnly {
		return fmt.Errorf("schedule.committedChangesOnly must be true in the first release")
	}
	if profile.OpenWiki.Enabled && strings.TrimSpace(profile.OpenWiki.Version) == "" {
		return fmt.Errorf("openWiki.version is required when OpenWiki is enabled")
	}
	if err := validateCodeGraphProvider(profile.CodeGraph.Provider); err != nil {
		return err
	}
	if profile.CodeGraph.ImpactDepth < 0 || profile.CodeGraph.ImpactDepth > 5 {
		return fmt.Errorf("codeGraph.impactDepth must be between 0 and 5")
	}
	if profile.KnowledgeGraph.Enabled {
		if profile.KnowledgeGraph.Provider != TestedKnowledgeGraphProvider {
			return fmt.Errorf("knowledgeGraph.provider must be %s in the PGLite release", TestedKnowledgeGraphProvider)
		}
		if profile.KnowledgeGraph.Version != TestedGBrainVersion {
			return fmt.Errorf("knowledgeGraph.version must be the tested GBrain version %s", TestedGBrainVersion)
		}
		if profile.KnowledgeGraph.Brain == "" {
			return fmt.Errorf("knowledgeGraph.brain is required")
		}
		if profile.KnowledgeGraph.SourceID == "" {
			return fmt.Errorf("knowledgeGraph.sourceId is required")
		}
		if profile.KnowledgeGraph.Engine != "pglite" {
			return fmt.Errorf("knowledgeGraph.engine must be pglite in the local release")
		}
		if profile.KnowledgeGraph.Transport != "stdio" {
			return fmt.Errorf("knowledgeGraph.transport must be stdio in the local release")
		}
		if !profile.KnowledgeGraph.Sync.CommittedChangesOnly {
			return fmt.Errorf("knowledgeGraph.sync.committedChangesOnly must be true")
		}
		if profile.KnowledgeGraph.Sync.RetryMinutes < 1 || profile.KnowledgeGraph.Sync.RetryMinutes > 10080 {
			return fmt.Errorf("knowledgeGraph.sync.retryMinutes must be between 1 and 10080")
		}
		if profile.KnowledgeGraph.Sync.MaxRetries < 0 || profile.KnowledgeGraph.Sync.MaxRetries > 100 {
			return fmt.Errorf("knowledgeGraph.sync.maxRetries must be between 0 and 100")
		}
		if profile.KnowledgeGraph.Query.TimeoutSeconds < 1 || profile.KnowledgeGraph.Query.TimeoutSeconds > 300 {
			return fmt.Errorf("knowledgeGraph.query.timeoutSeconds must be between 1 and 300")
		}
		if profile.KnowledgeGraph.Query.MaxResults < 1 || profile.KnowledgeGraph.Query.MaxResults > 500 {
			return fmt.Errorf("knowledgeGraph.query.maxResults must be between 1 and 500")
		}
		if profile.KnowledgeGraph.Query.MaxGraphDepth < 1 || profile.KnowledgeGraph.Query.MaxGraphDepth > 10 {
			return fmt.Errorf("knowledgeGraph.query.maxGraphDepth must be between 1 and 10")
		}
		if profile.KnowledgeGraph.Synthesis.Automatic && !profile.KnowledgeGraph.Synthesis.Enabled {
			return fmt.Errorf("knowledgeGraph.synthesis.automatic requires synthesis.enabled")
		}
	}
	if len(profile.Scan.Rules) > 500 {
		return fmt.Errorf("scan.rules exceeds the 500 rule limit")
	}
	for index, rule := range profile.Scan.Rules {
		if rule.Action != "include" && rule.Action != "exclude" {
			return fmt.Errorf("scan.rules[%d].action must be include or exclude", index)
		}
		if err := validateRelativePattern(rule.Pattern); err != nil {
			return fmt.Errorf("scan.rules[%d].pattern: %w", index, err)
		}
	}
	if len(profile.Instructions.Additional) > 20000 {
		return fmt.Errorf("instructions.additional exceeds 20000 characters")
	}
	return nil
}

func normalizeProfile(profile *Profile) {
	profile.Knowledge.Root = normalizeRelativePath(profile.Knowledge.Root)
	profile.Knowledge.Language = strings.TrimSpace(profile.Knowledge.Language)
	profile.Knowledge.UpdateMode = strings.ToLower(strings.TrimSpace(profile.Knowledge.UpdateMode))
	profile.Knowledge.DefaultBranch = strings.TrimSpace(profile.Knowledge.DefaultBranch)
	profile.Discovery.Strategy = strings.TrimSpace(profile.Discovery.Strategy)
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
	profile.Instructions.RequiredTopics = uniqueSorted(profile.Instructions.RequiredTopics)
	profile.Instructions.Additional = strings.TrimSpace(profile.Instructions.Additional)
	profile.CodeGraph.Provider = strings.ToLower(strings.TrimSpace(profile.CodeGraph.Provider))
	profile.OpenWiki.Version = strings.TrimPrefix(strings.TrimSpace(profile.OpenWiki.Version), "v")
	if profile.OpenWiki.TimeoutMinutes <= 0 {
		profile.OpenWiki.TimeoutMinutes = DefaultOpenWikiTimeoutMinutes
	}
	profile.KnowledgeGraph.Provider = strings.ToLower(strings.TrimSpace(profile.KnowledgeGraph.Provider))
	profile.KnowledgeGraph.Version = strings.TrimPrefix(strings.TrimSpace(profile.KnowledgeGraph.Version), "v")
	profile.KnowledgeGraph.Brain = strings.TrimSpace(profile.KnowledgeGraph.Brain)
	profile.KnowledgeGraph.SourceID = strings.TrimSpace(profile.KnowledgeGraph.SourceID)
	profile.KnowledgeGraph.Engine = strings.ToLower(strings.TrimSpace(profile.KnowledgeGraph.Engine))
	profile.KnowledgeGraph.Transport = strings.ToLower(strings.TrimSpace(profile.KnowledgeGraph.Transport))
	profile.Ownership.Owners = uniqueSorted(profile.Ownership.Owners)
	if profile.Ownership.Owners == nil {
		profile.Ownership.Owners = []string{}
	}
}

var scanExtensionPattern = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

func validateCodeGraphProvider(value string) error {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" || normalized == CodeGraphProviderCodeGraph || normalized == CodeGraphProviderGraphify {
		return nil
	}
	parts := strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ',' || r == '/' || r == '|' || r == ';' || unicode.IsSpace(r)
	})
	hasCodeGraph, hasGraphify := false, false
	for _, part := range parts {
		switch part {
		case CodeGraphProviderCodeGraph:
			hasCodeGraph = true
		case CodeGraphProviderGraphify:
			hasGraphify = true
		}
	}
	if hasCodeGraph && hasGraphify {
		return fmt.Errorf("同一项目只能选一种结构能力：CodeGraph 或 Graphify（codeGraph.provider）")
	}
	return fmt.Errorf("codeGraph.provider must be codegraph or graphify")
}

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
	var warnings []string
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
