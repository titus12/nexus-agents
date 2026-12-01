package knowledgesync

import (
	"errors"
	"context"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nexus-agents/internal/knowledgebase"
	"nexus-agents/internal/knowledgegraph"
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
	Engine    string
	Scope     string
	Reason    string
}

type projectFindContext struct {
	project       ProjectRequest
	profile       Profile
	profileExists bool
	// profileErr is the LoadProfile failure; it stays the legacy fallbackReason when GBrain is skipped.
	profileErr error
	raw           sourceindex.State
	rawHits       []sourceindex.Hit
	termsUsed     int
}

type knowledgeOutcome struct {
	states map[string]knowledgebase.KnowledgeBaseState
	hits   map[string]int
}

func newKnowledgeOutcome(projects []ProjectRequest) *knowledgeOutcome {
	outcome := &knowledgeOutcome{
		states: make(map[string]knowledgebase.KnowledgeBaseState, len(projects)),
		hits:   make(map[string]int, len(projects)),
	}
	for _, project := range projects {
		outcome.states[project.ProjectID] = knowledgebase.KnowledgeBaseState{Engine: "fts5"}
	}
	return outcome
}

func (o *knowledgeOutcome) setAll(engine string, degraded bool, reason string) {
	for projectID := range o.states {
		o.states[projectID] = knowledgebase.KnowledgeBaseState{Engine: engine, Degraded: degraded, Reason: reason}
	}
}

func (o *knowledgeOutcome) setDefaultDegraded(reason string) {
	for projectID, state := range o.states {
		if state.Degraded || state.Reason != "" {
			continue
		}
		o.states[projectID] = knowledgebase.KnowledgeBaseState{Engine: state.Engine, Degraded: true, Reason: reason}
	}
}

func (s *Service) FindKnowledge(
	ctx context.Context,
	primary ProjectRequest,
	projects []ProjectRequest,
	query string,
	options FindOptions,
) (knowledgebase.RetrievalResult, error) {
	if err := validateProjectRequest(primary); err != nil {
		return knowledgebase.RetrievalResult{}, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return knowledgebase.RetrievalResult{}, fmt.Errorf("knowledge query is empty")
	}
	projects = normalizeFindProjects(primary, projects)

	maxTokens := options.MaxTokens
	if maxTokens <= 0 {
		maxTokens = knowledgebase.DefaultRetrieveMaxTokens
	}

	contexts := loadFindContexts(projects)
	s.collectRawHits(ctx, contexts, query)
	rawSection, rawUsedTokens := buildRawHitSection(contexts, rawBudget(maxTokens))
	knowledgeMaxTokens := maxTokens - rawUsedTokens
	if knowledgeMaxTokens < 1 {
		knowledgeMaxTokens = 1
	}

	baseline, err := knowledgebase.Retrieve(primary.ProjectRoot, query, knowledgebase.RetrieveOptions{
		Mode: options.Mode, Limit: options.Limit, MaxTokens: knowledgeMaxTokens,
	})
	if err != nil {
		return knowledgebase.RetrievalResult{}, err
	}
	baseline.Scope = defaultFindScope(options.Scope, len(projects))
	baseline.ProjectIDs = findProjectIDs(projects)

	outcome := newKnowledgeOutcome(projects)
	outcome.hits[primary.ProjectID] = len(baseline.Required) + len(baseline.Optional) + len(baseline.Related)
	markMissingProfiles(outcome, contexts)

	engine := strings.ToLower(strings.TrimSpace(options.Engine))
	if engine == "fts5" {
		baseline.Engine = "fts5"
		outcome.setAll("fts5", false, "")
		outcome.states[primary.ProjectID] = knowledgebase.KnowledgeBaseState{Engine: "fts5"}
		markMissingProfiles(outcome, contexts)
		return finishFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options), nil
	}

	coordinator, ok := s.knowledgeGraph.(knowledgegraph.SearchCoordinator)
	if !ok {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, knowledgegraph.ErrProviderDisabled), nil
	}
	primaryContext := contexts[0]
	if primaryContext.profileErr != nil {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, primaryContext.profileErr), nil
	}
	if !primaryContext.profile.KnowledgeGraph.Enabled {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, knowledgegraph.ErrProviderDisabled), nil
	}

	sourceIDs := make([]string, 0, len(projects))
	searchProjects := make([]ProjectRequest, 0, len(projects))
	for _, context := range contexts {
		if context.profileErr != nil {
			if errors.Is(context.profileErr, ErrProfileNotFound) {
				continue
			}
			return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, context.profileErr), nil
		}
		if !context.profile.KnowledgeGraph.Enabled {
			continue
		}
		sourceIDs = append(sourceIDs, graphSourceID(context.profile, context.project.ProjectID))
		searchProjects = append(searchProjects, context.project)
	}
	sourceIDs = uniqueSorted(sourceIDs)
	if len(sourceIDs) == 0 {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options,
			fmt.Errorf("no GBrain sources are enabled for the project scope")), nil
	}
	normalizedQuery := normalizedGraphSearchQuery(baseline)
	limit := options.Limit
	if limit <= 0 {
		limit = primaryContext.profile.KnowledgeGraph.Query.MaxResults
	}
	if limit <= 0 {
		limit = 20
	}
	timeout := time.Duration(primaryContext.profile.KnowledgeGraph.Query.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	searchContext, cancel := context.WithTimeout(ctx, timeout)
	searchResult, searchErr := coordinator.Search(searchContext, knowledgegraph.GraphSearchQuery{
		Query: normalizedQuery, SourceIDs: sourceIDs, Limit: limit,
	})
	cancel()
	if searchErr != nil {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, searchErr), nil
	}
	documents, err := coordinator.LoadSearchDocuments(findProjectIDs(searchProjects), searchResult.Hits)
	if err != nil {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, err), nil
	}
	if len(documents) == 0 {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options,
			fmt.Errorf("GBrain returned no loadable approved documents")), nil
	}

	contextDocuments := make([]knowledgebase.ContextPackDocument, 0, len(documents))
	for _, document := range documents {
		contextDocuments = append(contextDocuments, knowledgebase.ContextPackDocument{
			KnowledgeSource: knowledgebase.KnowledgeSource{
				ProjectID: document.ProjectID, SourceID: document.SourceID,
				Path: document.CanonicalPath, Title: document.Title,
				Revision: document.Revision, Score: document.Score, Snippet: document.Snippet,
			},
			Content: document.Content,
		})
	}
	contextPack, sources, required, omitted, budget := knowledgebase.BuildContextPack(contextDocuments, knowledgeMaxTokens)
	if len(sources) == 0 {
		return finishDegradedFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options,
			fmt.Errorf("GBrain results exceeded the context budget")), nil
	}
	baseline.Engine = "gbrain"
	baseline.NormalizedQuery = normalizedQuery
	baseline.Sources = sources
	baseline.Required = required
	baseline.Optional = []knowledgebase.KnowledgeContextItem{}
	baseline.Related = []knowledgebase.KnowledgeContextItem{}
	baseline.Omitted = omitted
	baseline.LoadedKnowledgeMarkdown = contextPack
	baseline.TokenBudget = budget
	baseline.MatchedDomain = findMatchedDomain(sources, baseline.MatchedDomain)
	baseline.Reason = fmt.Sprintf("GBrain matched %d approved knowledge documents across %d project sources.", len(sources), len(sourceIDs))
	baseline.Degraded = false
	baseline.FallbackReason = ""
	outcome.setAll("gbrain", false, "")
	markMissingProfiles(outcome, contexts)
	for _, source := range sources {
		outcome.hits[source.ProjectID]++
	}
	log.Printf("[knowledge-find] project=%s engine=gbrain scope=%s projects=%d sources=%d query=%q normalized_query=%q documents=%d tokens=%d/%d",
		primary.ProjectID, baseline.Scope, len(projects), len(sourceIDs), query, normalizedQuery,
		len(sources), budget.UsedTokens, budget.MaxTokens)
	return finishFindResult(baseline, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options), nil
}

func markMissingProfiles(outcome *knowledgeOutcome, contexts []projectFindContext) {
	for _, context := range contexts {
		if context.profileExists {
			continue
		}
		outcome.states[context.project.ProjectID] = knowledgebase.KnowledgeBaseState{
			Engine: "fts5", Degraded: true, Reason: ErrProfileNotFound.Error(),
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
	used := knowledgebase.EstimateTokens(lines[0])
	included := 0
	omitted := 0
	for _, ref := range refs {
		location := fmt.Sprintf("%s:%d-%d", ref.hit.File, ref.hit.StartLine, ref.hit.EndLine)
		if len(contexts) > 1 {
			location = ref.projectID + " · " + location
		}
		block := "### " + location + "\n\n" + strings.TrimSpace(ref.hit.Text)
		tokens := knowledgebase.EstimateTokens(block)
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
		return "## 原文命中\n\n" + note, knowledgebase.EstimateTokens("## 原文命中") + knowledgebase.EstimateTokens(note)
	}
	if included == 0 {
		return "", 0
	}
	if omitted > 0 {
		note := fmt.Sprintf("（原文命中超出 token 上限，已省略 %d 条。）", omitted)
		lines = append(lines, "", note)
		used += knowledgebase.EstimateTokens(note)
	}
	return strings.Join(lines, "\n"), used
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
	result knowledgebase.RetrievalResult,
	contexts []projectFindContext,
	outcome *knowledgeOutcome,
	rawSection string,
	rawUsedTokens int,
	maxTokens int,
	options FindOptions,
) knowledgebase.RetrievalResult {
	return finishFindResultWithDiagnostics(result, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, nil)
}

func finishDegradedFindResult(
	result knowledgebase.RetrievalResult,
	contexts []projectFindContext,
	outcome *knowledgeOutcome,
	rawSection string,
	rawUsedTokens int,
	maxTokens int,
	options FindOptions,
	reason error,
) knowledgebase.RetrievalResult {
	result.Engine = "fts5"
	result.Degraded = true
	if reason != nil {
		result.FallbackReason = reason.Error()
	}
	result.Reason = "GBrain retrieval was unavailable; Nexus returned the project-local FTS5 fallback. " + result.Reason
	outcome.setDefaultDegraded(result.FallbackReason)
	if result.FallbackReason == "" {
		outcome.setDefaultDegraded("GBrain retrieval was unavailable")
	}
	log.Printf("[knowledge-find] engine=fts5 status=degraded query=%q reason=%q", result.Query, result.FallbackReason)
	return finishFindResultWithDiagnostics(result, contexts, outcome, rawSection, rawUsedTokens, maxTokens, options, nil)
}

func finishFindResultWithDiagnostics(
	result knowledgebase.RetrievalResult,
	contexts []projectFindContext,
	outcome *knowledgeOutcome,
	rawSection string,
	rawUsedTokens int,
	maxTokens int,
	options FindOptions,
	notSearched []knowledgebase.NotSearchedProject,
) knowledgebase.RetrievalResult {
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
	if rawSection != "" {
		markdown = markdown + "\n\n" + rawSection
	} else if notice != "" {
		markdown = markdown + "\n\n" + notice
	}
	result.LoadedKnowledgeMarkdown = markdown
	result.TokenBudget = knowledgebase.TokenBudget{
		MaxTokens:  maxTokens,
		UsedTokens: result.TokenBudget.UsedTokens + rawUsedTokens,
	}
	if result.TokenBudget.UsedTokens > maxTokens {
		result.TokenBudget.UsedTokens = maxTokens
	}
	return result
}

func buildFindDiagnostics(contexts []projectFindContext, outcome *knowledgeOutcome, options FindOptions) knowledgebase.RetrievalDiagnostics {
	reason := strings.TrimSpace(options.Reason)
	if reason == "" {
		if len(contexts) > 1 {
			reason = "group-expanded"
		} else {
			reason = "current"
		}
	}
	diagnostics := knowledgebase.RetrievalDiagnostics{
		Searched:    make([]knowledgebase.DiagnosedProject, 0, len(contexts)),
		NotSearched: []knowledgebase.NotSearchedProject{},
		Complete:    true,
	}
	rawTotal, knowledgeTotal := 0, 0
	for _, context := range contexts {
		state := outcome.states[context.project.ProjectID]
		if state.Engine == "" {
			state.Engine = "fts5"
		}
		rawState := context.raw.Status
		if rawState == "" {
			rawState = sourceindex.StateBuilding
		}
		hitCount := knowledgebase.RetrievalHitCounts{
			Raw:       len(context.rawHits),
			Knowledge: outcome.hits[context.project.ProjectID],
		}
		rawTotal += hitCount.Raw
		knowledgeTotal += hitCount.Knowledge
		diagnostics.Searched = append(diagnostics.Searched, knowledgebase.DiagnosedProject{
			ProjectID: context.project.ProjectID,
			Reason:    reason,
			RawIndex: knowledgebase.RawIndexDiagnostic{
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

func findMatchedDomain(sources []knowledgebase.KnowledgeSource, fallback string) string {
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
