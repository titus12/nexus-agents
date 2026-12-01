package knowledgesync

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/retrieval"
	"nexus-agents/internal/sourceindex"
)

const (
	rawFindTimeout      = 10 * time.Second
	rawHitTokenCap      = 2500
	rawHitBudgetPercent = 40
)

type FindOptions struct {
	Mode      string
	Limit     int
	MaxTokens int
	Scope     string
	Reason    string
}

type projectFindContext struct {
	project       ProjectRequest
	profile       Profile
	profileExists bool
	// profileErr is the LoadProfile failure; it stays the legacy fallbackReason when GBrain is skipped.
	profileErr error
	raw        sourceindex.State
	rawHits    []sourceindex.Hit
	termsUsed  int
	domains    []knowledgemap.Domain
	mapErr     error
}

type knowledgeOutcome struct {
	states map[string]retrieval.KnowledgeBaseState
	hits   map[string]int
}

func newKnowledgeOutcome(projects []ProjectRequest) *knowledgeOutcome {
	outcome := &knowledgeOutcome{
		states: make(map[string]retrieval.KnowledgeBaseState, len(projects)),
		hits:   make(map[string]int, len(projects)),
	}
	for _, project := range projects {
		outcome.states[project.ProjectID] = retrieval.KnowledgeBaseState{Engine: "map"}
	}
	return outcome
}

func (o *knowledgeOutcome) setAll(engine string, degraded bool, reason string) {
	for projectID := range o.states {
		o.states[projectID] = retrieval.KnowledgeBaseState{Engine: engine, Degraded: degraded, Reason: reason}
	}
}

func (o *knowledgeOutcome) setDefaultDegraded(reason string) {
	for projectID, state := range o.states {
		if state.Degraded || state.Reason != "" {
			continue
		}
		o.states[projectID] = retrieval.KnowledgeBaseState{Engine: state.Engine, Degraded: true, Reason: reason}
	}
}

func (s *Service) FindKnowledge(
	ctx context.Context,
	primary ProjectRequest,
	projects []ProjectRequest,
	query string,
	options FindOptions,
) (retrieval.RetrievalResult, error) {
	if err := validateProjectRequest(primary); err != nil {
		return retrieval.RetrievalResult{}, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return retrieval.RetrievalResult{}, fmt.Errorf("knowledge query is empty")
	}
	projects = normalizeFindProjects(primary, projects)

	maxTokens := options.MaxTokens
	if maxTokens <= 0 {
		maxTokens = retrieval.DefaultRetrieveMaxTokens
	}
	mode := strings.ToLower(strings.TrimSpace(options.Mode))
	if mode == "" {
		mode = "routing"
	}

	contexts := loadFindContexts(projects)
	s.collectRawHits(ctx, contexts, query)
	mapSection, mapUsedTokens, mapHits := buildMapHitSection(contexts, query)
	rawBudgetTokens := rawBudget(maxTokens - mapUsedTokens)
	if rawBudgetTokens < 1 {
		rawBudgetTokens = 1
	}
	rawSection, rawUsedTokens := buildRawHitSection(contexts, rawBudgetTokens)

	result := retrieval.RetrievalResult{
		Query:                   query,
		Mode:                    mode,
		Engine:                  "source-index",
		Scope:                   defaultFindScope(options.Scope, len(projects)),
		ProjectIDs:              findProjectIDs(projects),
		Terms:                   []string{},
		Required:                []retrieval.KnowledgeContextItem{},
		Optional:                []retrieval.KnowledgeContextItem{},
		Related:                 []retrieval.KnowledgeContextItem{},
		MissingFiles:            []string{},
		Omitted:                 []retrieval.KnowledgeOmittedItem{},
		RoutingDocuments:        []string{},
		LoadedKnowledgeMarkdown: "",
		TokenBudget:             retrieval.TokenBudget{MaxTokens: maxTokens},
		QueryRewrite:            retrieval.QueryRewriteResult{OriginalQuery: query},
		Reason:                  "Source-index retrieval completed.",
	}

	outcome := newKnowledgeOutcome(projects)
	for index := range contexts {
		context := &contexts[index]
		outcome.hits[context.project.ProjectID] = mapHits[context.project.ProjectID]
		state := retrieval.KnowledgeBaseState{Engine: "map"}
		if !context.profileExists {
			state = retrieval.KnowledgeBaseState{Engine: "map", Degraded: true, Reason: ErrProfileNotFound.Error()}
			if context.project.ProjectID == primary.ProjectID {
				result.Degraded = true
				result.FallbackReason = ErrProfileNotFound.Error()
			}
		} else if context.mapErr != nil || len(context.domains) == 0 {
			state.Reason = "map not generated"
		}
		outcome.states[context.project.ProjectID] = state
	}

	log.Printf("[knowledge-find] engine=source-index scope=%s projects=%d raw_hits=%d query=%q",
		result.Scope, len(projects), countRawHits(contexts), query)
	return finishFindResult(result, contexts, outcome, mapSection, mapUsedTokens, rawSection, rawUsedTokens, maxTokens, options), nil
}

func countRawHits(contexts []projectFindContext) int {
	total := 0
	for _, context := range contexts {
		total += len(context.rawHits)
	}
	return total
}
func markMissingProfiles(outcome *knowledgeOutcome, contexts []projectFindContext) {
	for _, context := range contexts {
		if context.profileExists {
			continue
		}
		outcome.states[context.project.ProjectID] = retrieval.KnowledgeBaseState{
			Engine: "map", Degraded: true, Reason: ErrProfileNotFound.Error(),
		}
	}
}

func loadFindContexts(projects []ProjectRequest) []projectFindContext {
	contexts := make([]projectFindContext, 0, len(projects))
	for _, project := range projects {
		profile, err := LoadProfile(project.ProjectRoot)
		context := projectFindContext{project: project, profile: DefaultProfile()}
		if err == nil {
			context.profile = profile
			context.profileExists = true
			context.domains, context.mapErr = knowledgemap.Load(project.ProjectRoot)
		} else {
			context.profileErr = err
		}
		contexts = append(contexts, context)
	}
	return contexts
}

func rawBudget(maxTokens int) int {
	budget := maxTokens * rawHitBudgetPercent / 100
	if budget > rawHitTokenCap {
		budget = rawHitTokenCap
	}
	if budget < 1 {
		budget = 1
	}
	return budget
}

func (s *Service) collectRawHits(ctx context.Context, contexts []projectFindContext, query string) {
	for index := range contexts {
		projectContext := &contexts[index]
		sourceIndex, err := s.openSourceIndex(projectContext.project.ProjectID)
		if err != nil {
			projectContext.raw = sourceindex.State{Status: sourceindex.StateFailed, Reason: err.Error()}
			continue
		}
		rawContext, cancel := context.WithTimeout(ctx, rawFindTimeout)
		state, ensureErr := sourceIndex.EnsureFresh(rawContext, projectContext.project.ProjectRoot, sourceIndexOptions(projectContext.profile))
		if ensureErr != nil && state.Reason == "" {
			state.Reason = ensureErr.Error()
		}
		projectContext.raw = state
		if state.Status != sourceindex.StateReady && state.RefreshedAt == "" {
			cancel()
			continue
		}
		result, searchErr := sourceIndex.Search(rawContext, query, 20)
		cancel()
		if searchErr != nil {
			if projectContext.raw.Status == sourceindex.StateReady {
				projectContext.raw.Status = sourceindex.StateFailed
				projectContext.raw.Reason = searchErr.Error()
			}
			continue
		}
		projectContext.rawHits = result.Hits
		projectContext.termsUsed = result.TermsUsed
	}
}

func buildRawHitSection(contexts []projectFindContext, budget int) (string, int) {
	type hitRef struct {
		projectID string
		hit       sourceindex.Hit
	}
	var refs []hitRef
	for _, context := range contexts {
		for _, hit := range context.rawHits {
			refs = append(refs, hitRef{projectID: context.project.ProjectID, hit: hit})
		}
	}
	if len(refs) == 0 {
		return "", 0
	}
	sort.SliceStable(refs, func(left, right int) bool {
		if refs[left].hit.Score != refs[right].hit.Score {
			return refs[left].hit.Score > refs[right].hit.Score
		}
		if refs[left].hit.File != refs[right].hit.File {
			return refs[left].hit.File < refs[right].hit.File
		}
		return refs[left].hit.StartLine < refs[right].hit.StartLine
	})
	lines := []string{"## 原文命中"}
	used := estimateTokens(lines[0])
	included := 0
	omitted := 0
	for _, ref := range refs {
		location := fmt.Sprintf("%s:%d-%d", ref.hit.File, ref.hit.StartLine, ref.hit.EndLine)
		if len(contexts) > 1 {
			location = ref.projectID + " · " + location
		}
		block := "### " + location + "\n\n" + strings.TrimSpace(ref.hit.Text)
		tokens := estimateTokens(block)
		if used+tokens > budget {
			omitted++
			continue
		}
		lines = append(lines, "", block)
		used += tokens
		included++
	}
	if included == 0 && omitted > 0 {
		note := fmt.Sprintf("（原文命中超出 token 上限，已省略 %d 条。）", omitted)
		return "## 原文命中\n\n" + note, estimateTokens("## 原文命中") + estimateTokens(note)
	}
	if included == 0 {
		return "", 0
	}
	if omitted > 0 {
		note := fmt.Sprintf("（原文命中超出 token 上限，已省略 %d 条。）", omitted)
		lines = append(lines, "", note)
		used += estimateTokens(note)
	}
	return strings.Join(lines, "\n"), used
}

func buildMapHitSection(contexts []projectFindContext, query string) (string, int, map[string]int) {
	counts := map[string]int{}
	const maxMapHits = 5
	type renderedHit struct {
		projectID string
		domain    string
		entry     knowledgemap.Entry
		targets   []knowledgemap.Target
	}
	var rendered []renderedHit
	for index := range contexts {
		context := &contexts[index]
		if len(context.domains) == 0 {
			continue
		}
		for _, hit := range knowledgemap.Search(context.domains, query, maxMapHits) {
			if len(rendered) >= maxMapHits {
				break
			}
			validTargets := make([]knowledgemap.Target, 0, len(hit.Entry.Targets))
			for _, target := range hit.Entry.Targets {
				targetPath := filepath.Join(context.project.ProjectRoot, filepath.FromSlash(target.Path))
				if _, err := os.Stat(targetPath); err != nil {
					continue
				}
				validTargets = append(validTargets, target)
			}
			rendered = append(rendered, renderedHit{
				projectID: context.project.ProjectID,
				domain:    hit.Domain,
				entry:     hit.Entry,
				targets:   validTargets,
			})
		}
	}
	if len(rendered) == 0 {
		return "", 0, counts
	}
	lines := []string{"## 地图命中"}
	used := estimateTokens(lines[0])
	for _, hit := range rendered {
		title := strings.TrimSpace(hit.entry.Title)
		if title == "" {
			title = hit.entry.ID
		}
		if len(contexts) > 1 {
			title = hit.projectID + " · " + title
		}
		labels := make([]string, 0, 2)
		if hit.entry.Status != knowledgemap.StatusFresh {
			labels = append(labels, "（可能过期：目标文件已变化，等待重写）")
		}
		if len(hit.targets) < len(hit.entry.Targets) {
			labels = append(labels, "（部分入口已失效）")
		}
		block := []string{"### " + title + strings.Join(labels, "")}
		for _, target := range hit.targets {
			location := filepath.ToSlash(target.Path)
			if symbol := strings.TrimSpace(target.Symbol); symbol != "" {
				location += "::" + symbol
			}
			line := "- `" + location + "`"
			if purpose := strings.TrimSpace(target.Purpose); purpose != "" {
				line += " - " + purpose
			}
			block = append(block, line)
		}
		blockText := strings.Join(block, "\n")
		lines = append(lines, "", blockText)
		used += estimateTokens(blockText)
		counts[hit.projectID]++
	}
	return strings.Join(lines, "\n"), used, counts
}

func rawIndexNotice(contexts []projectFindContext, rawSection string, knowledgeHits int) string {
	if rawSection != "" {
		return ""
	}
	if len(contexts) == 0 {
		return ""
	}
	notReady := false
	truncated := false
	termsUsed := 0
	for _, context := range contexts {
		truncated = truncated || context.raw.Truncated
		switch context.raw.Status {
		case sourceindex.StateBuilding, sourceindex.StateFailed:
			notReady = true
		}
		termsUsed += context.termsUsed
	}
	if notReady {
		return "原文索引尚未就绪，暂无原文结果"
	}
	if termsUsed == 0 {
		return "查询词少于 3 个字符，原文索引未检索"
	}
	if knowledgeHits == 0 {
		if truncated {
			return "无命中（原文索引已达文件数上限被截断，未覆盖全部文件，无命中不代表不存在）"
		}
		return "无命中"
	}
	return ""
}

func finishFindResult(
	result retrieval.RetrievalResult,
	contexts []projectFindContext,
	outcome *knowledgeOutcome,
	mapSection string,
	mapUsedTokens int,
	rawSection string,
	rawUsedTokens int,
	maxTokens int,
	options FindOptions,
) retrieval.RetrievalResult {
	return finishFindResultWithDiagnostics(result, contexts, outcome, mapSection, mapUsedTokens, rawSection, rawUsedTokens, maxTokens, options, nil)
}

func finishFindResultWithDiagnostics(
	result retrieval.RetrievalResult,
	contexts []projectFindContext,
	outcome *knowledgeOutcome,
	mapSection string,
	mapUsedTokens int,
	rawSection string,
	rawUsedTokens int,
	maxTokens int,
	options FindOptions,
	notSearched []retrieval.NotSearchedProject,
) retrieval.RetrievalResult {
	diagnostics := buildFindDiagnostics(contexts, outcome, options)
	if notSearched != nil {
		diagnostics.NotSearched = notSearched
	}
	result.Diagnostics = diagnostics

	knowledgeHits := 0
	for _, count := range outcome.hits {
		knowledgeHits += count
	}
	notice := rawIndexNotice(contexts, rawSection, knowledgeHits)
	markdown := strings.TrimRight(result.LoadedKnowledgeMarkdown, "\n")
	if mapSection != "" {
		markdown = markdown + "\n\n" + mapSection
	}
	if rawSection != "" {
		markdown = markdown + "\n\n" + rawSection
	} else if notice != "" {
		markdown = markdown + "\n\n" + notice
	}
	result.LoadedKnowledgeMarkdown = markdown
	result.TokenBudget = retrieval.TokenBudget{
		MaxTokens:  maxTokens,
		UsedTokens: result.TokenBudget.UsedTokens + mapUsedTokens + rawUsedTokens,
	}
	if result.TokenBudget.UsedTokens > maxTokens {
		result.TokenBudget.UsedTokens = maxTokens
	}
	return result
}

func buildFindDiagnostics(contexts []projectFindContext, outcome *knowledgeOutcome, options FindOptions) retrieval.RetrievalDiagnostics {
	reason := strings.TrimSpace(options.Reason)
	if reason == "" {
		if len(contexts) > 1 {
			reason = "group-expanded"
		} else {
			reason = "current"
		}
	}
	diagnostics := retrieval.RetrievalDiagnostics{
		Searched:    make([]retrieval.DiagnosedProject, 0, len(contexts)),
		NotSearched: []retrieval.NotSearchedProject{},
		Complete:    true,
	}
	rawTotal, knowledgeTotal := 0, 0
	for _, context := range contexts {
		state := outcome.states[context.project.ProjectID]
		if state.Engine == "" {
			state.Engine = "map"
		}
		rawState := context.raw.Status
		if rawState == "" {
			rawState = sourceindex.StateBuilding
		}
		hitCount := retrieval.RetrievalHitCounts{
			Raw:       len(context.rawHits),
			Knowledge: outcome.hits[context.project.ProjectID],
		}
		rawTotal += hitCount.Raw
		knowledgeTotal += hitCount.Knowledge
		diagnostics.Searched = append(diagnostics.Searched, retrieval.DiagnosedProject{
			ProjectID: context.project.ProjectID,
			Reason:    reason,
			RawIndex: retrieval.RawIndexDiagnostic{
				State: rawState, RefreshedAt: context.raw.RefreshedAt, Reason: context.raw.Reason,
				Truncated: context.raw.Truncated,
			},
			KnowledgeBase: state,
			Hits:          hitCount,
		})
		// A truncated index did not cover every file, so an empty result is not proof of absence.
		if rawState != sourceindex.StateReady || context.raw.Truncated {
			diagnostics.Complete = false
		}
		if state.Degraded {
			diagnostics.Degraded = true
		}
	}
	diagnostics.ZeroHit = diagnostics.Complete && rawTotal == 0 && knowledgeTotal == 0
	return diagnostics
}

func normalizeFindProjects(primary ProjectRequest, projects []ProjectRequest) []ProjectRequest {
	result := []ProjectRequest{primary}
	seen := map[string]bool{primary.ProjectID: true}
	for _, project := range projects {
		project.ProjectID = strings.TrimSpace(project.ProjectID)
		project.ProjectRoot = filepath.Clean(strings.TrimSpace(project.ProjectRoot))
		if project.ProjectID == "" || project.ProjectRoot == "" || seen[project.ProjectID] {
			continue
		}
		seen[project.ProjectID] = true
		result = append(result, project)
	}
	return result
}

func findProjectIDs(projects []ProjectRequest) []string {
	result := make([]string, 0, len(projects))
	for _, project := range projects {
		result = append(result, project.ProjectID)
	}
	return result
}

func defaultFindScope(scope string, projectCount int) string {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope != "" {
		return scope
	}
	if projectCount > 1 {
		return "group"
	}
	return "project"
}

func findMatchedDomain(sources []retrieval.KnowledgeSource, fallback string) string {
	counts := map[string]int{}
	best := strings.TrimSpace(fallback)
	bestCount := 0
	for _, source := range sources {
		parts := strings.Split(filepath.ToSlash(source.Path), "/")
		for index, part := range parts {
			if part == "domains" && index+1 < len(parts) {
				counts[parts[index+1]]++
				if counts[parts[index+1]] > bestCount {
					best = parts[index+1]
					bestCount = counts[parts[index+1]]
				}
				break
			}
		}
	}
	return best
}

func estimateTokens(text string) int {
	runes := len([]rune(text))
	if runes == 0 {
		return 0
	}
	tokens := runes / 4
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}
