package knowledgesync

import (
	"context"
	"encoding/json"
	"path"
	"sort"
	"strings"
	"time"
)

type RepositoryInventory struct {
	Revision       string          `json:"revision"`
	Branch         string          `json:"branch"`
	TrackedFiles   int             `json:"trackedFiles"`
	Files          []InventoryFile `json:"files"`
	DirectoryStats []DirectoryStat `json:"directoryStats"`
	Manifests      []string        `json:"manifests"`
	Readmes        []string        `json:"readmes"`
	ExistingKB     []string        `json:"existingKnowledge"`
	Extensions     map[string]int  `json:"extensions"`
	CodeGraph      string          `json:"codeGraphSummary,omitempty"`
	Truncated      bool            `json:"truncated"`
}

type InventoryFile struct {
	Path     string `json:"path"`
	Category string `json:"category"`
	Size     int64  `json:"size,omitempty"`
}

type DirectoryStat struct {
	Path       string         `json:"path"`
	FileCount  int            `json:"fileCount"`
	Extensions map[string]int `json:"extensions"`
}

type ScanPolicyProposal struct {
	Revision       string              `json:"revision"`
	Rules          []ScanRule          `json:"rules"`
	RequiredTopics []string            `json:"requiredTopics"`
	Uncertain      []UncertainPath     `json:"uncertain"`
	Warnings       []string            `json:"warnings"`
	AIRefined      bool                `json:"aiRefined"`
	Inventory      RepositoryInventory `json:"inventory"`
}

type UncertainPath struct {
	Path       string  `json:"path"`
	Reason     string  `json:"reason"`
	Confidence float64 `json:"confidence"`
}

type DiscoveryClient interface {
	ProposeScanPolicy(ctx context.Context, inventory RepositoryInventory) ([]byte, error)
}

// InventoryFileSafetyCap bounds how many committed files are parsed into the
// inventory. It protects memory on very large repositories and is deliberately
// independent from scan.limits.maxFilesPerRun, which bounds the final manifest
// after include/exclude rules (see LimitManifest) so generated bulk can never
// crowd out source directories by alphabetical order.
const InventoryFileSafetyCap = 200000

func BuildInventory(ctx context.Context, projectRoot string, runner GitRunner, codeGraph CodeGraphClient, scan ScanSettings) (RepositoryInventory, error) {
	limits := scan.Limits
	if limits.MaxFileSizeKB <= 0 {
		limits.MaxFileSizeKB = DefaultProfile().Scan.Limits.MaxFileSizeKB
	}
	allowedExtensions := normalizeExtensions(scan.Extensions)
	state, err := ReadGitState(ctx, runner, projectRoot)
	if err != nil {
		return RepositoryInventory{}, err
	}
	files, err := ListCommittedFiles(ctx, runner, projectRoot, state.Head, InventoryFileSafetyCap+1)
	if err != nil {
		return RepositoryInventory{}, err
	}
	inventory := RepositoryInventory{
		Revision: state.Head, Branch: state.Branch, Extensions: map[string]int{},
		Files: []InventoryFile{}, DirectoryStats: []DirectoryStat{}, Manifests: []string{},
		Readmes: []string{}, ExistingKB: []string{},
	}
	if len(files) > InventoryFileSafetyCap {
		inventory.Truncated = true
		files = files[:InventoryFileSafetyCap]
	}
	inventory.TrackedFiles = len(files)
	directories := map[string]*DirectoryStat{}
	for _, committedFile := range files {
		relative := committedFile.Path
		if IsHardExcluded(relative) {
			continue
		}
		size := committedFile.Size
		if size > int64(limits.MaxFileSizeKB)*1024 {
			continue
		}
		ext := strings.ToLower(path.Ext(relative))
		base := strings.ToLower(path.Base(relative))
		if isManifest(base, ext) {
			inventory.Manifests = append(inventory.Manifests, relative)
		}
		if isReadmePath(base, ext) {
			inventory.Readmes = append(inventory.Readmes, relative)
		}
		if strings.HasPrefix(strings.ToLower(relative), "knowledgebase/") {
			inventory.ExistingKB = append(inventory.ExistingKB, relative)
		}
		if !inventoryCandidateAllowed(relative, base, ext, allowedExtensions) {
			continue
		}
		category := inventoryCategory(relative)
		inventory.Files = append(inventory.Files, InventoryFile{Path: relative, Category: category, Size: size})
		inventory.Extensions[ext]++
		dir := path.Dir(relative)
		if dir == "." {
			dir = ""
		}
		stat := directories[dir]
		if stat == nil {
			stat = &DirectoryStat{Path: dir, Extensions: map[string]int{}}
			directories[dir] = stat
		}
		stat.FileCount++
		stat.Extensions[ext]++
	}
	for _, stat := range directories {
		inventory.DirectoryStats = append(inventory.DirectoryStats, *stat)
	}
	sort.Slice(inventory.Files, func(i, j int) bool { return inventory.Files[i].Path < inventory.Files[j].Path })
	sort.Slice(inventory.DirectoryStats, func(i, j int) bool { return inventory.DirectoryStats[i].Path < inventory.DirectoryStats[j].Path })
	sort.Strings(inventory.Manifests)
	sort.Strings(inventory.Readmes)
	sort.Strings(inventory.ExistingKB)
	if codeGraph != nil {
		if summary, err := codeGraph.Summary(projectRoot); err == nil {
			inventory.CodeGraph = boundedText(summary, 12000)
		}
	}
	return inventory, nil
}

func DiscoverPolicy(ctx context.Context, projectRoot string, runner GitRunner, client DiscoveryClient, codeGraph CodeGraphClient) (ScanPolicyProposal, error) {
	profile := DefaultProfile()
	profile.Scan.Extensions = append([]string(nil), DefaultPolicyDiscoveryExtensions...)
	inventory, err := BuildInventory(ctx, projectRoot, runner, codeGraph, profile.Scan)
	if err != nil {
		return ScanPolicyProposal{}, err
	}
	fallback := deterministicPolicy(inventory)
	fallback.Inventory = inventory
	if client == nil {
		fallback.Warnings = append(fallback.Warnings, "AI refinement was skipped; deterministic repository discovery was used.")
		return fallback, nil
	}
	data, err := client.ProposeScanPolicy(ctx, inventory)
	if err != nil {
		fallback.Warnings = append(fallback.Warnings, "AI refinement failed: "+boundedText(err.Error(), 500))
		return fallback, nil
	}
	var proposal ScanPolicyProposal
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proposal); err != nil {
		fallback.Warnings = append(fallback.Warnings, "AI refinement returned invalid JSON; deterministic discovery was used.")
		return fallback, nil
	}
	proposal.Revision = inventory.Revision
	proposal.Inventory = inventory
	proposal.AIRefined = true
	proposal.RequiredTopics = uniqueSorted(proposal.RequiredTopics)
	for index := range proposal.Rules {
		proposal.Rules[index].Pattern = normalizeRelativePath(proposal.Rules[index].Pattern)
	}
	testProfile := DefaultProfile()
	testProfile.Scan.Rules = proposal.Rules
	if err := ValidateProfile(testProfile); err != nil {
		fallback.Warnings = append(fallback.Warnings, "AI refinement violated scan-policy safety rules: "+err.Error())
		return fallback, nil
	}
	mergedRules, mergeWarnings := mergeDiscoveryRules(fallback.Rules, proposal.Rules, inventory)
	proposal.Rules = mergedRules
	proposal.Warnings = append(proposal.Warnings, mergeWarnings...)
	proposal.Warnings = append(proposal.Warnings, uncoveredPolicyWarnings(proposal.Rules, inventory)...)
	return proposal, nil
}

func mergeDiscoveryRules(baseline []ScanRule, refined []ScanRule, inventory RepositoryInventory) ([]ScanRule, []string) {
	var warnings []string
	acceptedRefinements := make([]ScanRule, 0, len(refined))
	for _, rule := range refined {
		if rule.Action == "include" && (includeMatchesThirdParty(rule.Pattern, inventory.Files) || includeCrossesMixedRoots(rule.Pattern, inventory)) {
			warnings = append(warnings, "AI refinement included third-party files or crossed ownership/module boundaries; that include was discarded and safe module rules were retained.")
			continue
		}
		acceptedRefinements = append(acceptedRefinements, rule)
	}

	merged := make([]ScanRule, 0, len(acceptedRefinements)+len(baseline))
	seen := map[string]bool{}
	appendRule := func(rule ScanRule) {
		key := rule.Action + "\x00" + rule.Pattern
		if seen[key] {
			return
		}
		seen[key] = true
		merged = append(merged, rule)
	}
	for _, rule := range acceptedRefinements {
		appendRule(rule)
	}
	for _, rule := range baseline {
		if rule.Action == "exclude" {
			appendRule(rule)
		}
	}
	for _, rule := range baseline {
		if rule.Action != "include" {
			continue
		}
		candidates := matchingPolicyCandidates(rule.Pattern, inventory.Files)
		if len(candidates) == 0 || aiDecidedAllCandidates(candidates, acceptedRefinements) {
			continue
		}
		appendRule(rule)
	}
	return merged, uniqueSorted(warnings)
}

func deterministicPolicy(inventory RepositoryInventory) ScanPolicyProposal {
	rules := defaultPolicyExclusions(inventory)
	includeRules := map[string]ScanRule{}
	moduleRoots := policyModuleRoots(inventory.Manifests)
	for _, file := range inventory.Files {
		relative := normalizeRelativePath(file.Path)
		if relative == "" || file.Category == "knowledge" || isDefaultPolicyExcluded(relative) {
			continue
		}
		category := file.Category
		if category == "generated_dependency" || category == "code_config" {
			continue
		}
		pattern := relative
		priority := "high"
		reason := "Project-owned documentation or manifest."
		switch category {
		case "manifest":
			reason = "Recognized project manifest or contract."
		case "docs_contract":
			pattern = documentationRulePattern(relative)
			reason = "Project-owned documentation or API contract."
		case "code", "tests":
			root := policyRootForPath(relative, moduleRoots)
			if root != "" {
				pattern = root + "/**"
			}
			if category == "tests" {
				priority = "low"
			} else {
				priority = "normal"
			}
			reason = "Project-owned source and behavior evidence."
		default:
			continue
		}
		rule := ScanRule{Pattern: pattern, Action: "include", Category: category, Priority: priority, Reason: reason, Confidence: 0.9}
		key := rule.Action + "\x00" + rule.Pattern
		if existing, ok := includeRules[key]; !ok || RankScanPriority(rule.Priority) > RankScanPriority(existing.Priority) {
			includeRules[key] = rule
		}
	}
	rules = append(rules, orderedPolicyRules(includeRules)...)
	return ScanPolicyProposal{
		Revision:       inventory.Revision,
		Rules:          rules,
		RequiredTopics: DefaultProfile().Instructions.RequiredTopics,
		Uncertain:      []UncertainPath{},
		Warnings:       []string{},
	}
}

func inventoryCandidateAllowed(relative, base, extension string, allowedExtensions []string) bool {
	if !ExtensionAllowed(allowedExtensions, extension) || isLikelyBinaryPath(relative) {
		return false
	}
	if isManifest(base, extension) || isContractOrDoc(relative) {
		return true
	}
	switch extension {
	case ".json", ".asmdef", ".csproj", ".sln", ".mod", ".toml", ".xml", ".gradle":
		// These extensions are admitted only for recognized manifests or
		// contracts; unrelated project data files are not scan candidates.
		return false
	default:
		return true
	}
}

func isReadmePath(base, extension string) bool {
	if !strings.HasPrefix(strings.ToLower(base), "readme") {
		return false
	}
	switch strings.ToLower(extension) {
	case ".md", ".mdx", ".rst", ".adoc":
		return true
	default:
		return false
	}
}

func policyModuleRoots(manifests []string) []string {
	seen := map[string]bool{}
	var roots []string
	for _, manifest := range manifests {
		root := normalizeRelativePath(path.Dir(manifest))
		if root == "" || root == "." || isThirdPartyPath(root) || seen[root] {
			continue
		}
		seen[root] = true
		roots = append(roots, root)
	}
	sort.Slice(roots, func(i, j int) bool {
		if len(roots[i]) != len(roots[j]) {
			return len(roots[i]) > len(roots[j])
		}
		return roots[i] < roots[j]
	})
	return roots
}

func policyRootForPath(relative string, moduleRoots []string) string {
	relative = normalizeRelativePath(relative)
	for _, moduleRoot := range moduleRoots {
		if relative == moduleRoot {
			return moduleRoot
		}
		if !strings.HasPrefix(relative, moduleRoot+"/") {
			continue
		}
		remainder := strings.TrimPrefix(relative, moduleRoot+"/")
		firstChild := strings.SplitN(remainder, "/", 2)[0]
		if strings.Contains(remainder, "/") && path.Ext(firstChild) == "" {
			return path.Join(moduleRoot, firstChild)
		}
		return moduleRoot
	}

	segments := strings.Split(relative, "/")
	if len(segments) < 2 {
		return ""
	}
	if strings.EqualFold(segments[0], "Assets") {
		if path.Dir(relative) == "Assets" {
			return ""
		}
		return path.Join(segments[0], segments[1])
	}
	return segments[0]
}

func documentationRulePattern(relative string) string {
	directory := path.Dir(relative)
	if directory == "." {
		return relative
	}
	return path.Join(directory, "**"+path.Ext(relative))
}

func defaultPolicyExclusions(inventory RepositoryInventory) []ScanRule {
	patterns := map[string]bool{}
	for _, pattern := range []string{
		"ThirdParty/**", "**/ThirdParty/**", "thirdparty/**", "**/thirdparty/**",
		"third_party/**", "**/third_party/**", "third-party/**", "**/third-party/**",
		"gen/**", "**/gen/**", "generated/**", "**/generated/**",
		"*.generated.*", "**/*.generated.*", "*.meta", "**/*.meta",
		"*.lock", "**/*.lock", "package-lock.json", "**/package-lock.json",
	} {
		patterns[pattern] = true
	}
	for _, file := range inventory.Files {
		if pattern := defaultExclusionPatternForPath(file.Path); pattern != "" {
			patterns[pattern] = true
		}
	}
	keys := sortedMapKeys(patterns)
	rules := make([]ScanRule, 0, len(keys))
	for _, pattern := range keys {
		rules = append(rules, ScanRule{
			Pattern: pattern, Action: "exclude", Category: "default_exclusion", Priority: "high",
			Reason:     "Third-party, generated, lock, or Unity metadata files are outside the default knowledge scope.",
			Confidence: 0.98,
		})
	}
	return rules
}

func defaultExclusionPatternForPath(relative string) string {
	relative = normalizeRelativePath(relative)
	segments := strings.Split(relative, "/")
	for index, segment := range segments {
		switch strings.ToLower(segment) {
		case "thirdparty", "third_party", "third-party", "gen", "generated":
			return path.Join(append(segments[:index+1], "**")...)
		}
	}
	base := strings.ToLower(path.Base(relative))
	if strings.Contains(base, ".generated.") || strings.HasSuffix(base, ".lock") || base == "package-lock.json" {
		return relative
	}
	return ""
}

func isDefaultPolicyExcluded(relative string) bool {
	return isThirdPartyPath(relative) || isGeneratedPolicyPath(relative)
}

func isThirdPartyPath(relative string) bool {
	for _, segment := range strings.Split(strings.ToLower(normalizeRelativePath(relative)), "/") {
		switch segment {
		case "thirdparty", "third_party", "third-party":
			return true
		}
	}
	return false
}

func isGeneratedPolicyPath(relative string) bool {
	for _, segment := range strings.Split(strings.ToLower(normalizeRelativePath(relative)), "/") {
		if segment == "gen" || segment == "generated" {
			return true
		}
	}
	return isGeneratedOrDependency(strings.ToLower(relative))
}

func orderedPolicyRules(rules map[string]ScanRule) []ScanRule {
	keys := sortedMapKeys(rules)
	ordered := make([]ScanRule, 0, len(keys))
	for _, key := range keys {
		ordered = append(ordered, rules[key])
	}
	return ordered
}

func matchingPolicyCandidates(pattern string, files []InventoryFile) []string {
	var paths []string
	for _, file := range files {
		if file.Category == "knowledge" || isDefaultPolicyExcluded(file.Path) {
			continue
		}
		if matchScanPattern(pattern, file.Path) {
			paths = append(paths, file.Path)
		}
	}
	return paths
}

func aiDecidedAllCandidates(candidates []string, rules []ScanRule) bool {
	for _, candidate := range candidates {
		decided := false
		for _, rule := range rules {
			if matchScanPattern(rule.Pattern, candidate) {
				decided = true
				break
			}
		}
		if !decided {
			return false
		}
	}
	return true
}

func includeCrossesMixedRoots(pattern string, inventory RepositoryInventory) bool {
	assetChildren := map[string]bool{}
	matchedModules := map[string]bool{}
	firstParty, thirdParty := false, false
	moduleRoots := policyModuleRoots(inventory.Manifests)
	for _, file := range inventory.Files {
		relative := normalizeRelativePath(file.Path)
		if file.Category == "knowledge" || !matchScanPattern(pattern, relative) {
			continue
		}
		segments := strings.Split(relative, "/")
		if len(segments) > 1 && strings.EqualFold(segments[0], "Assets") {
			assetChildren[segments[1]] = true
		}
		if isThirdPartyPath(relative) {
			thirdParty = true
		} else if !isGeneratedPolicyPath(relative) {
			firstParty = true
		}
		for _, moduleRoot := range moduleRoots {
			if relative == moduleRoot || strings.HasPrefix(relative, moduleRoot+"/") {
				matchedModules[moduleRoot] = true
				break
			}
		}
	}
	if firstParty && thirdParty {
		return true
	}
	if strings.EqualFold(strings.TrimSuffix(pattern, "/**"), "Assets") && len(assetChildren) > 1 {
		return true
	}
	return len(matchedModules) > 1
}

func includeMatchesThirdParty(pattern string, files []InventoryFile) bool {
	for _, file := range files {
		if isThirdPartyPath(file.Path) && matchScanPattern(pattern, file.Path) {
			return true
		}
	}
	return false
}

func uncoveredPolicyWarnings(rules []ScanRule, inventory RepositoryInventory) []string {
	total := map[string]int{}
	selected := map[string]int{}
	for _, file := range inventory.Files {
		if file.Category == "knowledge" || isDefaultPolicyExcluded(file.Path) {
			continue
		}
		label := ""
		switch file.Category {
		case "code", "tests":
			label = "project source and tests"
		case "docs_contract":
			label = "project documentation and contracts"
		case "manifest":
			label = "recognized project manifests"
		}
		if label == "" {
			continue
		}
		total[label]++
		included, excluded := false, false
		for _, rule := range rules {
			if !matchScanPattern(rule.Pattern, file.Path) {
				continue
			}
			if rule.Action == "exclude" {
				excluded = true
			} else {
				included = true
			}
		}
		if included && !excluded {
			selected[label]++
		}
	}
	var warnings []string
	for _, label := range sortedMapKeys(total) {
		if total[label] > 0 && selected[label] == 0 {
			warnings = append(warnings, "Tracked "+label+" are available but none are included by the refined scan policy.")
		}
	}
	return warnings
}

func ProfileFromDiscovery(proposal ScanPolicyProposal, reviewer string) Profile {
	profile := DefaultProfile()
	profile.Scan.Extensions = append([]string(nil), DefaultPolicyDiscoveryExtensions...)
	profile.Discovery.GeneratedFromRevision = proposal.Revision
	profile.Discovery.GeneratedAt = time.Now().Format(time.RFC3339)
	profile.Discovery.Reviewed = strings.TrimSpace(reviewer) != ""
	profile.Discovery.ReviewedBy = strings.TrimSpace(reviewer)
	profile.Scan.Rules = append([]ScanRule(nil), proposal.Rules...)
	if len(proposal.RequiredTopics) > 0 {
		profile.Instructions.RequiredTopics = proposal.RequiredTopics
	}
	return profile
}

func inventoryCategory(relative string) string {
	lower := strings.ToLower(relative)
	if strings.HasPrefix(lower, "knowledgebase/") {
		return "knowledge"
	}
	if isThirdPartyPath(lower) || isGeneratedPolicyPath(lower) {
		return "generated_dependency"
	}
	if isManifest(path.Base(lower), path.Ext(lower)) {
		return "manifest"
	}
	if isContractOrDoc(lower) {
		return "docs_contract"
	}
	if isTestPath(lower) {
		return "tests"
	}
	return "code"
}

func isManifest(base, ext string) bool {
	base = strings.ToLower(base)
	ext = strings.ToLower(ext)
	switch base {
	case "go.mod", "package.json", "pyproject.toml", "pom.xml", "cargo.toml", "build.gradle", "settings.gradle":
		return true
	}
	return ext == ".csproj" || ext == ".sln" || ext == ".asmdef"
}

func isLikelyBinaryPath(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp", ".tiff",
		".pdf", ".zip", ".gz", ".tgz", ".7z", ".rar", ".tar",
		".exe", ".dll", ".so", ".dylib", ".class", ".jar", ".war",
		".mp3", ".wav", ".ogg", ".mp4", ".mov", ".avi", ".mkv",
		".woff", ".woff2", ".ttf", ".otf", ".bin":
		return true
	default:
		return false
	}
}

func sortedMapKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		if key != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func boundedText(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "…"
}
