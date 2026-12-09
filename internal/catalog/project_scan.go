package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type projectScanContext struct {
	projectToken string
	projectRoot  string
	manifest     map[string]string
	owned        map[string]bool
	history      previousTemplateHistory
}

func ScanProjectConfigSet(projectRoot string, library TemplateLibrary) ([]ProjectCopy, error) {
	return scanProjectConfigSetForProject("project", projectRoot, library)
}

func scanProjectConfigSetForProject(projectToken string, projectRoot string, library TemplateLibrary) ([]ProjectCopy, error) {
	if projectRoot == "" {
		return nil, fmt.Errorf("project root is empty")
	}
	stat, err := os.Stat(projectRoot)
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() {
		return nil, fmt.Errorf("project root %s is not a directory", projectRoot)
	}

	ctx := projectScanContext{
		projectToken: projectToken,
		projectRoot:  projectRoot,
		manifest:     projectTemplateSyncFiles(projectRoot),
		owned:        projectOwnedPaths(projectRoot),
		history:      cachedPreviousTemplateHistory(),
	}

	var copies []ProjectCopy
	copies = append(copies, scanAgentCopies(ctx, library.Agents)...)
	copies = append(copies, scanProjectRootRuleCopies(ctx, library.Rules)...)
	copies = append(copies, scanMarkdownCopies(ctx, "rule", ".claude/rules", library.Rules)...)
	copies = append(copies, scanSkillCopies(ctx, publicSkillTemplates(library.Skills))...)
	copies = append(copies, scanWorkflowCopies(ctx, library.Workflows)...)

	sort.SliceStable(copies, func(left, right int) bool {
		if copies[left].Kind != copies[right].Kind {
			return copies[left].Kind < copies[right].Kind
		}
		return copies[left].Name < copies[right].Name
	})
	return copies, nil
}

func scanProjectRootRuleCopies(ctx projectScanContext, templates []TemplateItem) []ProjectCopy {
	projectPath := filepath.Join(ctx.projectRoot, "AGENTS.md")
	if stat, err := os.Stat(projectPath); err != nil || stat.IsDir() {
		return nil
	}

	copies := []ProjectCopy{}
	relPath := displayProjectPath(ctx.projectRoot, projectPath)
	projections := buildSingleFileProjections(relPath, projectPath)
	for _, template := range templates {
		if !isProjectRootTemplate(template) {
			continue
		}
		copies = append(copies, projectCopyFromScan(
			ctx,
			"rule",
			template.ID,
			relPath,
			[]string{projectPath},
			[]string{projectPath},
			projections,
			template,
			true,
		))
	}
	return copies
}

func scanSkillCopies(ctx projectScanContext, templates []TemplateItem) []ProjectCopy {
	claudeFiles := codexSkillFilesByID(filepath.Join(ctx.projectRoot, ".claude", "skills"))
	for id, path := range markdownFilesByID(filepath.Join(ctx.projectRoot, ".claude", "skills")) {
		if claudeFiles[id] == "" {
			claudeFiles[id] = path
		}
	}
	codexFiles := codexSkillFilesByID(filepath.Join(ctx.projectRoot, ".agents", "skills"))
	opencodeFiles := codexSkillFilesByID(filepath.Join(ctx.projectRoot, ".opencode", "skills"))

	ids := map[string]bool{}
	for id := range claudeFiles {
		ids[id] = true
	}
	for id := range codexFiles {
		if strings.HasPrefix(id, "wf-") {
			continue
		}
		ids[id] = true
	}
	for id := range opencodeFiles {
		if strings.HasPrefix(id, "wf-") {
			continue
		}
		ids[id] = true
	}

	templateByID := templateItemsByID(templates)
	candidates := make(map[string]projectCopyCandidate, len(ids))
	for _, id := range sortedKeys(ids) {
		template, ok := templateByID[id]
		claudePath := claudeFiles[id]
		codexPath := codexFiles[id]
		opencodePath := opencodeFiles[id]

		preferCodex := ok && templatePrefersAgentsSkillsPath(template) && codexPath != ""
		primaryPath := ""
		switch {
		case preferCodex:
			primaryPath = codexPath
		case claudePath != "":
			primaryPath = claudePath
		case codexPath != "":
			primaryPath = codexPath
		case opencodePath != "":
			primaryPath = opencodePath
		}
		if primaryPath == "" {
			continue
		}

		type clientSkill struct {
			client string
			path   string
		}
		ordered := []clientSkill{}
		if claudePath != "" {
			ordered = append(ordered, clientSkill{client: "claude", path: claudePath})
		}
		if codexPath != "" {
			ordered = append(ordered, clientSkill{client: "codex", path: codexPath})
		}
		if opencodePath != "" {
			ordered = append(ordered, clientSkill{client: "opencode", path: opencodePath})
		}

		primaryBytes, _ := os.ReadFile(primaryPath)
		primaryNormHash := normalizedTemplateSyncContentHash(primaryBytes)

		projections := make([]ProjectCopyProjection, 0, len(ordered))
		allFiles := []string{}
		seenFiles := map[string]bool{}
		for _, entry := range ordered {
			data, _ := os.ReadFile(entry.path)
			normHash := normalizedTemplateSyncContentHash(data)
			status := "synced"
			if normHash != primaryNormHash {
				status = "drifted"
			}
			projections = append(projections, ProjectCopyProjection{
				Client: entry.client,
				Path:   displayProjectPath(ctx.projectRoot, entry.path),
				Hash:   normHash,
				Status: status,
			})
			for _, f := range skillProjectionFiles(entry.path) {
				if !seenFiles[f] {
					seenFiles[f] = true
					allFiles = append(allFiles, f)
				}
			}
		}

		hashFiles := skillProjectionFiles(primaryPath)
		displayPath := displayProjectPath(ctx.projectRoot, primaryPath)
		copy := projectCopyFromScan(ctx, "skill", id, displayPath, hashFiles, allFiles, projections, template, ok)
		addProjectCopyCandidate(candidates, id, template, ok, copy)
	}
	return projectCopiesFromCandidates(candidates)
}

func skillProjectionFiles(skillPath string) []string {
	if strings.EqualFold(filepath.Base(skillPath), "SKILL.md") {
		return codexSkillProjectFiles(skillPath)
	}
	return []string{skillPath}
}

func templatePrefersAgentsSkillsPath(template TemplateItem) bool {
	for _, path := range templateFileCandidates(template) {
		slashed := strings.ToLower(filepath.ToSlash(path))
		if strings.Contains(slashed, "/.agents/skills/") || strings.HasPrefix(slashed, ".agents/skills/") {
			return true
		}
	}
	return false
}

func codexSkillFilesByID(root string) map[string]string {
	result := map[string]string{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		path := filepath.Join(root, id, "SKILL.md")
		if stat, err := os.Stat(path); err == nil && !stat.IsDir() {
			result[id] = path
		}
	}
	return result
}

func codexSkillProjectFiles(skillPath string) []string {
	root := filepath.Dir(skillPath)
	files := []string{}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	return files
}

func scanAgentCopies(ctx projectScanContext, templates []TemplateItem) []ProjectCopy {
	claudeFiles := markdownFilesByID(filepath.Join(ctx.projectRoot, ".claude", "agents"))
	codexFiles := filesByID(filepath.Join(ctx.projectRoot, ".codex", "agents"), ".toml")
	opencodeFiles := markdownFilesByID(filepath.Join(ctx.projectRoot, ".opencode", "agents"))
	ids := make(map[string]bool, len(claudeFiles)+len(codexFiles)+len(opencodeFiles))
	for id := range claudeFiles {
		ids[id] = true
	}
	for id := range codexFiles {
		ids[id] = true
	}
	for id := range opencodeFiles {
		ids[id] = true
	}

	templateByID := templateItemsByID(templates)
	candidates := make(map[string]projectCopyCandidate, len(ids))
	for _, id := range sortedKeys(ids) {
		paths := []string{}
		hashFiles := []string{}
		projections := []ProjectCopyProjection{}
		if path := claudeFiles[id]; path != "" {
			paths = append(paths, path)
			hashFiles = append(hashFiles, path)
			data, _ := os.ReadFile(path)
			projections = append(projections, ProjectCopyProjection{
				Client: "claude",
				Path:   displayProjectPath(ctx.projectRoot, path),
				Hash:   normalizedTemplateSyncContentHash(data),
				Status: "synced",
			})
		}
		if path := codexFiles[id]; path != "" {
			paths = append(paths, path)
			hashFiles = append(hashFiles, path)
			data, _ := os.ReadFile(path)
			projections = append(projections, ProjectCopyProjection{
				Client:  "codex",
				Path:    displayProjectPath(ctx.projectRoot, path),
				Hash:    normalizedTemplateSyncContentHash(data),
				Status:  "synced",
				Content: string(data),
			})
		}
		if path := opencodeFiles[id]; path != "" {
			paths = append(paths, path)
			if len(hashFiles) == 0 {
				hashFiles = append(hashFiles, path)
			}
			data, _ := os.ReadFile(path)
			projections = append(projections, ProjectCopyProjection{
				Client: "opencode",
				Path:   displayProjectPath(ctx.projectRoot, path),
				Hash:   normalizedTemplateSyncContentHash(data),
				Status: "synced",
			})
		}
		template, ok := templateByID[id]
		copy := projectCopyFromScan(ctx, "agent", id, displayProjectPath(ctx.projectRoot, paths[0]), hashFiles, paths, projections, template, ok)
		addProjectCopyCandidate(candidates, id, template, ok, copy)
	}
	return projectCopiesFromCandidates(candidates)
}

func scanMarkdownCopies(ctx projectScanContext, kind string, relativeDir string, templates []TemplateItem) []ProjectCopy {
	files := markdownFilesByID(filepath.Join(ctx.projectRoot, filepath.FromSlash(relativeDir)))
	templateByID := templateItemsByID(templates)
	candidates := make(map[string]projectCopyCandidate, len(files))
	for _, id := range sortedKeys(files) {
		projectPath := files[id]
		relPath := displayProjectPath(ctx.projectRoot, projectPath)
		projections := buildSingleFileProjections(relPath, projectPath)
		template, ok := templateByID[id]
		copy := projectCopyFromScan(ctx, kind, id, relPath, []string{projectPath}, []string{projectPath}, projections, template, ok)
		addProjectCopyCandidate(candidates, id, template, ok, copy)
	}
	return projectCopiesFromCandidates(candidates)
}

func scanWorkflowCopies(ctx projectScanContext, workflows []TemplateItem) []ProjectCopy {
	workflowFiles := markdownFilesByID(filepath.Join(ctx.projectRoot, ".claude", "workflows"))
	graphFiles := workflowGraphFilesByID(filepath.Join(ctx.projectRoot, ".claude", "workflows"))
	ids := make(map[string]bool, len(workflowFiles)+len(graphFiles))
	for id := range workflowFiles {
		ids[id] = true
	}
	for id := range graphFiles {
		ids[id] = true
	}
	templateByID := templateItemsByID(workflows)
	candidates := make(map[string]projectCopyCandidate, len(ids))
	for _, id := range sortedKeys(ids) {
		paths := []string{}
		displayPath := ""
		if path := workflowFiles[id]; path != "" {
			paths = append(paths, path)
			displayPath = displayProjectPath(ctx.projectRoot, path)
		}
		if path := graphFiles[id]; path != "" {
			paths = append(paths, path)
		}
		if displayPath == "" {
			displayPath = displayProjectPath(ctx.projectRoot, graphFiles[id])
		}
		template, ok := templateByID[id]
		copy := projectCopyFromScan(ctx, "workflow", id, displayPath, paths, paths, nil, template, ok)
		addProjectCopyCandidate(candidates, id, template, ok, copy)
	}
	return projectCopiesFromCandidates(candidates)
}

func buildSingleFileProjections(relPath string, absPath string) []ProjectCopyProjection {
	data, _ := os.ReadFile(absPath)
	return []ProjectCopyProjection{{
		Client: clientForProjectRelativePath(relPath),
		Path:   relPath,
		Hash:   normalizedTemplateSyncContentHash(data),
		Status: "synced",
	}}
}

type projectCopyCandidate struct {
	copy ProjectCopy
	rank int
}

func addProjectCopyCandidate(candidates map[string]projectCopyCandidate, id string, template TemplateItem, hasTemplate bool, copy ProjectCopy) {
	key := copy.Kind + ":detached:" + id
	if hasTemplate {
		key = copy.Kind + ":template:" + template.ID
	}
	candidate := projectCopyCandidate{
		copy: copy,
		rank: projectCopyCandidateRank(id, template, hasTemplate),
	}
	if existing, ok := candidates[key]; !ok || candidate.rank < existing.rank {
		candidates[key] = candidate
	}
}

func projectCopiesFromCandidates(candidates map[string]projectCopyCandidate) []ProjectCopy {
	copies := make([]ProjectCopy, 0, len(candidates))
	for _, candidate := range candidates {
		copies = append(copies, candidate.copy)
	}
	return copies
}

func projectCopyCandidateRank(id string, template TemplateItem, hasTemplate bool) int {
	if !hasTemplate {
		return 3
	}
	if templateItemHasFileStem(template, id) {
		return 0
	}
	if id == template.ID {
		return 1
	}
	return 2
}

func templateItemHasFileStem(item TemplateItem, id string) bool {
	for _, path := range templateFileCandidates(item) {
		base := filepath.Base(filepath.FromSlash(path))
		if ext := filepath.Ext(base); ext != "" {
			base = strings.TrimSuffix(base, ext)
		}
		if base == id {
			return true
		}
	}
	return false
}

func projectCopyFromScan(
	ctx projectScanContext,
	kind string,
	id string,
	displayPath string,
	hashFiles []string,
	allFiles []string,
	projections []ProjectCopyProjection,
	template TemplateItem,
	hasTemplate bool,
) ProjectCopy {
	content := readProjectCopyContent(hashFiles)
	if content == "" {
		content = readProjectCopyContent(allFiles)
	}
	copy := ProjectCopy{
		ID:           fmt.Sprintf("proj_%s_%s_%s", kind, ctx.projectToken, strings.ReplaceAll(slugify(id), "-", "_")),
		Kind:         kind,
		Name:         id,
		LocalVersion: 1,
		SyncMode:     "manual",
		Status:       "detached",
		Path:         displayPath,
		Diff:         "Project file has no matching Template Library item.",
		Content:      content,
		Summary:      extractCopySummary(kind, content),
		SourcePaths:  displayProjectPaths(allFiles),
		Projections:  projections,
	}

	explicitlyOwned := isCopyExplicitlyOwned(ctx.owned, displayPath, projections)

	if !hasTemplate || explicitlyOwned {
		copy.Ownership, copy.RetiredReason = classifyDetachedOwnership(explicitlyOwned, displayPath, projections)
		if copy.Ownership == OwnershipRetiredTemplate {
			copy.Diff = copy.RetiredReason
		} else if copy.Ownership == OwnershipUntracked {
			copy.Diff = "External or unmanaged client configuration; adopt it as project-owned or remove it."
		}
		copy.Issues = lintProjectCopy(ctx.projectRoot, copy)
		return copy
	}

	if template.Name != "" {
		copy.Name = template.Name
	}
	if copy.Summary == "" && template.Summary != "" {
		copy.Summary = template.Summary
	}

	templateHash := templateContentHash(template)
	projectHash := filesContentHash(hashFiles)
	copy.Ownership = OwnershipNexusManaged
	copy.Origin = &Origin{
		TemplateID:  template.ID,
		BaseVersion: template.Version,
		BaseHash:    templateHash,
	}

	templatePrimary := ""
	if tplBytes, err := templatePrimaryContent(template); err == nil {
		templatePrimary = string(tplBytes)
		copy.TemplateContent = templatePrimary
	}

	if templateHash != "" && projectHash == templateHash {
		copy.Status = "synced"
		copy.Diff = "Project file matches Template Library content hash."
		copy.Issues = lintProjectCopy(ctx.projectRoot, copy)
		return copy
	}

	// Check normalized newline match when primary content is single-file text.
	if len(hashFiles) == 1 && templatePrimary != "" &&
		normalizedTemplateSyncContentHash([]byte(content)) == normalizedTemplateSyncContentHash([]byte(templatePrimary)) {
		copy.Status = "synced"
		copy.Diff = "Project file matches Template Library content (ignoring LF/CRLF line endings)."
		copy.Issues = lintProjectCopy(ctx.projectRoot, copy)
		return copy
	}

	copy.UnifiedDiff = computeUnifiedDiff("project/"+displayPath, "nexus/"+template.ID, content, templatePrimary)

	primaryRel := normalizeProjectRelativePath(displayPath)
	projectFileNorm := normalizedTemplateSyncContentHash([]byte(content))
	templateFileNorm := normalizedTemplateSyncContentHash([]byte(templatePrimary))
	if baseHash, managed := ctx.manifest[primaryRel]; managed && baseHash != "" {
		projectRawHash := hashTemplateSyncContent([]byte(content))
		templateRawHash := hashTemplateSyncContent([]byte(templatePrimary))
		switch {
		case projectRawHash == baseHash && templateRawHash != baseHash:
			copy.Status = "template_updated"
			copy.Diff = "Nexus template has updates available since the last sync."
		case projectRawHash != baseHash && templateRawHash != baseHash:
			copy.Status = "diverged"
			copy.Diff = "Both Nexus template and project copy changed since the last sync."
		default:
			copy.Status = "project_modified"
			copy.Diff = fmt.Sprintf("Project file differs from template. Manual sync should show a diff before overwriting.\nprojectHash: %s\ntemplateHash: %s", projectHash, templateHash)
		}
	} else if legacyNorm, ok := ctx.history.NormalizedFiles[primaryRel]; ok &&
		projectFileNorm == legacyNorm && templateFileNorm != legacyNorm {
		copy.Status = "template_updated"
		copy.Diff = "Nexus template has updates available compared to the previous Nexus baseline."
	} else {
		copy.Status = "project_modified"
		copy.Diff = fmt.Sprintf("Project file differs from template. Manual sync should show a diff before overwriting.\nprojectHash: %s\ntemplateHash: %s", projectHash, templateHash)
	}

	copy.Issues = lintProjectCopy(ctx.projectRoot, copy)
	return copy
}

func isCopyExplicitlyOwned(owned map[string]bool, displayPath string, projections []ProjectCopyProjection) bool {
	if len(owned) == 0 {
		return false
	}
	if owned[normalizeProjectRelativePath(displayPath)] {
		return true
	}
	for _, p := range projections {
		if owned[normalizeProjectRelativePath(p.Path)] {
			return true
		}
	}
	return false
}

func classifyDetachedOwnership(explicitlyOwned bool, displayPath string, projections []ProjectCopyProjection) (string, string) {
	if explicitlyOwned {
		return OwnershipProjectOwned, ""
	}
	if ok, reason := retiredTemplateReason(displayPath); ok {
		return OwnershipRetiredTemplate, reason
	}
	for _, p := range projections {
		if ok, reason := retiredTemplateReason(p.Path); ok {
			return OwnershipRetiredTemplate, reason
		}
	}
	if len(projections) > 0 {
		allOpenCode := true
		for _, p := range projections {
			if p.Client != "opencode" {
				allOpenCode = false
				break
			}
		}
		if allOpenCode {
			return OwnershipUntracked, ""
		}
	}
	return OwnershipProjectOwned, ""
}

func readProjectCopyContent(paths []string) string {
	for _, path := range paths {
		if strings.HasSuffix(strings.ToLower(path), ".graph.json") {
			continue
		}
		data, err := os.ReadFile(path)
		if err == nil {
			return string(data)
		}
	}
	return ""
}

func displayProjectPaths(paths []string) []string {
	display := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		display = append(display, filepath.ToSlash(path))
	}
	return display
}

func summarizeProjectCopies(copies []ProjectCopy) ConfigSummary {
	var summary ConfigSummary
	for _, copy := range copies {
		switch copy.Kind {
		case "agent":
			summary.Agents++
		case "rule":
			summary.Rules++
		case "skill":
			summary.Skills++
		case "workflow":
			summary.Workflows++
		}
	}
	return summary
}

func hydrateTemplateLibraryFromFiles(library TemplateLibrary) TemplateLibrary {
	library.Agents = hydrateTemplateItemsFromFiles(library.Agents)
	library.Rules = hydrateTemplateItemsFromFiles(library.Rules)
	library.Skills = hydrateTemplateItemsFromFiles(library.Skills)
	library.Workflows = hydrateTemplateItemsFromFiles(library.Workflows)
	return library
}

func hydrateTemplateItemsFromFiles(items []TemplateItem) []TemplateItem {
	hydrated := make([]TemplateItem, len(items))
	for index, item := range items {
		hydrated[index] = hydrateTemplateItemFromFiles(item)
	}
	return hydrated
}

func hydrateTemplateItemFromFiles(item TemplateItem) TemplateItem {
	item = applyTemplateFilenameDisplay(item)
	if item.Kind == "agent" {
		if content := readFirstExistingText(pathsMatching(item, "templates/.claude/agents/")); content != "" {
			item.Content = content
		}
		if projection := readFirstExistingText(pathsMatching(item, "templates/.codex/agents/")); projection != "" {
			item.CodexProjection = projection
			if model := parseCodexAgentModel(projection); model != "" {
				item.ModelTier = model
			}
		}
		return item
	}

	if content := readFirstExistingText(templateFileCandidates(item)); content != "" {
		item.Content = content
	}
	return item
}

func applyTemplateFilenameDisplay(item TemplateItem) TemplateItem {
	displayName := templateFilenameStem(item)
	if displayName == "" {
		return item
	}
	item.Name = displayName
	item.Slug = displayName
	return item
}

func templateFilenameStem(item TemplateItem) string {
	if item.Kind == "skill" {
		return item.ID
	}
	for _, path := range templateFileCandidates(item) {
		candidate := filepath.ToSlash(path)
		templateIndex := strings.Index(candidate, "templates/")
		if templateIndex < 0 {
			continue
		}
		candidate = candidate[templateIndex:]
		if item.Kind == "agent" && !strings.Contains(candidate, "/.claude/") {
			continue
		}
		if strings.HasSuffix(candidate, ".graph.json") {
			continue
		}
		base := filepath.Base(filepath.FromSlash(candidate))
		ext := filepath.Ext(base)
		if ext == "" {
			continue
		}
		return strings.TrimSuffix(base, ext)
	}
	return ""
}

func templateItemsByID(items []TemplateItem) map[string]TemplateItem {
	mapped := make(map[string]TemplateItem, len(items))
	for _, item := range items {
		for _, id := range templateItemLookupIDs(item) {
			mapped[id] = item
		}
	}
	return mapped
}

func templateItemLookupIDs(item TemplateItem) []string {
	ids := []string{item.ID, item.Slug}
	for _, path := range templateFileCandidates(item) {
		base := filepath.Base(filepath.FromSlash(path))
		if ext := filepath.Ext(base); ext != "" {
			base = strings.TrimSuffix(base, ext)
		}
		ids = append(ids, base)
	}
	return uniqueStrings(ids)
}

func templateContentHash(item TemplateItem) string {
	if files := existingFiles(templateFileCandidates(item)); len(files) > 0 {
		return filesContentHash(files)
	}
	if item.Content != "" {
		return textContentHash(item.Content)
	}
	return contentHash(item.ID, item.Version)
}

func filesContentHash(paths []string) string {
	hash := sha256.New()
	found := false
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	for _, path := range sorted {
		data, err := os.ReadFile(resolveDataPath(path))
		if err != nil {
			continue
		}
		found = true
		hash.Write(data)
		hash.Write([]byte{0})
	}
	if !found {
		return ""
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}

func textContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func templateFileCandidates(item TemplateItem) []string {
	candidates := []string{}
	if item.Entry != "" {
		candidates = append(candidates, item.Entry)
	}
	candidates = append(candidates, item.Files...)
	if len(candidates) == 0 {
		candidates = append(candidates, item.SourcePaths...)
	}
	return uniqueStrings(candidates)
}

func pathsMatching(item TemplateItem, needle string) []string {
	matches := []string{}
	for _, path := range templateFileCandidates(item) {
		if strings.Contains(filepath.ToSlash(path), needle) {
			matches = append(matches, path)
		}
	}
	return matches
}

func readFirstExistingText(paths []string) string {
	for _, path := range paths {
		data, err := os.ReadFile(resolveDataPath(path))
		if err == nil {
			return string(data)
		}
	}
	return ""
}

func parseCodexAgentModel(projection string) string {
	for _, line := range strings.Split(projection, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "model") || strings.HasPrefix(trimmed, "model_reasoning_effort") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok || strings.TrimSpace(key) != "model" {
			continue
		}
		model := strings.TrimSpace(value)
		model = strings.Trim(model, `"`)
		if model != "" {
			return model
		}
	}
	return ""
}

func existingFiles(paths []string) []string {
	existing := []string{}
	for _, path := range paths {
		resolved := resolveDataPath(path)
		if stat, err := os.Stat(resolved); err == nil && !stat.IsDir() {
			existing = append(existing, resolved)
		}
	}
	sort.Strings(existing)
	return existing
}

func resolveDataPath(value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	if _, err := os.Stat(value); err == nil {
		return value
	}
	wd, err := os.Getwd()
	if err != nil {
		return value
	}
	for {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			return filepath.Join(wd, value)
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			break
		}
		wd = parent
	}
	return value
}

func markdownFilesByID(dir string) map[string]string {
	return filesByID(dir, ".md")
}

func workflowGraphFilesByID(dir string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return map[string]string{}
	}
	files := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".graph.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".graph.json")
		files[id] = filepath.Join(dir, name)
	}
	return files
}

func filesByID(dir string, suffix string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return map[string]string{}
	}
	files := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), suffix) {
			continue
		}
		id := strings.TrimSuffix(name, filepath.Ext(name))
		files[id] = filepath.Join(dir, name)
	}
	return files
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		unique = append(unique, value)
	}
	return unique
}

func displayProjectPath(projectRoot string, absolutePath string) string {
	relative, err := filepath.Rel(projectRoot, absolutePath)
	if err != nil {
		return filepath.ToSlash(absolutePath)
	}
	return filepath.ToSlash(relative)
}

func latestProjectConfigStamp(projectRoot string) string {
	var latest int64
	for _, relativeDir := range []string{".claude/agents", ".codex/agents", ".claude/rules", ".claude/skills", ".agents/skills"} {
		if relativeDir == ".agents/skills" {
			_ = filepath.Walk(filepath.Join(projectRoot, filepath.FromSlash(relativeDir)), func(path string, info os.FileInfo, err error) error {
				if err == nil && info != nil && !info.IsDir() && info.ModTime().Unix() > latest {
					latest = info.ModTime().Unix()
				}
				return nil
			})
			continue
		}
		files := filesByID(filepath.Join(projectRoot, filepath.FromSlash(relativeDir)), "")
		for _, path := range files {
			stat, err := os.Stat(path)
			if err == nil && stat.ModTime().Unix() > latest {
				latest = stat.ModTime().Unix()
			}
		}
	}
	if latest == 0 {
		return nowStamp()
	}
	return time.Unix(latest, 0).Format("2006-01-02 15:04")
}
