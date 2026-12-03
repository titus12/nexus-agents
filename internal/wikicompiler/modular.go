package wikicompiler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultPlanTimeout    = 60 * time.Minute
	defaultDomainTimeout  = 60 * time.Minute
	maxPlanPathsPerDomain = 12
	maxTransientRetries   = 2
)

var domainSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// domainPlan is the domain list OpenWiki proposes during the planning pass.
type domainPlan struct {
	Domains []plannedDomain `json:"domains"`
	// Warnings records model output that was dropped while parsing the plan.
	// They never fail the run; the caller surfaces them with the bundle.
	Warnings []string `json:"-"`
}

type plannedDomain struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Paths   []string `json:"paths"`
}

// compileByDomain generates the knowledge one Domain at a time. A cheap
// planning pass picks the Domains, then each Domain gets its own OpenWiki
// invocation with its own deadline. Finished Domains are cached on disk so a
// retry for the same revision and scan scope only redoes missing Domains.
func (o *OpenWiki) compileByDomain(ctx context.Context, input CompileInput, workspace Workspace, expectedVersion string, retainWorkspace bool) (GeneratedBundle, error) {
	cache := newDomainCache(input, expectedVersion)
	plan, err := o.planDomains(ctx, input, workspace, cache)
	if err != nil {
		return GeneratedBundle{}, err
	}
	total := len(plan.Domains)
	reportProgress(input, 0, total, fmt.Sprintf("已规划 %d 个领域，开始生成", total))
	type domainJob struct {
		index  int
		domain plannedDomain
	}
	var pending []domainJob
	finished := 0
	for index, domain := range plan.Domains {
		if cache.restore(workspace.RepositoryRoot, domain.Slug) {
			finished++
			reportProgress(input, finished, total, fmt.Sprintf("领域 %s 已有缓存结果，跳过 (%d/%d)", domain.Slug, index+1, total))
			continue
		}
		pending = append(pending, domainJob{index: index, domain: domain})
	}
	workers := min(o.domainConcurrency(), len(pending))
	workspaces := make([]Workspace, 0, max(workers, 1))
	workspaces = append(workspaces, workspace)
	for worker := 1; worker < workers; worker++ {
		clone, err := cloneWorkspace(workspace, worker)
		if err != nil {
			return GeneratedBundle{}, err
		}
		workspaces = append(workspaces, clone)
	}
	if workers > 1 {
		log.Printf("[knowledge-sync] generating %d Domains with %d parallel OpenWiki workers", len(pending), workers)
	}
	// Domains are independent, so each worker generates in its own workspace copy
	// (own INSTRUCTIONS.md and openwiki/ tree) and publishes the finished Domain
	// back to the main workspace and the cache. After the first failure no new
	// Domain is started, but running ones finish so their work is cached.
	var (
		mu       sync.Mutex
		progress sync.Mutex
		next     int
		firstErr error
		outputs  = make([]string, total)
		wg       sync.WaitGroup
	)
	report := func(done int, message string) {
		progress.Lock()
		defer progress.Unlock()
		reportProgress(input, done, total, message)
	}
	for _, worker := range workspaces {
		wg.Add(1)
		go func(worker Workspace) {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || next >= len(pending) {
					mu.Unlock()
					return
				}
				job := pending[next]
				next++
				started := finished
				mu.Unlock()
				report(started, fmt.Sprintf("正在生成领域 %s (%d/%d)", job.domain.Slug, job.index+1, total))
				stdout, err := o.generateDomain(ctx, input, worker, plan, job.domain)
				if err == nil {
					err = publishDomain(cache, worker, workspace, job.domain.Slug)
				}
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("domain %s (%d/%d): %w", job.domain.Slug, job.index+1, total, err)
					}
					mu.Unlock()
					return
				}
				outputs[job.index] = stdout
				finished++
				done := finished
				mu.Unlock()
				report(done, fmt.Sprintf("领域 %s 已完成 (%d/%d)", job.domain.Slug, job.index+1, total))
			}
		}(worker)
	}
	wg.Wait()
	if firstErr != nil {
		return GeneratedBundle{}, firstErr
	}
	var output []string
	for _, stdout := range outputs {
		if strings.TrimSpace(stdout) != "" {
			output = append(output, stdout)
		}
	}
	if err := removeStrayDomains(workspace.RepositoryRoot, plan); err != nil {
		return GeneratedBundle{}, err
	}
	if !input.Navigation {
		if err := dedupeDomainAliases(workspace.RepositoryRoot, plan); err != nil {
			return GeneratedBundle{}, err
		}
	}
	files, warnings, err := ReadAndNormalizeOpenWiki(workspace.RepositoryRoot, input.KnowledgeRoot)
	if err != nil {
		return GeneratedBundle{}, err
	}
	warnings = append(append([]string{}, plan.Warnings...), warnings...)
	if input.Navigation {
		if problems := navigationProblems(files, workspace.RepositoryRoot, input.KnowledgeRoot, "", input.ScanManifest); len(problems) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki navigation is invalid: %s", strings.Join(problems, "; "))
		}
		if err := renderNavigationFiles(files, input.KnowledgeRoot); err != nil {
			return GeneratedBundle{}, err
		}
	} else {
		if thin := thinDomainPaths(files, input.KnowledgeRoot); len(thin) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki produced thin Domain pages: %s", strings.Join(thin, ", "))
		}
		if missing := domainAliasRepairPaths(files, input.KnowledgeRoot); len(missing) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki produced Domain pages without bilingual routing aliases: %s", strings.Join(missing, ", "))
		}
	}
	paths := make([]string, 0, len(files))
	for relative := range files {
		paths = append(paths, relative)
	}
	sort.Strings(paths)
	workspaceRoot := ""
	if retainWorkspace {
		workspaceRoot = workspace.Root
	}
	return GeneratedBundle{
		Navigation: input.Navigation, Files: files, Paths: paths, Compiler: "openwiki", Version: expectedVersion,
		WorkspaceRoot: workspaceRoot, Output: bounded(strings.Join(output, "\n"), 16000), Warnings: warnings,
	}, nil
}

func (o *OpenWiki) planDomains(ctx context.Context, input CompileInput, workspace Workspace, cache domainCache) (domainPlan, error) {
	if !input.IgnorePlanCache {
		if plan, ok := cache.loadPlan(); ok {
			return stabilizePlanSlugs(plan, existingDomains(input), input.SourceChanges), nil
		}
	}
	reportProgress(input, 0, 0, "正在规划知识领域")
	timeout := firstPositive(input.Timeout, defaultPlanTimeout)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prompt := planPrompt(existingDomains(input))
	if input.Navigation {
		prompt = "Plan navigation. Read the Step 1 contract in openwiki/INSTRUCTIONS.md, then write only openwiki/PLAN.json."
	}
	result, err := o.Runner.Run(runCtx, workspace.RepositoryRoot, input.Environment, "openwiki", openWikiCodeArgs(input.Model, "--update", prompt)...)
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return domainPlan{}, fmt.Errorf("OpenWiki domain planning timed out after %s: %s", timeout, commandFailureOutput(result, input.Environment))
		}
		return domainPlan{}, fmt.Errorf("OpenWiki domain planning failed: %w: %s", err, commandFailureOutput(result, input.Environment))
	}
	planPath := filepath.Join(workspace.RepositoryRoot, "openwiki", "PLAN.json")
	data, err := os.ReadFile(planPath)
	if err != nil {
		return domainPlan{}, fmt.Errorf("OpenWiki did not write openwiki/PLAN.json: %s", commandFailureOutput(result, input.Environment))
	}
	_ = os.Remove(planPath)
	parse := parseDomainPlan
	if input.Navigation {
		parse = parseNavigationPlan
	}
	plan, err := parse(data, input.ScanManifest)
	if err != nil {
		return domainPlan{}, err
	}
	plan = stabilizePlanSlugs(plan, existingDomains(input), input.SourceChanges)
	if err := cache.savePlan(plan); err != nil {
		return domainPlan{}, err
	}
	return plan, nil
}

func (o *OpenWiki) generateDomain(ctx context.Context, input CompileInput, workspace Workspace, plan domainPlan, domain plannedDomain) (string, error) {
	// Each Domain gets its own contract so the agent cannot fall back to the
	// whole-project "identify capabilities" workflow and write other Domains.
	scoped := input
	scoped.singleDomain = &domain
	if err := WriteInstructions(workspace.RepositoryRoot, BuildInstructions(scoped)); err != nil {
		return "", err
	}
	timeout := firstPositive(input.ModuleTimeout, input.Timeout, defaultDomainTimeout)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prompt := domainPrompt(plan, domain, input.Language)
	if input.Navigation {
		prompt = "Follow the source navigation contract in openwiki/INSTRUCTIONS.md. Write only the navigation frontmatter for this feature at openwiki/domains/" + domain.Slug + "/domain.md."
	}
	result, err := o.runWithRetry(ctx, runCtx, input, workspace, prompt)
	if err != nil {
		return "", describeRunFailure(ctx, runCtx, timeout, "", result, err, input.Environment)
	}
	if err := removeStrayDomains(workspace.RepositoryRoot, plan); err != nil {
		return "", err
	}
	stdout := result.Stdout
	problems, err := o.domainProblems(workspace, input, domain)
	if err != nil {
		return "", err
	}
	if problems.isEmpty() {
		return stdout, nil
	}
	repairPrompt := domainRepairPrompt(problems.thin, problems.aliases, input.Language) + domainStructureRepairPrompt(problems.structure)
	if input.Navigation {
		repairPrompt = navigationRepairPrompt(problems.navigation)
	}
	repair, err := o.runWithRetry(ctx, runCtx, input, workspace, repairPrompt)
	if err != nil {
		return "", describeRunFailure(ctx, runCtx, timeout, " while repairing Domain output", repair, err, input.Environment)
	}
	if err := removeStrayDomains(workspace.RepositoryRoot, plan); err != nil {
		return "", err
	}
	problems, err = o.domainProblems(workspace, input, domain)
	if err != nil {
		return "", err
	}
	if !problems.isEmpty() {
		return "", fmt.Errorf("OpenWiki Domain page is still invalid after one repair pass: %s", problems.describe())
	}
	return strings.TrimSpace(stdout + "\n" + repair.Stdout), nil
}

// runWithRetry retries transient upstream failures (overload, dropped
// connections) a couple of times; deadlines and cancellations are final.
func (o *OpenWiki) runWithRetry(ctx, runCtx context.Context, input CompileInput, workspace Workspace, prompt string) (CommandResult, error) {
	delay := o.RetryDelay
	if delay <= 0 {
		delay = time.Minute
	}
	var result CommandResult
	var err error
	for attempt := 0; attempt <= maxTransientRetries; attempt++ {
		staggerStart(runCtx)
		result, err = o.Runner.Run(runCtx, workspace.RepositoryRoot, input.Environment, "openwiki", openWikiCodeArgs(input.Model, "--update", prompt)...)
		if err == nil || runCtx.Err() != nil || ctx.Err() != nil || attempt == maxTransientRetries || !isTransientRunFailure(result, err) {
			return result, err
		}
		wait := delay * time.Duration(attempt+1)
		log.Printf("[knowledge-sync] openwiki transient failure, retry %d/%d in %s: %s", attempt+1, maxTransientRetries, wait, boundedTail(redactSensitiveOutput(result.Stderr, input.Environment), 300))
		select {
		case <-time.After(wait):
		case <-runCtx.Done():
		}
	}
	return result, err
}

// openWikiStartGap spaces out OpenWiki process launches: every start syncs
// bundled skills into the shared ~/.openwiki directory, and two simultaneous
// starts collide on it (EBUSY on Windows).
var openWikiStartGap = 20 * time.Second

var (
	startMu   sync.Mutex
	startLast time.Time
)

func staggerStart(ctx context.Context) {
	startMu.Lock()
	defer startMu.Unlock()
	if wait := openWikiStartGap - time.Since(startLast); wait > 0 && !startLast.IsZero() {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
	startLast = time.Now()
}

func isTransientRunFailure(result CommandResult, err error) bool {
	text := strings.ToLower(result.Stderr + "\n" + result.Stdout + "\n" + err.Error())
	if strings.TrimSpace(result.Stderr) == "" && strings.TrimSpace(result.Stdout) == "" {
		return true
	}
	for _, marker := range []string{"overloaded", "rate limit", "too many requests", "429", "502", "503", "504", "econnreset", "etimedout", "socket hang up", "terminated", "temporarily", "ebusy", "resource busy"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func describeRunFailure(ctx, runCtx context.Context, timeout time.Duration, suffix string, result CommandResult, err error, environment map[string]string) error {
	output := commandFailureOutput(result, environment)
	switch {
	case runCtx.Err() == context.DeadlineExceeded:
		return fmt.Errorf("OpenWiki timed out after %s%s: %s", timeout, suffix, output)
	case ctx.Err() != nil:
		return fmt.Errorf("OpenWiki run was cancelled%s because the request that started it ended (%v): %s", suffix, ctx.Err(), output)
	default:
		return fmt.Errorf("OpenWiki failed%s: %w: %s", suffix, err, output)
	}
}

// removeStrayDomains deletes Domain directories the agent created outside the
// plan, so one Domain run can never contribute pages for another.
func removeStrayDomains(repositoryRoot string, plan domainPlan) error {
	if err := removeStrayRootEntries(repositoryRoot); err != nil {
		return err
	}
	allowed := make(map[string]bool, len(plan.Domains))
	for _, domain := range plan.Domains {
		allowed[domain.Slug] = true
	}
	root := filepath.Join(repositoryRoot, "openwiki", "domains")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && !allowed[entry.Name()] {
			if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// domainContractVersion is part of the Domain cache key so pages written under
// an older output contract are regenerated instead of resumed.
const domainContractVersion = "structured-v1"

// requiredDomainSections is the fixed outline every Domain page follows. The
// headings are a machine contract and stay in English whatever the prose
// language is, so tools and readers can jump to the same section in any Domain.
var requiredDomainSections = []string{
	"Responsibility and boundary",
	"Entrypoints and state",
	"Constraints",
	"Cross-Domain contracts",
	"Related documents",
	"Change guide",
}

type domainIssues struct {
	thin       []string
	aliases    []string
	structure  []string
	navigation []string
}

func (d domainIssues) isEmpty() bool {
	return len(d.thin) == 0 && len(d.aliases) == 0 && len(d.structure) == 0 && len(d.navigation) == 0
}

// missingDomainSections returns the required headings absent from body, matching
// level-two headings case-insensitively.
func missingDomainSections(body string) []string {
	present := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			present[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "## ")))] = true
		}
	}
	var missing []string
	for _, section := range requiredDomainSections {
		if !present[strings.ToLower(section)] {
			missing = append(missing, section)
		}
	}
	return missing
}

// domainStructureProblems lists Domain pages missing required sections as
// "<path>: <section>, <section>".
func domainStructureProblems(files map[string][]byte, knowledgeRoot, marker string) []string {
	var problems []string
	for relative, data := range files {
		if !isDomainIndexDestination(relative, knowledgeRoot) || !strings.Contains(relative, marker) {
			continue
		}
		_, body, ok := splitFrontmatter(string(data))
		if !ok {
			body = string(data)
		}
		if missing := missingDomainSections(body); len(missing) > 0 {
			problems = append(problems, relative+": "+strings.Join(missing, ", "))
		}
	}
	sort.Strings(problems)
	return problems
}

func domainStructureRepairPrompt(problems []string) string {
	if len(problems) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("\n## Repair Domain page structure\n\n")
	builder.WriteString("Every Domain page must contain these level-two headings, spelled exactly in English and in this order: ")
	builder.WriteString("`## " + strings.Join(requiredDomainSections, "`, `## ") + "`. ")
	builder.WriteString("Keep existing content, move it under the matching heading, and when a section has nothing to say write one line such as \"None found.\" instead of omitting it. Edit the `domain.md` source file, not index.md. Missing sections:\n")
	for _, problem := range problems {
		builder.WriteString("- " + problem + "\n")
	}
	return builder.String()
}

func (d domainIssues) describe() string {
	var parts []string
	if len(d.thin) > 0 {
		parts = append(parts, "too thin (body under 300 characters or directory placeholder): "+strings.Join(d.thin, ", "))
	}
	if len(d.aliases) > 0 {
		parts = append(parts, "missing Chinese or English routing aliases in frontmatter: "+strings.Join(d.aliases, ", "))
	}
	if len(d.structure) > 0 {
		parts = append(parts, "missing required sections: "+strings.Join(d.structure, " | "))
	}
	if len(d.navigation) > 0 {
		parts = append(parts, "invalid navigation: "+strings.Join(d.navigation, " | "))
	}
	return strings.Join(parts, "; ")
}

func (o *OpenWiki) domainProblems(workspace Workspace, input CompileInput, domain plannedDomain) (domainIssues, error) {
	files, _, err := ReadAndNormalizeOpenWiki(workspace.RepositoryRoot, input.KnowledgeRoot)
	if err != nil {
		return domainIssues{}, fmt.Errorf("domain %s output is unreadable: %w", domain.Slug, err)
	}
	marker := "/domains/" + domain.Slug + "/"
	var issues domainIssues
	if input.Navigation {
		issues.navigation = navigationProblems(files, workspace.RepositoryRoot, input.KnowledgeRoot, marker, input.ScanManifest)
		if !domainPageExists(files, marker) {
			return domainIssues{}, fmt.Errorf("OpenWiki did not write the navigation page for %s", domain.Slug)
		}
		return issues, nil
	}
	for _, path := range thinDomainPaths(files, input.KnowledgeRoot) {
		if strings.Contains(path, marker) {
			issues.thin = append(issues.thin, path)
		}
	}
	for _, path := range domainAliasRepairPaths(files, input.KnowledgeRoot) {
		if strings.Contains(path, marker) {
			issues.aliases = append(issues.aliases, path)
		}
	}
	issues.structure = domainStructureProblems(files, input.KnowledgeRoot, marker)
	if !domainPageExists(files, marker) {
		return domainIssues{}, fmt.Errorf("OpenWiki did not write the Domain page for %s", domain.Slug)
	}
	return issues, nil
}

func domainPageExists(files map[string][]byte, marker string) bool {
	for path := range files {
		if strings.Contains(path, marker) {
			return true
		}
	}
	return false
}

func parseDomainPlan(data []byte, manifest []string) (domainPlan, error) {
	var plan domainPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return domainPlan{}, fmt.Errorf("OpenWiki PLAN.json is not valid JSON: %w", err)
	}
	allowed := make(map[string]bool, len(manifest))
	for _, path := range manifest {
		allowed[filepath.ToSlash(path)] = true
	}
	seen := map[string]bool{}
	var domains []plannedDomain
	for _, domain := range plan.Domains {
		domain.Slug = strings.TrimSpace(domain.Slug)
		if !domainSlugPattern.MatchString(domain.Slug) || domain.Slug == "domains" || domain.Slug == "index" || seen[domain.Slug] {
			continue
		}
		seen[domain.Slug] = true
		var paths []string
		for _, path := range domain.Paths {
			path = filepath.ToSlash(strings.TrimSpace(path))
			if len(allowed) == 0 || allowed[path] {
				paths = append(paths, path)
			}
		}
		domain.Paths = paths
		domains = append(domains, domain)
	}
	if len(domains) == 0 {
		return domainPlan{}, fmt.Errorf("OpenWiki PLAN.json contains no usable Domains")
	}
	return domainPlan{Domains: domains}, nil
}

func planPrompt(existing []existingDomain) string {
	var builder strings.Builder
	builder.WriteString("Planning pass only. Do not write any documentation yet. " +
		"Read openwiki/INSTRUCTIONS.md and inspect the repository files it lists, then identify the project's stable core capabilities following the Nexus OKF output contract. " +
		"Write exactly one file, openwiki/PLAN.json, with this shape: " +
		`{"domains":[{"slug":"english-kebab-case","title":"short title","summary":"one sentence","paths":["manifest paths that mainly support this domain"]}]}. ` +
		"Use one domain per distinct capability the evidence supports; there is no fixed count, so include every verified capability and do not pad with overlapping or invented domains. " +
		"Every path must be copied verbatim from the scan manifest. Do not write any other file.")
	writeExistingDomains(&builder, existing)
	return builder.String()
}

func domainPrompt(plan domainPlan, domain plannedDomain, language string) string {
	var others []string
	for _, other := range plan.Domains {
		if other.Slug != domain.Slug {
			others = append(others, other.Slug)
		}
	}
	var builder strings.Builder
	builder.WriteString("Write the documentation for exactly one Domain and nothing else.\n")
	builder.WriteString("Domain slug: " + domain.Slug + "\n")
	if domain.Title != "" {
		builder.WriteString("Title: " + domain.Title + "\n")
	}
	if domain.Summary != "" {
		builder.WriteString("Scope: " + domain.Summary + "\n")
	}
	if len(domain.Paths) > 0 {
		builder.WriteString("Primary source files to read:\n")
		for _, path := range domain.Paths {
			builder.WriteString("- " + path + "\n")
		}
	}
	builder.WriteString("Follow the Nexus OKF output contract in openwiki/INSTRUCTIONS.md. ")
	builder.WriteString("Create openwiki/domains/" + domain.Slug + "/domain.md (supporting files only inside that same directory). ")
	builder.WriteString("Do not create or edit any other Domain directory or any file outside openwiki/domains/" + domain.Slug + "/. ")
	if len(others) > 0 {
		builder.WriteString("Other planned Domains you may link to as ../<slug>/domain.md: " + strings.Join(others, ", ") + ". ")
	}
	if strings.TrimSpace(language) != "" {
		builder.WriteString("Write prose in " + language + ". ")
	}
	builder.WriteString("Keep the page to roughly 3-6 KB: focus on boundaries, evidence-backed constraints, cross-Domain contracts, links to existing requirement/implementation/ADR documents, and change/verification guidance rather than retelling the code. Cite evidence for every constraint or design reason, and label guesses as Inferred. ")
	builder.WriteString("Structure the page with exactly these level-two headings in this order, spelled in English: `## " + strings.Join(requiredDomainSections, "`, `## ") + "`. ")
	builder.WriteString("Include routing aliases in both Chinese and English. Do not answer with a plan only.")
	return builder.String()
}

func reportProgress(input CompileInput, done, total int, message string) {
	if input.Progress != nil {
		input.Progress(done, total, message)
	}
}

// firstPositive returns the first positive duration, or zero.
func firstPositive(values ...time.Duration) time.Duration {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// domainCache stores finished Domain directories and the plan for one
// revision/scan scope so a retry can resume instead of starting over.
type domainCache struct {
	root string
}

func newDomainCache(input CompileInput, version string) domainCache {
	if strings.TrimSpace(input.DataRoot) == "" || strings.TrimSpace(input.ProjectID) == "" {
		return domainCache{}
	}
	manifest := append([]string(nil), input.ScanManifest...)
	sort.Strings(manifest)
	topics := append([]string(nil), input.RequiredTopics...)
	sort.Strings(topics)
	digest := sha256.New()
	if input.Navigation {
		digest.Write([]byte(navigationContractVersion + "\x00"))
	}
	for _, part := range []string{version, domainContractVersion, input.Revision, input.Language, input.Model, input.AdditionalInstructions, strings.Join(topics, "\n"), strings.Join(manifest, "\n")} {
		digest.Write([]byte(part))
		digest.Write([]byte{0})
	}
	key := hex.EncodeToString(digest.Sum(nil))[:16]
	base := filepath.Join(input.DataRoot, safeWorkspaceID(input.ProjectID), "openwiki-cache")
	// Only the current scope is resumable; drop stale scopes.
	if entries, err := os.ReadDir(base); err == nil {
		for _, entry := range entries {
			if entry.Name() != key {
				_ = os.RemoveAll(filepath.Join(base, entry.Name()))
			}
		}
	}
	return domainCache{root: filepath.Join(base, key)}
}

func (c domainCache) loadPlan() (domainPlan, bool) {
	if c.root == "" {
		return domainPlan{}, false
	}
	data, err := os.ReadFile(filepath.Join(c.root, "plan.json"))
	if err != nil {
		return domainPlan{}, false
	}
	var plan domainPlan
	if json.Unmarshal(data, &plan) != nil || len(plan.Domains) == 0 {
		return domainPlan{}, false
	}
	return plan, true
}

func (c domainCache) savePlan(plan domainPlan) error {
	if c.root == "" {
		return nil
	}
	if err := os.MkdirAll(c.root, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.root, "plan.json"), data, 0o644)
}

func (c domainCache) domainDir(slug string) string {
	return filepath.Join(c.root, "domains", slug)
}

// restore copies a cached Domain directory into the workspace.
func (c domainCache) restore(repositoryRoot, slug string) bool {
	if c.root == "" {
		return false
	}
	source := c.domainDir(slug)
	if _, err := os.Stat(filepath.Join(source, "domain.md")); err != nil {
		return false
	}
	return copyTree(source, filepath.Join(repositoryRoot, "openwiki", "domains", slug)) == nil
}

func (c domainCache) save(repositoryRoot, slug string) error {
	if c.root == "" {
		return nil
	}
	_ = os.RemoveAll(c.domainDir(slug))
	return copyTree(filepath.Join(repositoryRoot, "openwiki", "domains", slug), c.domainDir(slug))
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func domainSectionList() string {
	return "`## " + strings.Join(requiredDomainSections, "`, `## ") + "`"
}

const maxDomainConcurrency = 4

// domainConcurrency is how many Domains are generated at once. The environment
// variable NEXUS_OPENWIKI_DOMAIN_CONCURRENCY overrides the configured value.
func (o *OpenWiki) domainConcurrency() int {
	workers := o.DomainConcurrency
	if value := strings.TrimSpace(os.Getenv("NEXUS_OPENWIKI_DOMAIN_CONCURRENCY")); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			workers = parsed
		}
	}
	return min(max(workers, 1), maxDomainConcurrency)
}

// cloneWorkspace copies the main workspace so a parallel worker can run
// OpenWiki without sharing files with the others.
func cloneWorkspace(workspace Workspace, worker int) (Workspace, error) {
	root := filepath.Join(workspace.Root, fmt.Sprintf("worker-%d", worker))
	repositoryRoot := filepath.Join(root, "repository")
	if err := os.RemoveAll(root); err != nil {
		return Workspace{}, err
	}
	if err := copyTree(workspace.RepositoryRoot, repositoryRoot); err != nil {
		return Workspace{}, fmt.Errorf("clone workspace for worker %d: %w", worker, err)
	}
	return Workspace{Root: root, RepositoryRoot: repositoryRoot}, nil
}

// publishDomain stores a finished Domain in the cache and, when it was
// generated in a worker copy, moves it into the main workspace.
func publishDomain(cache domainCache, from, main Workspace, slug string) error {
	if err := cache.save(from.RepositoryRoot, slug); err != nil {
		return err
	}
	if from.RepositoryRoot == main.RepositoryRoot {
		return nil
	}
	destination := filepath.Join(main.RepositoryRoot, "openwiki", "domains", slug)
	if err := os.RemoveAll(destination); err != nil {
		return err
	}
	return copyTree(filepath.Join(from.RepositoryRoot, "openwiki", "domains", slug), destination)
}

// removeStrayRootEntries deletes everything OpenWiki wrote directly under
// openwiki/ besides Domains: its default quickstart.md, planning scratch files,
// and category directories. Project knowledge is domains-only, and a stray
// page would otherwise be promoted into a pseudo-Domain that has no routing
// aliases and fails validation.
func removeStrayRootEntries(repositoryRoot string) error {
	root := filepath.Join(repositoryRoot, "openwiki")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case entry.IsDir() && name == "domains":
		case !entry.IsDir() && (name == "INSTRUCTIONS.md" || name == "index.md" || !strings.EqualFold(filepath.Ext(name), ".md")):
		default:
			if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
