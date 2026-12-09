package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"nexus-agents/internal/codexrouter"
)

const (
	OwnershipNexusManaged    = "nexus_managed"
	OwnershipProjectOwned    = "project_owned"
	OwnershipRetiredTemplate = "retired_template"
	OwnershipUntracked       = "untracked"
)

type ProjectCopyCreateInput struct {
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Slug         string   `json:"slug,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	Content      string   `json:"content"`
	CodexContent string   `json:"codexContent,omitempty"`
	Targets      []string `json:"targets,omitempty"`
}

type ProjectCopyUpdateInput struct {
	Content         string  `json:"content"`
	CodexContent    *string `json:"codexContent,omitempty"`
	SyncProjections bool    `json:"syncProjections,omitempty"`
}

type ProjectCopyPromoteInput struct {
	Name      string `json:"name,omitempty"`
	Slug      string `json:"slug,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Overwrite bool   `json:"overwrite,omitempty"`
}

type ProjectCopyMutationResult struct {
	Project Project       `json:"project"`
	Copy    ProjectCopy   `json:"copy"`
	Copies  []ProjectCopy `json:"copies"`
}

type ProjectCopyDeleteResult struct {
	Project      Project       `json:"project"`
	Copies       []ProjectCopy `json:"copies"`
	DeletedPaths []string      `json:"deletedPaths"`
}

type ProjectCopyBatchDeleteInput struct {
	CopyIDs []string `json:"copyIds"`
}

type ProjectCopyBatchDeleteResult struct {
	Project      Project       `json:"project"`
	Copies       []ProjectCopy `json:"copies"`
	DeletedCount int           `json:"deletedCount"`
	DeletedPaths []string      `json:"deletedPaths"`
}

type ProjectCopyPromoteResult struct {
	Project  Project       `json:"project"`
	Copy     ProjectCopy   `json:"copy"`
	Copies   []ProjectCopy `json:"copies"`
	Template TemplateItem  `json:"template"`
}

type TemplateFleetPushInput struct {
	ProjectIDs []string `json:"projectIds"`
}

type TemplateFleetPushItem struct {
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	Action      string `json:"action"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
}

type TemplateFleetPushResult struct {
	Template TemplateItem            `json:"template"`
	Results  []TemplateFleetPushItem `json:"results"`
	Projects []Project               `json:"projects"`
}

var (
	legacyHistoryOnce  sync.Once
	legacyHistoryCache previousTemplateHistory
)

func cachedPreviousTemplateHistory() previousTemplateHistory {
	legacyHistoryOnce.Do(func() {
		if history, err := loadPreviousTemplateHistory(); err == nil {
			legacyHistoryCache = history
		}
	})
	return legacyHistoryCache
}

// retiredTemplateReason checks whether a project-relative path corresponds to a
// retired Nexus template from either the 5caa996^ snapshot or subsequent cleanups
// (e.g. Graphify migration in 9e444fe and legacy multi-client Unity skill mirrors).
func retiredTemplateReason(relativePath string) (bool, string) {
	rel := normalizeProjectRelativePath(relativePath)
	if rel == "" {
		return false, ""
	}
	lower := strings.ToLower(rel)

	switch {
	case strings.HasPrefix(lower, ".agents/skills/kb-maintenance/"),
		strings.HasPrefix(lower, ".claude/skills/kb-maintenance/"):
		return true, "旧版知识库维护模板（kb-maintenance），已在 Graphify 检索迁移后退役。"
	case strings.HasPrefix(lower, ".agents/skills/kb-system-curator/"),
		strings.HasPrefix(lower, ".claude/skills/kb-system-curator/"):
		return true, "旧版知识库编排模板（kb-system-curator），已在 Graphify 检索迁移后退役。"
	case strings.HasPrefix(lower, ".agents/skills/nexus-evaluation-review/"),
		strings.HasPrefix(lower, ".agents/skills/nexus-taskrun-submit/"):
		return true, "旧版 Workflow 评测与提交辅助模板，已在模板库重构后退役。"
	case strings.HasPrefix(lower, ".agents/skills/unity-"):
		return true, "旧版 Unity 模板的 Codex 镜像副本，对应 Nexus 模板已退役。"
	case strings.HasPrefix(lower, ".claude/skills/unity-"):
		return true, "旧版 Unity Skill 模板，已在模板库精简中退役。"
	case strings.HasPrefix(lower, ".claude/agents/unity-"),
		strings.HasPrefix(lower, ".codex/agents/unity-"):
		return true, "旧版 Unity 子 Agent 模板，当前 Nexus 模板库已退役所有内置 Agent 模板。"
	case strings.HasPrefix(lower, ".claude/agents/go-"),
		strings.HasPrefix(lower, ".codex/agents/go-"),
		strings.HasPrefix(lower, ".claude/agents/dotnet-"),
		strings.HasPrefix(lower, ".codex/agents/dotnet-"),
		strings.HasPrefix(lower, ".opencode/agents/dotnet-"):
		return true, "旧版语言子 Agent 模板，当前 Nexus 模板库已退役该角色模板。"
	case lower == ".claude/rules/unity-00-routing.md",
		lower == ".claude/rules/go-00-routing.md",
		lower == ".claude/rules/go-04-task-decomposition.md",
		lower == ".claude/rules/dotnet-00-routing.md":
		return true, "旧版 Workflow 路由规则模板，已随内置 Workflow 体系一同退役。"
	}

	history := cachedPreviousTemplateHistory()
	if _, ok := history.Files[rel]; ok {
		return true, "历史 Nexus 模板（5caa996 重构前），当前模板库已移除该条目。"
	}
	return false, ""
}

func extractCopySummary(kind string, content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}
	normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")

	// Try YAML frontmatter description first.
	if strings.HasPrefix(normalized, "---\n") {
		if endIdx := strings.Index(normalized[4:], "\n---"); endIdx >= 0 {
			frontmatter := normalized[4 : 4+endIdx]
			if desc := parseFrontmatterField(frontmatter, "description"); desc != "" {
				return truncateRunes(desc, 140)
			}
			normalized = strings.TrimSpace(normalized[4+endIdx+4:])
		}
	}

	// TOML summary fallback for Codex-only agent definitions.
	if kind == "agent" && strings.Contains(normalized, "model =") && !strings.HasPrefix(normalized, "#") {
		model := parseCodexAgentModel(normalized)
		if model != "" {
			return fmt.Sprintf("Codex agent projection (model: %s)", model)
		}
	}

	var heading string
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "|") || strings.HasPrefix(line, "<!--") {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if heading == "" {
				heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
			}
			continue
		}
		clean := strings.TrimSpace(strings.TrimLeft(line, "-*> "))
		if clean != "" {
			if heading != "" && !strings.Contains(clean, heading) {
				return truncateRunes(heading+" — "+clean, 140)
			}
			return truncateRunes(clean, 140)
		}
	}
	return truncateRunes(heading, 140)
}

func parseFrontmatterField(frontmatter string, field string) string {
	lines := strings.Split(frontmatter, "\n")
	prefix := strings.ToLower(field) + ":"
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(strings.ToLower(trimmed), prefix) {
			continue
		}
		value := strings.TrimSpace(trimmed[len(prefix):])
		if value == "|" || value == ">" || value == "|-" || value == ">-" {
			parts := []string{}
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t") {
					parts = append(parts, strings.TrimSpace(lines[j]))
					continue
				}
				break
			}
			return strings.TrimSpace(strings.Join(parts, " "))
		}
		value = strings.Trim(value, `"'`)
		if value != "" {
			return value
		}
	}
	return ""
}

func truncateRunes(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= max {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}

func clientForProjectRelativePath(rel string) string {
	lower := strings.ToLower(normalizeProjectRelativePath(rel))
	switch {
	case strings.HasPrefix(lower, ".claude/"):
		return "claude"
	case strings.HasPrefix(lower, ".codex/"), strings.HasPrefix(lower, ".agents/"):
		return "codex"
	case strings.HasPrefix(lower, ".opencode/"):
		return "opencode"
	default:
		return "root"
	}
}

func projectCopyRelativePaths(project Project, copy ProjectCopy) []string {
	projectRoot := projectLocalRoot(project)
	seen := map[string]bool{}
	paths := []string{}
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		rel := trimmed
		if filepath.IsAbs(trimmed) && projectRoot != "" {
			if r, err := filepath.Rel(projectRoot, trimmed); err == nil && !strings.HasPrefix(r, "..") {
				rel = r
			}
		}
		rel = normalizeProjectRelativePath(rel)
		if rel != "" && !seen[rel] {
			seen[rel] = true
			paths = append(paths, rel)
		}
	}
	add(copy.Path)
	for _, p := range copy.Projections {
		add(p.Path)
	}
	for _, p := range copy.SourcePaths {
		add(p)
	}
	sort.Strings(paths)
	return paths
}

// computeUnifiedDiff produces a compact standard unified diff between oldText
// and newText (normalizing CRLF to LF so Windows line endings do not cause noise).
func computeUnifiedDiff(oldLabel string, newLabel string, oldText string, newText string) string {
	oldNorm := strings.ReplaceAll(oldText, "\r\n", "\n")
	newNorm := strings.ReplaceAll(newText, "\r\n", "\n")
	if oldNorm == newNorm {
		return ""
	}
	oldLines := splitDiffLines(oldNorm)
	newLines := splitDiffLines(newNorm)

	type diffOp struct {
		kind byte // ' ', '-', '+'
		text string
	}

	var ops []diffOp
	// Guard LCS DP memory/time for very large files.
	if len(oldLines)*len(newLines) > 400000 {
		prefix := 0
		for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
			ops = append(ops, diffOp{' ', oldLines[prefix]})
			prefix++
		}
		suffix := 0
		for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
			oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
			suffix++
		}
		for i := prefix; i < len(oldLines)-suffix; i++ {
			ops = append(ops, diffOp{'-', oldLines[i]})
		}
		for i := prefix; i < len(newLines)-suffix; i++ {
			ops = append(ops, diffOp{'+', newLines[i]})
		}
		for i := len(oldLines) - suffix; i < len(oldLines); i++ {
			ops = append(ops, diffOp{' ', oldLines[i]})
		}
	} else {
		n, m := len(oldLines), len(newLines)
		dp := make([][]int, n+1)
		for i := range dp {
			dp[i] = make([]int, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if oldLines[i] == newLines[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			if oldLines[i] == newLines[j] {
				ops = append(ops, diffOp{' ', oldLines[i]})
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				ops = append(ops, diffOp{'-', oldLines[i]})
				i++
			} else {
				ops = append(ops, diffOp{'+', newLines[j]})
				j++
			}
		}
		for ; i < n; i++ {
			ops = append(ops, diffOp{'-', oldLines[i]})
		}
		for ; j < m; j++ {
			ops = append(ops, diffOp{'+', newLines[j]})
		}
	}

	const contextLines = 3
	changed := make([]bool, len(ops))
	for idx, op := range ops {
		if op.kind != ' ' {
			start := idx - contextLines
			if start < 0 {
				start = 0
			}
			end := idx + contextLines
			if end >= len(ops) {
				end = len(ops) - 1
			}
			for k := start; k <= end; k++ {
				changed[k] = true
			}
		}
	}

	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", oldLabel, newLabel)
	oldLineNo := 1
	newLineNo := 1
	idx := 0
	for idx < len(ops) {
		if !changed[idx] {
			if ops[idx].kind == ' ' || ops[idx].kind == '-' {
				oldLineNo++
			}
			if ops[idx].kind == ' ' || ops[idx].kind == '+' {
				newLineNo++
			}
			idx++
			continue
		}
		hunkOldStart := oldLineNo
		hunkNewStart := newLineNo
		hunkOldCount := 0
		hunkNewCount := 0
		var hunk strings.Builder
		for idx < len(ops) && changed[idx] {
			op := ops[idx]
			hunk.WriteByte(op.kind)
			hunk.WriteString(op.text)
			hunk.WriteByte('\n')
			if op.kind == ' ' || op.kind == '-' {
				hunkOldCount++
				oldLineNo++
			}
			if op.kind == ' ' || op.kind == '+' {
				hunkNewCount++
				newLineNo++
			}
			idx++
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", hunkOldStart, hunkOldCount, hunkNewStart, hunkNewCount)
		out.WriteString(hunk.String())
	}
	return strings.TrimRight(out.String(), "\n")
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return []string{""}
	}
	return strings.Split(trimmed, "\n")
}

var harnessRefPattern = regexp.MustCompile("`((?:\\.claude|\\.codex|\\.agents|\\.opencode)/[A-Za-z0-9_./-]+\\.(?:md|mjs|js|ts|py|ps1|sh|json|yaml|yml|toml))`")

func lintProjectCopy(projectRoot string, copy ProjectCopy) []ProjectCopyIssue {
	issues := []ProjectCopyIssue{}
	content := strings.TrimSpace(copy.Content)
	if content == "" {
		issues = append(issues, ProjectCopyIssue{
			Severity: "error",
			Code:     "empty_content",
			Message:  "配置文件内容为空，无法为 AI 提供有效指令。",
		})
	}

	if copy.Ownership == OwnershipRetiredTemplate {
		msg := copy.RetiredReason
		if msg == "" {
			msg = "该配置属于已退役的旧版 Nexus 模板，建议清理或收编为项目专属。"
		}
		issues = append(issues, ProjectCopyIssue{
			Severity: "warning",
			Code:     "retired_template",
			Message:  msg,
		})
	}

	// Check projection drift across clients.
	driftedPaths := []string{}
	for _, proj := range copy.Projections {
		if proj.Status == "drifted" {
			driftedPaths = append(driftedPaths, proj.Path)
		}
	}
	if len(driftedPaths) > 0 {
		issues = append(issues, ProjectCopyIssue{
			Severity: "warning",
			Code:     "projection_drift",
			Message:  fmt.Sprintf("多客户端投影内容不一致：%s，建议点击“对齐多端投影”。", strings.Join(driftedPaths, ", ")),
		})
	}

	// Skill frontmatter check.
	if copy.Kind == "skill" && content != "" {
		normalized := strings.ReplaceAll(content, "\r\n", "\n")
		if !strings.HasPrefix(normalized, "---\n") {
			issues = append(issues, ProjectCopyIssue{
				Severity: "warning",
				Code:     "missing_frontmatter",
				Message:  "Skill 缺少 YAML frontmatter（建议包含 name 与 description，方便客户端自动路由触发）。",
			})
		} else if endIdx := strings.Index(normalized[4:], "\n---"); endIdx < 0 {
			issues = append(issues, ProjectCopyIssue{
				Severity: "error",
				Code:     "invalid_frontmatter",
				Message:  "Skill 的 YAML frontmatter 未正确闭合（缺少结束 ---）。",
			})
		} else {
			fm := normalized[4 : 4+endIdx]
			if parseFrontmatterField(fm, "description") == "" {
				issues = append(issues, ProjectCopyIssue{
					Severity: "warning",
					Code:     "missing_description",
					Message:  "Skill frontmatter 缺少 description 字段。",
				})
			}
		}
	}

	// Model route check for agents (both frontmatter & Codex TOML projection).
	if copy.Kind == "agent" {
		checkModel := func(model string, source string) {
			model = strings.TrimSpace(model)
			if model == "" {
				return
			}
			lower := strings.ToLower(model)
			if lower == "inherit" || lower == "sonnet" || lower == "opus" || lower == "haiku" || strings.HasPrefix(lower, "claude-") {
				return
			}
			cfg := codexrouter.DefaultConfig()
			known := false
			for _, route := range cfg.Routes {
				if strings.EqualFold(route.ID, model) || strings.EqualFold(route.Model, model) {
					known = true
					break
				}
			}
			if !known {
				issues = append(issues, ProjectCopyIssue{
					Severity: "warning",
					Code:     "unknown_model",
					Message:  fmt.Sprintf("%s 引用了未在 Model Proxy 中配置的模型 %q。", source, model),
				})
			} else if strings.HasPrefix(lower, "gpt-5.4") || strings.HasPrefix(lower, "gpt-5.5") {
				issues = append(issues, ProjectCopyIssue{
					Severity: "warning",
					Code:     "outdated_model",
					Message:  fmt.Sprintf("%s 仍在使用旧模型 %q（当前默认路由为 %s）。", source, model, cfg.DefaultModel),
				})
			}
		}
		for _, proj := range copy.Projections {
			if proj.Client == "codex" && proj.Content != "" {
				checkModel(parseCodexAgentModel(proj.Content), proj.Path)
			}
		}
		if strings.HasPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "---\n") {
			normalized := strings.ReplaceAll(content, "\r\n", "\n")
			if endIdx := strings.Index(normalized[4:], "\n---"); endIdx >= 0 {
				checkModel(parseFrontmatterField(normalized[4:4+endIdx], "model"), copy.Path)
			}
		}
	}

	// Broken local harness path references inside Markdown.
	if projectRoot != "" && content != "" {
		seenMissing := map[string]bool{}
		for _, match := range harnessRefPattern.FindAllStringSubmatch(content, -1) {
			if len(match) < 2 {
				continue
			}
			ref := match[1]
			if strings.ContainsAny(ref, "*<>") || seenMissing[ref] {
				continue
			}
			if target, err := safeProjectDestination(projectRoot, filepath.FromSlash(ref)); err == nil {
				if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
					seenMissing[ref] = true
					issues = append(issues, ProjectCopyIssue{
						Severity: "warning",
						Code:     "broken_reference",
						Message:  fmt.Sprintf("引用了项目中不存在的配置文件路径：%s", ref),
					})
				}
			}
		}
	}

	return issues
}

func (s *Store) CreateProjectCopy(projectID string, input ProjectCopyCreateInput) (ProjectCopyMutationResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	s.mu.RUnlock()
	if !ok {
		return ProjectCopyMutationResult{}, false, nil
	}
	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("project %s has no local path", projectID)
	}
	kind, ok := singularKind(input.Kind)
	if !ok {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("unsupported config kind %q", input.Kind)
	}
	slug := slugify(defaultString(input.Slug, input.Name))
	if slug == "" || slug == "item" && strings.TrimSpace(input.Slug) == "" && strings.TrimSpace(input.Name) == "" {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("config name or slug is required")
	}

	targets := normalizeClientTargets(kind, input.Targets)
	content := input.Content
	if strings.TrimSpace(content) == "" {
		content = defaultProjectCopySkeleton(kind, slug, input.Summary)
	}
	codexContent := input.CodexContent
	if kind == "agent" && strings.TrimSpace(codexContent) == "" {
		codexContent = fmt.Sprintf("name = %q\nmodel = %q\nmodel_reasoning_effort = \"high\"\n", slug, codexrouter.DefaultConfig().DefaultModel)
	}

	type plannedWrite struct {
		rel  string
		data []byte
	}
	writes := []plannedWrite{}
	switch kind {
	case "rule":
		writes = append(writes, plannedWrite{
			rel:  filepath.ToSlash(filepath.Join(".claude", "rules", slug+".md")),
			data: []byte(content),
		})
	case "skill":
		for _, target := range targets {
			switch target {
			case "claude":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".claude", "skills", slug, "SKILL.md")),
					data: []byte(content),
				})
			case "codex":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".agents", "skills", slug, "SKILL.md")),
					data: []byte(content),
				})
			case "opencode":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".opencode", "skills", slug, "SKILL.md")),
					data: []byte(content),
				})
			}
		}
	case "agent":
		for _, target := range targets {
			switch target {
			case "claude":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".claude", "agents", slug+".md")),
					data: []byte(content),
				})
			case "codex":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".codex", "agents", slug+".toml")),
					data: []byte(codexContent),
				})
			case "opencode":
				writes = append(writes, plannedWrite{
					rel:  filepath.ToSlash(filepath.Join(".opencode", "agents", slug+".md")),
					data: []byte(content),
				})
			}
		}
	}
	if len(writes) == 0 {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("at least one target client is required")
	}

	relPaths := make([]string, 0, len(writes))
	for _, w := range writes {
		dest, err := safeProjectDestination(projectRoot, filepath.FromSlash(w.rel))
		if err != nil {
			return ProjectCopyMutationResult{}, true, err
		}
		if unsafe, err := projectDestinationContainsSymlink(projectRoot, dest); err != nil || unsafe {
			if err == nil {
				err = fmt.Errorf("target path %s contains a symbolic link", w.rel)
			}
			return ProjectCopyMutationResult{}, true, err
		}
		if _, err := os.Stat(dest); err == nil {
			return ProjectCopyMutationResult{}, true, fmt.Errorf("project config file %s already exists", w.rel)
		}
		relPaths = append(relPaths, w.rel)
	}

	for _, w := range writes {
		dest, _ := safeProjectDestination(projectRoot, filepath.FromSlash(w.rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return ProjectCopyMutationResult{}, true, fmt.Errorf("create directory for %s: %w", w.rel, err)
		}
		if err := os.WriteFile(dest, w.data, 0o644); err != nil {
			return ProjectCopyMutationResult{}, true, fmt.Errorf("write %s: %w", w.rel, err)
		}
	}

	if err := addProjectOwnedPaths(project, relPaths); err != nil {
		return ProjectCopyMutationResult{}, true, err
	}
	rescanned, copies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyMutationResult{}, ok, err
	}
	created := findCopyByKindAndPath(copies, kind, writes[0].rel)
	return ProjectCopyMutationResult{
		Project: rescanned,
		Copy:    created,
		Copies:  publicProjectCopies(copies),
	}, true, nil
}

func normalizeClientTargets(kind string, targets []string) []string {
	if kind == "rule" {
		return []string{"claude"}
	}
	seen := map[string]bool{}
	normalized := []string{}
	for _, t := range targets {
		v := strings.ToLower(strings.TrimSpace(t))
		if (v == "claude" || v == "codex" || v == "opencode") && !seen[v] {
			seen[v] = true
			normalized = append(normalized, v)
		}
	}
	if len(normalized) == 0 {
		if kind == "agent" {
			return []string{"claude", "codex"}
		}
		return []string{"claude", "codex"}
	}
	return normalized
}

func defaultProjectCopySkeleton(kind string, slug string, summary string) string {
	desc := strings.TrimSpace(summary)
	if desc == "" {
		desc = "项目专属 " + slug + " 配置说明。"
	}
	switch kind {
	case "skill":
		return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n\n## 何时使用\n\n- %s\n\n## 执行步骤\n\n1. \n", slug, desc, slug, desc)
	case "agent":
		return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n\n%s\n\n## 职责边界\n\n- \n", slug, desc, slug, desc)
	default:
		return fmt.Sprintf("# %s\n\n> 仅适用于当前项目，属于项目专属规则。\n\n%s\n\n## 约束清单\n\n- \n", slug, desc)
	}
}

func (s *Store) UpdateProjectCopy(projectID string, copyID string, input ProjectCopyUpdateInput) (ProjectCopyMutationResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	var targetCopy ProjectCopy
	found := false
	if ok {
		for _, c := range s.data.ProjectConfigSets[projectID] {
			if c.ID == copyID {
				targetCopy = cloneProjectCopy(c)
				found = true
				break
			}
		}
	}
	s.mu.RUnlock()
	if !ok || !found {
		return ProjectCopyMutationResult{}, false, nil
	}
	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("project %s has no local path", projectID)
	}

	primaryRel := normalizeProjectRelativePath(targetCopy.Path)
	if primaryRel == "" {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("project copy %s has no file path", copyID)
	}
	if err := writeSafeProjectFile(projectRoot, primaryRel, []byte(input.Content)); err != nil {
		return ProjectCopyMutationResult{}, true, err
	}

	if targetCopy.Kind == "skill" && input.SyncProjections {
		for _, proj := range targetCopy.Projections {
			rel := normalizeProjectRelativePath(proj.Path)
			if rel == "" || rel == primaryRel {
				continue
			}
			if err := writeSafeProjectFile(projectRoot, rel, []byte(input.Content)); err != nil {
				return ProjectCopyMutationResult{}, true, err
			}
		}
	}

	if targetCopy.Kind == "agent" && input.CodexContent != nil {
		codexRel := ""
		for _, proj := range targetCopy.Projections {
			if proj.Client == "codex" && strings.HasSuffix(strings.ToLower(proj.Path), ".toml") {
				codexRel = normalizeProjectRelativePath(proj.Path)
				break
			}
		}
		if codexRel != "" {
			if err := writeSafeProjectFile(projectRoot, codexRel, []byte(*input.CodexContent)); err != nil {
				return ProjectCopyMutationResult{}, true, err
			}
		}
	}

	rescanned, copies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyMutationResult{}, ok, err
	}
	updated := findCopyByIDOrPath(copies, copyID, primaryRel)
	return ProjectCopyMutationResult{
		Project: rescanned,
		Copy:    updated,
		Copies:  publicProjectCopies(copies),
	}, true, nil
}

func (s *Store) DeleteProjectCopy(projectID string, copyID string) (ProjectCopyDeleteResult, bool, error) {
	batch, ok, err := s.BatchDeleteProjectCopies(projectID, []string{copyID})
	if err != nil || !ok {
		return ProjectCopyDeleteResult{}, ok, err
	}
	if batch.DeletedCount == 0 {
		return ProjectCopyDeleteResult{}, false, nil
	}
	return ProjectCopyDeleteResult{
		Project:      batch.Project,
		Copies:       batch.Copies,
		DeletedPaths: batch.DeletedPaths,
	}, true, nil
}

func (s *Store) BatchDeleteProjectCopies(projectID string, copyIDs []string) (ProjectCopyBatchDeleteResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	copies := cloneProjectCopies(s.data.ProjectConfigSets[projectID])
	s.mu.RUnlock()
	if !ok {
		return ProjectCopyBatchDeleteResult{}, false, nil
	}
	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectCopyBatchDeleteResult{}, true, fmt.Errorf("project %s has no local path", projectID)
	}

	wanted := make(map[string]bool, len(copyIDs))
	for _, id := range copyIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			wanted[trimmed] = true
		}
	}
	if len(wanted) == 0 {
		return ProjectCopyBatchDeleteResult{}, true, fmt.Errorf("no config items selected for deletion")
	}

	targets := []ProjectCopy{}
	for _, c := range copies {
		if wanted[c.ID] {
			targets = append(targets, c)
		}
	}
	if len(targets) == 0 {
		return ProjectCopyBatchDeleteResult{
			Project:      project,
			Copies:       publicProjectCopies(copies),
			DeletedCount: 0,
			DeletedPaths: []string{},
		}, true, nil
	}

	deletedSet := map[string]bool{}
	deletedPaths := []string{}
	candidateDirs := []string{}
	for _, copy := range targets {
		relPaths := projectCopyRelativePaths(project, copy)
		for _, rel := range relPaths {
			dest, err := safeProjectDestination(projectRoot, filepath.FromSlash(rel))
			if err != nil {
				return ProjectCopyBatchDeleteResult{}, true, err
			}
			if unsafe, err := projectDestinationContainsSymlink(projectRoot, dest); err != nil || unsafe {
				if err == nil {
					err = fmt.Errorf("refusing to delete symlink path %s", rel)
				}
				return ProjectCopyBatchDeleteResult{}, true, err
			}
			if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
				return ProjectCopyBatchDeleteResult{}, true, fmt.Errorf("remove %s: %w", rel, err)
			}
			if !deletedSet[rel] {
				deletedSet[rel] = true
				deletedPaths = append(deletedPaths, rel)
			}
			candidateDirs = append(candidateDirs, filepath.Dir(dest))
		}
	}

	// Clean up empty leaf skill subdirectories without touching top-level harness roots.
	cleanupEmptyHarnessDirs(projectRoot, candidateDirs)

	sort.Strings(deletedPaths)
	_ = removeProjectOwnedPaths(project, deletedPaths)
	_ = removeProjectTemplateSyncPaths(project, deletedPaths)

	rescanned, freshCopies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyBatchDeleteResult{}, ok, err
	}
	return ProjectCopyBatchDeleteResult{
		Project:      rescanned,
		Copies:       publicProjectCopies(freshCopies),
		DeletedCount: len(targets),
		DeletedPaths: deletedPaths,
	}, true, nil
}

func cleanupEmptyHarnessDirs(projectRoot string, dirs []string) {
	protected := map[string]bool{
		filepath.Clean(projectRoot):                                     true,
		filepath.Clean(filepath.Join(projectRoot, ".claude")):           true,
		filepath.Clean(filepath.Join(projectRoot, ".claude", "agents")): true,
		filepath.Clean(filepath.Join(projectRoot, ".claude", "rules")):  true,
		filepath.Clean(filepath.Join(projectRoot, ".claude", "skills")): true,
		filepath.Clean(filepath.Join(projectRoot, ".codex")):            true,
		filepath.Clean(filepath.Join(projectRoot, ".codex", "agents")):  true,
		filepath.Clean(filepath.Join(projectRoot, ".agents")):           true,
		filepath.Clean(filepath.Join(projectRoot, ".agents", "skills")): true,
		filepath.Clean(filepath.Join(projectRoot, ".opencode")):         true,
		filepath.Clean(filepath.Join(projectRoot, ".opencode", "agents")): true,
		filepath.Clean(filepath.Join(projectRoot, ".opencode", "skills")): true,
	}
	// Remove deepest directories first.
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		cur := filepath.Clean(dir)
		for i := 0; i < 4; i++ {
			if protected[cur] {
				break
			}
			rel, err := filepath.Rel(projectRoot, cur)
			if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
				break
			}
			entries, err := os.ReadDir(cur)
			if err != nil || len(entries) > 0 {
				break
			}
			if err := os.Remove(cur); err != nil {
				break
			}
			cur = filepath.Dir(cur)
		}
	}
}

func (s *Store) AdoptProjectCopy(projectID string, copyID string) (ProjectCopyMutationResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	var targetCopy ProjectCopy
	found := false
	if ok {
		for _, c := range s.data.ProjectConfigSets[projectID] {
			if c.ID == copyID {
				targetCopy = cloneProjectCopy(c)
				found = true
				break
			}
		}
	}
	s.mu.RUnlock()
	if !ok || !found {
		return ProjectCopyMutationResult{}, false, nil
	}
	relPaths := projectCopyRelativePaths(project, targetCopy)
	if err := addProjectOwnedPaths(project, relPaths); err != nil {
		return ProjectCopyMutationResult{}, true, err
	}
	_ = removeProjectTemplateSyncPaths(project, relPaths)
	rescanned, copies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyMutationResult{}, ok, err
	}
	adopted := findCopyByIDOrPath(copies, copyID, targetCopy.Path)
	return ProjectCopyMutationResult{
		Project: rescanned,
		Copy:    adopted,
		Copies:  publicProjectCopies(copies),
	}, true, nil
}

func (s *Store) AlignProjectCopyProjections(projectID string, copyID string) (ProjectCopyMutationResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	var targetCopy ProjectCopy
	found := false
	if ok {
		for _, c := range s.data.ProjectConfigSets[projectID] {
			if c.ID == copyID {
				targetCopy = cloneProjectCopy(c)
				found = true
				break
			}
		}
	}
	s.mu.RUnlock()
	if !ok || !found {
		return ProjectCopyMutationResult{}, false, nil
	}
	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("project %s has no local path", projectID)
	}
	primaryRel := normalizeProjectRelativePath(targetCopy.Path)
	primaryDest, err := safeProjectDestination(projectRoot, filepath.FromSlash(primaryRel))
	if err != nil {
		return ProjectCopyMutationResult{}, true, err
	}
	data, err := os.ReadFile(primaryDest)
	if err != nil {
		return ProjectCopyMutationResult{}, true, fmt.Errorf("read primary projection %s: %w", primaryRel, err)
	}
	for _, proj := range targetCopy.Projections {
		rel := normalizeProjectRelativePath(proj.Path)
		if rel == "" || rel == primaryRel {
			continue
		}
		// Only mirror matching text formats (e.g. .md -> .md, not .md -> .toml).
		if !strings.EqualFold(filepath.Ext(rel), filepath.Ext(primaryRel)) {
			continue
		}
		if err := writeSafeProjectFile(projectRoot, rel, data); err != nil {
			return ProjectCopyMutationResult{}, true, err
		}
	}
	rescanned, copies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyMutationResult{}, ok, err
	}
	aligned := findCopyByIDOrPath(copies, copyID, primaryRel)
	return ProjectCopyMutationResult{
		Project: rescanned,
		Copy:    aligned,
		Copies:  publicProjectCopies(copies),
	}, true, nil
}

func (s *Store) PromoteProjectCopyToTemplate(projectID string, copyID string, input ProjectCopyPromoteInput) (ProjectCopyPromoteResult, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	var targetCopy ProjectCopy
	found := false
	if ok {
		for _, c := range s.data.ProjectConfigSets[projectID] {
			if c.ID == copyID {
				targetCopy = cloneProjectCopy(c)
				found = true
				break
			}
		}
	}
	s.mu.RUnlock()
	if !ok || !found {
		return ProjectCopyPromoteResult{}, false, nil
	}
	projectRoot := projectLocalRoot(project)
	templateRoot, err := nexusTemplatesRoot()
	if err != nil {
		return ProjectCopyPromoteResult{}, true, err
	}

	slug := slugify(defaultString(input.Slug, defaultString(input.Name, targetCopy.Name)))
	if slug == "" {
		return ProjectCopyPromoteResult{}, true, fmt.Errorf("template slug is required")
	}
	summary := defaultString(input.Summary, defaultString(targetCopy.Summary, extractCopySummary(targetCopy.Kind, targetCopy.Content)))
	if summary == "" {
		summary = fmt.Sprintf("Promoted from project %s.", project.Name)
	}

	type tplWrite struct {
		rel  string
		data []byte
	}
	writes := []tplWrite{}
	switch targetCopy.Kind {
	case "rule":
		writes = append(writes, tplWrite{
			rel:  filepath.ToSlash(filepath.Join(".claude", "rules", slug+".md")),
			data: []byte(targetCopy.Content),
		})
	case "skill":
		dir := ".claude/skills"
		if strings.HasPrefix(strings.ToLower(normalizeProjectRelativePath(targetCopy.Path)), ".agents/skills/") {
			dir = ".agents/skills"
		}
		writes = append(writes, tplWrite{
			rel:  filepath.ToSlash(filepath.Join(filepath.FromSlash(dir), slug, "SKILL.md")),
			data: []byte(targetCopy.Content),
		})
	case "agent":
		writes = append(writes, tplWrite{
			rel:  filepath.ToSlash(filepath.Join(".claude", "agents", slug+".md")),
			data: []byte(targetCopy.Content),
		})
		for _, proj := range targetCopy.Projections {
			if proj.Client == "codex" && proj.Content != "" {
				writes = append(writes, tplWrite{
					rel:  filepath.ToSlash(filepath.Join(".codex", "agents", slug+".toml")),
					data: []byte(proj.Content),
				})
				break
			}
		}
	default:
		return ProjectCopyPromoteResult{}, true, fmt.Errorf("unsupported kind %q for template promotion", targetCopy.Kind)
	}

	for _, w := range writes {
		dest, err := safeProjectDestination(templateRoot, filepath.FromSlash(w.rel))
		if err != nil {
			return ProjectCopyPromoteResult{}, true, err
		}
		if _, err := os.Stat(dest); err == nil && !input.Overwrite {
			return ProjectCopyPromoteResult{}, true, fmt.Errorf("template file templates/%s already exists; enable overwrite or pick another slug", w.rel)
		}
	}
	sourcePaths := make([]string, 0, len(writes))
	hashUpdates := make(map[string]string, len(writes))
	for _, w := range writes {
		dest, _ := safeProjectDestination(templateRoot, filepath.FromSlash(w.rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return ProjectCopyPromoteResult{}, true, fmt.Errorf("create template dir: %w", err)
		}
		if err := os.WriteFile(dest, w.data, 0o644); err != nil {
			return ProjectCopyPromoteResult{}, true, fmt.Errorf("write template file %s: %w", w.rel, err)
		}
		sourcePaths = append(sourcePaths, "templates/"+w.rel)
		hashUpdates[w.rel] = hashTemplateSyncContent(w.data)
	}

	templateItem := TemplateItem{
		ID:          slug,
		Kind:        targetCopy.Kind,
		Slug:        slug,
		Name:        defaultString(input.Name, slug),
		Version:     1,
		Summary:     summary,
		Entry:       sourcePaths[0],
		Files:       append([]string(nil), sourcePaths...),
		SourcePaths: append([]string(nil), sourcePaths...),
		UpdatedAt:   nowStamp(),
		Status:      "ready",
		Source:      "Promoted from " + project.Name,
		Content:     targetCopy.Content,
	}
	if targetCopy.Kind == "rule" {
		templateItem.Status = "active"
	}
	templateItem = hydrateTemplateItemFromFiles(templateItem)

	collection, _ := collectionKind(targetCopy.Kind)
	s.mu.Lock()
	if items, ok := s.templateItemsLocked(collection); ok {
		replaced := false
		for i := range *items {
			if (*items)[i].ID == templateItem.ID {
				templateItem.Version = (*items)[i].Version + 1
				(*items)[i] = templateItem
				replaced = true
				break
			}
		}
		if !replaced {
			*items = append(*items, templateItem)
		}
	}
	s.mu.Unlock()

	if projectRoot != "" && slug == stemFromProjectPath(targetCopy.Path) {
		relPaths := projectCopyRelativePaths(project, targetCopy)
		_ = removeProjectOwnedPaths(project, relPaths)
		_ = upsertProjectTemplateSyncHashes(project, hashUpdates)
	}

	rescanned, copies, ok, err := s.RescanProject(projectID)
	if err != nil || !ok {
		return ProjectCopyPromoteResult{}, ok, err
	}
	updatedCopy := findCopyByIDOrPath(copies, copyID, targetCopy.Path)
	return ProjectCopyPromoteResult{
		Project:  rescanned,
		Copy:     updatedCopy,
		Copies:   publicProjectCopies(copies),
		Template: templateItem,
	}, true, nil
}

func (s *Store) PushTemplateToProjects(kind string, templateID string, projectIDs []string) (TemplateFleetPushResult, bool, error) {
	collection, ok := collectionKind(kind)
	if !ok {
		return TemplateFleetPushResult{}, false, nil
	}
	s.mu.RLock()
	template, found := s.templateByIDLocked(collection, templateID)
	s.mu.RUnlock()
	if !found {
		return TemplateFleetPushResult{}, false, nil
	}
	if len(projectIDs) == 0 {
		return TemplateFleetPushResult{}, true, fmt.Errorf("select at least one project to push template")
	}

	itemKind, _ := singularKind(collection)
	results := make([]TemplateFleetPushItem, 0, len(projectIDs))
	for _, pid := range projectIDs {
		project, exists := s.ProjectByID(pid)
		if !exists {
			results = append(results, TemplateFleetPushItem{
				ProjectID: pid,
				Action:    "skip",
				Status:    "error",
				Error:     "project not found",
			})
			continue
		}
		copies, _ := s.ProjectConfigSet(pid, itemKind)
		var existingCopy *ProjectCopy
		for i := range copies {
			if copies[i].Origin != nil && copies[i].Origin.TemplateID == template.ID {
				c := copies[i]
				existingCopy = &c
				break
			}
		}
		if existingCopy != nil {
			synced, _, err := s.SyncProjectCopy(pid, existingCopy.ID)
			if err != nil {
				results = append(results, TemplateFleetPushItem{
					ProjectID:   pid,
					ProjectName: project.Name,
					Action:      "update",
					Status:      "error",
					Error:       err.Error(),
				})
				continue
			}
			results = append(results, TemplateFleetPushItem{
				ProjectID:   pid,
				ProjectName: project.Name,
				Action:      "update",
				Status:      synced.Status,
			})
			continue
		}
		added, _, err := s.AddProjectCopyFromTemplate(pid, itemKind, template.ID)
		if err != nil {
			results = append(results, TemplateFleetPushItem{
				ProjectID:   pid,
				ProjectName: project.Name,
				Action:      "install",
				Status:      "error",
				Error:       err.Error(),
			})
			continue
		}
		results = append(results, TemplateFleetPushItem{
			ProjectID:   pid,
			ProjectName: project.Name,
			Action:      "install",
			Status:      added.Status,
		})
	}
	return TemplateFleetPushResult{
		Template: template,
		Results:  results,
		Projects: s.Projects(),
	}, true, nil
}

func writeTemplateContentToDisk(item TemplateItem, content string, codexProjection string) error {
	templateRoot, err := nexusTemplatesRoot()
	if err != nil {
		return err
	}
	writeOne := func(candidate string, body string) error {
		slashed := filepath.ToSlash(strings.TrimSpace(candidate))
		if !strings.HasPrefix(slashed, "templates/") {
			return nil
		}
		rel := strings.TrimPrefix(slashed, "templates/")
		dest, err := safeProjectDestination(templateRoot, filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, []byte(body), 0o644)
	}
	if content != "" {
		for _, candidate := range templateFileCandidates(item) {
			slashed := filepath.ToSlash(candidate)
			if strings.HasPrefix(slashed, "templates/") && !strings.Contains(slashed, "/.codex/") && !strings.HasSuffix(strings.ToLower(slashed), ".graph.json") {
				if err := writeOne(slashed, content); err != nil {
					return err
				}
				break
			}
		}
	}
	if codexProjection != "" {
		for _, candidate := range templateFileCandidates(item) {
			slashed := filepath.ToSlash(candidate)
			if strings.HasPrefix(slashed, "templates/.codex/") {
				if err := writeOne(slashed, codexProjection); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func writeSafeProjectFile(projectRoot string, relativePath string, data []byte) error {
	dest, err := safeProjectDestination(projectRoot, filepath.FromSlash(relativePath))
	if err != nil {
		return err
	}
	if unsafe, err := projectDestinationContainsSymlink(projectRoot, dest); err != nil || unsafe {
		if err == nil {
			err = fmt.Errorf("target path %s contains a symbolic link", relativePath)
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create directory for %s: %w", relativePath, err)
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", relativePath, err)
	}
	return nil
}

func findCopyByKindAndPath(copies []ProjectCopy, kind string, relPath string) ProjectCopy {
	target := normalizeProjectRelativePath(relPath)
	for _, c := range copies {
		if c.Kind == kind && normalizeProjectRelativePath(c.Path) == target {
			return c
		}
	}
	for _, c := range copies {
		if c.Kind == kind {
			for _, p := range c.Projections {
				if normalizeProjectRelativePath(p.Path) == target {
					return c
				}
			}
		}
	}
	return ProjectCopy{}
}

func findCopyByIDOrPath(copies []ProjectCopy, copyID string, relPath string) ProjectCopy {
	for _, c := range copies {
		if c.ID == copyID {
			return c
		}
	}
	target := normalizeProjectRelativePath(relPath)
	for _, c := range copies {
		if normalizeProjectRelativePath(c.Path) == target {
			return c
		}
	}
	return ProjectCopy{}
}
