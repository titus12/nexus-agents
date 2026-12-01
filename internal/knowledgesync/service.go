package knowledgesync

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/knowledgebase"
	"nexus-agents/internal/knowledgegraph"
	"nexus-agents/internal/sourceindex"
	"nexus-agents/internal/wikicompiler"
)

var ErrProjectSyncBusy = errors.New("knowledge synchronization is already running for this project")
var ErrOpenWikiBusy = errors.New("OpenWiki generation is already running")

type OpenWikiBusyError struct {
	ActiveProjectID string
}

func (e *OpenWikiBusyError) Error() string {
	return fmt.Sprintf("OpenWiki generation is already running for project %s", e.ActiveProjectID)
}

func (e *OpenWikiBusyError) Is(target error) bool {
	return target == ErrOpenWikiBusy
}

type ServiceOptions struct {
	Store          *StateStore
	Git            GitRunner
	Compiler       wikicompiler.Provider
	Discovery      DiscoveryClient
	CodeGraph      CodeGraphClient
	Graphify       StructureGraphClient
	External       ExternalSourceClient
	ExportRoot     func(projectID string) string
	KnowledgeGraph knowledgegraph.SyncCoordinator
	SourceIndexDir string
}

type Service struct {
	store                 *StateStore
	git                   GitRunner
	compiler              wikicompiler.Provider
	discovery             DiscoveryClient
	codeGraph             CodeGraphClient
	graphify              StructureGraphClient
	external              ExternalSourceClient
	exportRoot            func(projectID string) string
	knowledgeGraph        knowledgegraph.SyncCoordinator
	sourceIndexDir        string
	sourceIndexMu         sync.Mutex
	sourceIndexes         map[string]*sourceindex.Index
	mu                    sync.Mutex
	globalKnowledgeMu     sync.Mutex
	running               map[string]bool
	openWikiProjectID     string
	activeInitializations map[string]*activeInitialization
}

type activeInitialization struct {
	cancel   context.CancelFunc
	done     chan struct{}
	commitMu sync.Mutex
}

type ProjectRequest struct {
	ProjectID   string `json:"projectId"`
	ProjectRoot string `json:"projectRoot"`
}

type InitializeRequest struct {
	ProjectRequest
	Mode               string              `json:"mode"`
	ModelID            string              `json:"modelId,omitempty"`
	ExternalReferences []ExternalReference `json:"externalReferences"`
	Scheduled          bool                `json:"-"`
}

const defaultOpenWikiModelID = "gpt-6-luna"

type SyncResult struct {
	State    KnowledgeSyncState `json:"state"`
	Run      SyncRun            `json:"run"`
	Proposal *KnowledgeProposal `json:"proposal,omitempty"`
	Message  string             `json:"message"`
}

func NewService(options ServiceOptions) *Service {
	if options.Store == nil {
		options.Store = NewStateStore("")
	}
	if options.Git == nil {
		options.Git = ExecGitRunner{}
	}
	if options.Compiler == nil {
		options.Compiler = wikicompiler.NewOpenWiki()
	}
	if options.Discovery == nil {
		options.Discovery = NewEnvironmentDiscoveryClient()
	}
	if options.External == nil {
		options.External = NewEnvironmentExternalSourceClient()
	}
	if options.CodeGraph == nil {
		options.CodeGraph = NewCodeGraphCLI()
	}
	if options.Graphify == nil {
		options.Graphify = NewGraphifyCLI()
	}
	if strings.TrimSpace(options.SourceIndexDir) == "" {
		options.SourceIndexDir = DefaultSourceIndexRoot()
	}
	return &Service{
		store: options.Store, git: options.Git, compiler: options.Compiler,
		discovery: options.Discovery, codeGraph: options.CodeGraph, graphify: options.Graphify,
		external: options.External,
		sourceIndexDir: options.SourceIndexDir, sourceIndexes: map[string]*sourceindex.Index{},
		exportRoot: options.ExportRoot, knowledgeGraph: options.KnowledgeGraph,
		running: map[string]bool{}, activeInitializations: map[string]*activeInitialization{},
	}
}

func (s *Service) Store() *StateStore {
	return s.store
}

func (s *Service) Profile(projectRoot string) (Profile, error) {
	return LoadProfile(projectRoot)
}

func (s *Service) SaveProfile(projectRoot string, profile Profile) error {
	return SaveProfile(projectRoot, profile)
}

func (s *Service) DiscoverPolicy(ctx context.Context, request ProjectRequest) (ScanPolicyProposal, error) {
	if err := validateProjectRequest(request); err != nil {
		return ScanPolicyProposal{}, err
	}
	started := time.Now()
	proposal, err := DiscoverPolicy(ctx, request.ProjectRoot, s.git, s.discovery, s.codeGraph)
	if err != nil {
		log.Printf("[knowledge-sync] discovery project=%s status=failed duration_ms=%d error=%q", request.ProjectID, time.Since(started).Milliseconds(), boundedText(err.Error(), 500))
		return ScanPolicyProposal{}, err
	}
	log.Printf("[knowledge-sync] discovery project=%s status=succeeded duration_ms=%d revision=%s files=%d rules=%d ai_refined=%t warnings=%d", request.ProjectID, time.Since(started).Milliseconds(), proposal.Revision, proposal.Inventory.TrackedFiles, len(proposal.Rules), proposal.AIRefined, len(proposal.Warnings))
	return proposal, nil
}

func (s *Service) Status(projectID string) (KnowledgeSyncState, error) {
	return s.store.LoadState(projectID)
}

func (s *Service) Runs(projectID string) ([]SyncRun, error) {
	return s.store.ListRuns(projectID)
}

// refreshStructureGraph refreshes the project structure graph when the project
// selected Graphify. Refresh failures never fail the knowledge sync run.
func (s *Service) refreshStructureGraph(ctx context.Context, request ProjectRequest, profile Profile, run *SyncRun) []string {
	if run == nil || !profile.UsesGraphify() || s.graphify == nil || ctx.Err() != nil {
		return nil
	}
	// The run context makes a cancelled sync stop the refresh instead of waiting out graphifyTimeout.
	refreshContext, cancel := context.WithTimeout(ctx, graphifyTimeout)
	defer cancel()
	status, err := s.graphify.Refresh(refreshContext, request.ProjectRoot)
	if err != nil {
		warning := "Graphify refresh failed: " + boundedText(err.Error(), 500)
		run.Warnings = append(run.Warnings, warning)
		log.Printf("[knowledge-sync] graphify refresh project=%s status=failed error=%q", request.ProjectID, boundedText(err.Error(), 500))
		return []string{warning}
	}
	log.Printf("[knowledge-sync] graphify refresh project=%s status=refreshed version=%s graph=%s refreshed_at=%s",
		request.ProjectID, status.Version, status.GraphPath, status.RefreshedAt)
	return nil
}

func (s *Service) recordRunStage(run *SyncRun, stage SyncStage, progress int) {
	if run == nil {
		return
	}
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	if run.Stage != stage {
		run.StageMessage = ""
	}
	run.Stage = stage
	run.Progress = progress
	run.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.store.SaveRun(*run); err != nil {
		log.Printf("[knowledge-sync] run progress project=%s run=%s stage=%s status=save_failed error=%q", run.ProjectID, run.ID, stage, boundedText(err.Error(), 500))
		return
	}
	log.Printf("[knowledge-sync] run progress project=%s run=%s kind=%s stage=%s progress=%d", run.ProjectID, run.ID, run.Kind, stage, progress)
}

func (s *Service) Proposals(projectID string) ([]KnowledgeProposal, error) {
	return s.store.ListProposals(projectID)
}

func (s *Service) Proposal(projectID, proposalID string) (KnowledgeProposal, error) {
	return s.store.LoadProposal(projectID, proposalID)
}

func (s *Service) AdoptExisting(ctx context.Context, request ProjectRequest) (SyncResult, error) {
	release, err := s.acquire(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer release()
	if err := validateProjectRequest(request); err != nil {
		return SyncResult{}, err
	}
	gitState, err := ReadGitState(ctx, s.git, request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	validation, err := knowledgebase.Validate(request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	hash, err := knowledgeHash(request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	profileHash, _ := ProfileHash(profile)
	now := time.Now().Format(time.RFC3339)
	state := KnowledgeSyncState{
		ProjectID: request.ProjectID, ProjectRoot: filepath.Clean(request.ProjectRoot),
		Branch: gitState.Branch, LastProcessedCommit: gitState.Head, LastKnowledgeHash: hash,
		LastCheckedAt: now, LastSuccessfulAt: now, Status: StatusReady,
		CompilerVersion: profile.OpenWiki.Version, ProfileHash: profileHash,
	}
	run := SyncRun{
		ID: newRunID(request.ProjectID, "adopt"), ProjectID: request.ProjectID, Kind: "adopt",
		Status: "succeeded", Branch: gitState.Branch, TargetRevision: gitState.Head,
		Warnings: validationWarnings(validation), StartedAt: now, EndedAt: now,
	}
	if err := s.store.SaveState(state); err != nil {
		return SyncResult{}, err
	}
	if err := s.store.SaveRun(run); err != nil {
		return SyncResult{}, err
	}
	_ = s.export(request.ProjectID, request.ProjectRoot)
	s.queueKnowledgeGraph(profile, request, gitState.Branch, gitState.Head)
	return SyncResult{State: state, Run: run, Message: "Existing knowledge base adopted without file changes."}, nil
}

// ManifestArgvEstimate approximates the characters a path list adds to a
// subprocess command line (path plus separator), used to diagnose argv limits.
func ManifestArgvEstimate(paths []string) int {
	total := 0
	for _, value := range paths {
		total += len(value) + 1
	}
	return total
}

func manifestRunMetadata(mode string, files, chars, dropped, changed, delta int, base string) json.RawMessage {
	payload := map[string]any{
		"manifestMode":    mode,
		"manifestFiles":   files,
		"manifestChars":   chars,
		"manifestDropped": dropped,
		"changedFiles":    changed,
		"deltaFiles":      delta,
		"baseRevision":    base,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return data
}

func pathSet(paths []string) map[string]bool {
	set := make(map[string]bool, len(paths))
	for _, value := range paths {
		if value != "" {
			set[value] = true
		}
	}
	return set
}

func uniquePathList(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	result := make([]string, 0, len(paths))
	for _, value := range paths {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func filterPathList(paths []string, allowed map[string]bool) []string {
	result := make([]string, 0, len(paths))
	for _, value := range paths {
		if allowed[value] {
			result = append(result, value)
		}
	}
	return uniquePathList(result)
}

func scopedDeletedSourceManifest(existing map[string][]byte, changes []wikicompiler.SourcePathChange, included map[string]bool, changedPaths []string) ([]string, bool) {
	if len(existing) == 0 || len(changes) == 0 {
		return nil, false
	}

	referencedChanges := make([]bool, len(changes))
	manifest := append([]string(nil), changedPaths...)
	supportingPaths := 0
	for relative, content := range existing {
		relative = normalizeRelativePath(relative)
		if !isDomainKnowledgeDocument(relative) {
			continue
		}
		for index, change := range changes {
			if !containsRemovedSourcePath(string(content), []wikicompiler.SourcePathChange{change}) {
				continue
			}
			referencedChanges[index] = true
			liveReferences := 0
			for _, sourcePath := range sourceReferencePaths(content) {
				if included[sourcePath] {
					manifest = append(manifest, sourcePath)
					liveReferences++
				}
			}
			if liveReferences == 0 {
				return nil, false
			}
			supportingPaths += liveReferences
		}
	}
	for _, referenced := range referencedChanges {
		if !referenced {
			return nil, false
		}
	}
	if supportingPaths == 0 {
		return nil, false
	}
	return uniquePathList(manifest), true
}

func isDomainKnowledgeDocument(relative string) bool {
	prefix := DefaultKnowledgeRoot + "/domains/"
	if !strings.HasPrefix(relative, prefix) || !strings.EqualFold(filepath.Ext(relative), ".md") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(relative, prefix), "/")
	return len(parts) >= 2 && parts[0] != "" && parts[len(parts)-1] != ""
}

func syncFailureBackoff(failures int) time.Duration {
	switch failures {
	case 1:
		return 30 * time.Minute
	case 2:
		return 2 * time.Hour
	default:
		return 6 * time.Hour
	}
}

func resetSyncFailures(state *KnowledgeSyncState) {
	state.ConsecutiveFailures = 0
	state.NextRetryAt = ""
}

func recordSyncFailure(state *KnowledgeSyncState) {
	state.ConsecutiveFailures++
	if state.ConsecutiveFailures >= MaxConsecutiveSyncFailures {
		state.Status = StatusBlocked
		state.NextRetryAt = ""
		return
	}
	state.Status = StatusFailed
	state.NextRetryAt = time.Now().Add(syncFailureBackoff(state.ConsecutiveFailures)).Format(time.RFC3339)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (s *Service) InitializePreview(ctx context.Context, request InitializeRequest) (SyncResult, error) {
	runCtx, active, release, err := s.acquireInitialization(ctx, request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer release()
	if err := s.cancelOrphanedInitializations(request.ProjectID); err != nil {
		return SyncResult{}, err
	}
	return s.compilePreviewWithLocks(runCtx, request, false, active)
}

func (s *Service) CheckAndEnrich(ctx context.Context, request InitializeRequest) (SyncResult, error) {
	return s.compilePreview(ctx, request, true)
}

func (s *Service) compilePreview(ctx context.Context, request InitializeRequest, update bool) (result SyncResult, returnErr error) {
	release, err := s.acquire(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer release()
	releaseOpenWiki, err := s.acquireOpenWiki(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer releaseOpenWiki()
	return s.compilePreviewWithLocks(ctx, request, update, nil)
}

func (s *Service) compilePreviewWithLocks(ctx context.Context, request InitializeRequest, update bool, active *activeInitialization) (result SyncResult, returnErr error) {
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	if err := validateProjectRequest(request.ProjectRequest); err != nil {
		return SyncResult{}, err
	}
	modelID := request.ModelID
	switch modelID {
	case "":
		modelID = defaultOpenWikiModelID
	case "local":
		modelID = ""
	case defaultOpenWikiModelID:
	default:
		return SyncResult{}, fmt.Errorf("unsupported OpenWiki model override %q", request.ModelID)
	}
	if len(request.ExternalReferences) > MaxExternalReferences {
		return SyncResult{}, fmt.Errorf("external references exceed %d", MaxExternalReferences)
	}
	started := time.Now()
	runKind := map[bool]string{true: "enrich", false: "initialize"}[update]
	if request.Scheduled {
		runKind = "scheduled-enrich"
	}
	run := SyncRun{
		ID:        newRunID(request.ProjectID, runKind),
		ProjectID: request.ProjectID,
		Kind:      runKind,
		Status:    "running", Stage: StagePreparing, Progress: 2,
		RequestedModel: modelID,
		StartedAt:      started.Format(time.RFC3339), UpdatedAt: started.Format(time.RFC3339), Warnings: []string{},
	}
	if !request.Scheduled {
		if update {
			run.Kind = "enrich"
		} else {
			run.Kind = "initialize"
		}
	}
	state, _ := s.store.LoadState(request.ProjectID)
	state.ProjectID = request.ProjectID
	state.ProjectRoot = filepath.Clean(request.ProjectRoot)
	state.LastCheckedAt = run.StartedAt
	state.LastError = ""
	state.Status = StatusChecking
	_ = s.store.SaveState(state)
	s.recordRunStage(&run, StagePreparing, 2)
	commitLocked := false
	defer func() {
		if returnErr != nil {
			cancelled := errors.Is(ctx.Err(), context.Canceled)
			if cancelled {
				run.Status = "cancelled"
				run.ReasonCode = "cancelled"
				run.Reason = "Initialization was replaced by a newer request."
				run.Error = ""
				run.EndedAt = time.Now().Format(time.RFC3339)
				s.recordRunStage(&run, StageCancelled, run.Progress)
				state.LastError = ""
				if state.Status == StatusChecking {
					if state.LastProcessedCommit == "" {
						state.Status = StatusUninitialized
					} else {
						state.Status = StatusReady
					}
				}
				_ = s.store.SaveRun(run)
				_ = s.store.SaveState(state)
				log.Printf("[knowledge-sync] compile project=%s run=%s kind=%s status=cancelled stage=%s duration_ms=%d", request.ProjectID, run.ID, run.Kind, run.Stage, time.Since(started).Milliseconds())
			} else {
				run.Status = "failed"
				run.Error = boundedText(returnErr.Error(), 2000)
				run.EndedAt = time.Now().Format(time.RFC3339)
				s.recordRunStage(&run, StageFailed, run.Progress)
				state.LastAttemptedCommit = firstNonEmpty(run.TargetRevision, state.LastAttemptedCommit)
				state.LastError = run.Error
				recordSyncFailure(&state)
				_ = s.store.SaveRun(run)
				_ = s.store.SaveState(state)
				log.Printf("[knowledge-sync] compile project=%s run=%s kind=%s status=failed stage=%s duration_ms=%d failures=%d next_retry=%s error=%q", request.ProjectID, run.ID, run.Kind, run.Stage, time.Since(started).Milliseconds(), state.ConsecutiveFailures, state.NextRetryAt, run.Error)
			}
		}
		if commitLocked {
			active.commitMu.Unlock()
		}
	}()

	s.recordRunStage(&run, StageLoadingProfile, 8)
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	s.recordRunStage(&run, StageReadingGit, 15)
	gitState, err := ReadGitState(ctx, s.git, request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	run.Branch = gitState.Branch
	run.TargetRevision = gitState.Head
	s.recordRunStage(&run, StageScanningRepository, 25)
	inventoryCodeGraph := s.codeGraph
	if request.Scheduled || !profile.UsesCodeGraph() {
		inventoryCodeGraph = nil
	}
	inventory, err := BuildInventory(ctx, request.ProjectRoot, s.git, inventoryCodeGraph, profile.Scan)
	if err != nil {
		return SyncResult{}, err
	}
	allPaths := make([]string, 0, len(inventory.Files))
	for _, file := range inventory.Files {
		allPaths = append(allPaths, file.Path)
	}
	includedAll := IncludedPaths(profile, allPaths)
	includedSet := pathSet(includedAll)
	baseRevision := state.LastProcessedCommit
	var existingKnowledge map[string][]byte
	if update {
		if request.Scheduled {
			existingKnowledge, err = readCommittedExistingKnowledge(ctx, s.git, request.ProjectRoot, gitState.Head)
		} else {
			existingKnowledge, err = readExistingKnowledge(request.ProjectRoot)
		}
		if err != nil {
			return SyncResult{}, err
		}
	}

	manifestMode := "full"
	manifestLimit := profile.Scan.Limits.MaxFilesPerRun
	manifestCandidates := includedAll
	changedFiles := 0
	deltaFiles := 0
	deltaChanged := []string(nil)
	affectedNavigationPaths := []string(nil)
	var exactRenames map[string]string
	removedIncludedPaths := []string(nil)
	sourcePathChanges := []wikicompiler.SourcePathChange(nil)
	repairFallback := false
	var impact CodeGraphImpact
	impactAvailable := false
	s.recordRunStage(&run, StagePreparingKnowledge, 38)

	if update && baseRevision != "" && baseRevision != gitState.Head {
		changes, diffErr := DiffCommitted(ctx, s.git, request.ProjectRoot, baseRevision, gitState.Head)
		switch {
		case errors.Is(diffErr, ErrGitBaseMissing):
			manifestMode = "full_base_missing"
			run.Warnings = append(run.Warnings, "The previous base revision is unavailable; a full manifest will be generated.")
		case diffErr != nil:
			return SyncResult{}, diffErr
		default:
			exactRenames = exactNavigationRenames(changes, includedSet)
			manifestMode = "delta"
			manifestLimit = profile.Scan.Limits.MaxFilesPerUpdate
			if manifestLimit <= 0 {
				manifestLimit = DefaultMaxFilesPerUpdate
			}
			deletedPaths := make([]string, 0)
			for _, change := range changes {
				if strings.HasPrefix(change.Status, "D") {
					deletedPaths = append(deletedPaths, change.Path)
				}
				if strings.HasPrefix(change.Status, "R") {
					deletedPaths = append(deletedPaths, change.OldPath)
				}
			}
			extensions := EffectiveExtensions(profile)
			deletedCandidates := make([]string, 0, len(deletedPaths))
			for _, deletedPath := range deletedPaths {
				if ExtensionAllowed(extensions, filepath.Ext(deletedPath)) {
					deletedCandidates = append(deletedCandidates, deletedPath)
				}
			}
			removedIncludedPaths = IncludedPaths(profile, deletedCandidates)
			for _, change := range changes {
				if includedSet[change.Path] {
					deltaChanged = append(deltaChanged, change.Path)
				}
			}
			deltaChanged = uniquePathList(deltaChanged)
			if len(removedIncludedPaths) > 0 {
				repairFallback = true
				changedFiles = len(removedIncludedPaths) + len(deltaChanged)
				removedSet := pathSet(removedIncludedPaths)
				renameTargets := make(map[string]string)
				for _, change := range changes {
					if strings.HasPrefix(change.Status, "R") && removedSet[change.OldPath] && includedSet[change.Path] {
						renameTargets[change.OldPath] = change.Path
					}
				}
				for _, oldPath := range removedIncludedPaths {
					sourceChange := wikicompiler.SourcePathChange{From: oldPath}
					sourceChange.To = renameTargets[oldPath]
					sourcePathChanges = append(sourcePathChanges, sourceChange)
				}
				scopedManifest, canScope := scopedDeletedSourceManifest(existingKnowledge, sourcePathChanges, includedSet, deltaChanged)
				updateLimit := profile.Scan.Limits.MaxFilesPerUpdate
				if updateLimit <= 0 {
					updateLimit = DefaultMaxFilesPerUpdate
				}
				if canScope && len(scopedManifest) <= updateLimit {
					manifestMode = "delta_deleted_included_scoped"
					manifestLimit = updateLimit
					manifestCandidates = scopedManifest
					run.Warnings = append(run.Warnings, fmt.Sprintf(
						"%d deleted or renamed included paths detected; using a scoped manifest of %d changed and referenced source files.",
						len(removedIncludedPaths), len(scopedManifest),
					))
				} else {
					manifestMode = "full_deleted_included"
					manifestLimit = profile.Scan.Limits.MaxFilesPerRun
					manifestCandidates = includedAll
					run.Warnings = append(run.Warnings, fmt.Sprintf(
						"%d deleted or renamed included paths detected; using the full committed snapshot because affected KnowledgeBase references could not be safely scoped.",
						len(removedIncludedPaths),
					))
				}
			} else {
				changedFiles = len(deltaChanged)
			}
			if !repairFallback && changedFiles == 0 {
				now := time.Now().Format(time.RFC3339)
				state.ProjectID = request.ProjectID
				state.ProjectRoot = filepath.Clean(request.ProjectRoot)
				state.Branch = gitState.Branch
				state.LastAttemptedCommit = gitState.Head
				state.LastProcessedCommit = gitState.Head
				state.LastSuccessfulAt = now
				state.LastCheckedAt = now
				state.LastKnowledgeHash, _ = knowledgeHash(request.ProjectRoot)
				state.LastError = ""
				state.Status = StatusUpToDate
				resetSyncFailures(&state)
				run.Status = "succeeded"
				run.ReasonCode = "no_included_delta"
				run.Reason = "No included source files changed; the knowledge baseline advanced without OpenWiki."
				run.EndedAt = now
				run.Metadata = manifestRunMetadata("delta-noop", 0, 0, 0, 0, 0, baseRevision)
				s.recordRunStage(&run, StageCompleted, 100)
				s.refreshStructureGraph(ctx, request.ProjectRequest, profile, &run)
				if err := s.store.SaveRun(run); err != nil {
					return SyncResult{}, err
				}
				if err := s.store.SaveState(state); err != nil {
					return SyncResult{}, err
				}
				_ = s.export(request.ProjectID, request.ProjectRoot)
				return SyncResult{State: state, Run: run, Message: "No included source changes; knowledge baseline advanced."}, nil
			}
			if strings.HasPrefix(manifestMode, "delta") && changedFiles > manifestLimit {
				return SyncResult{}, fmt.Errorf("delta change set exceeds scan.limits.maxFilesPerUpdate (%d > %d); split the commit or raise the limit", changedFiles, manifestLimit)
			}
			if !repairFallback {
				manifestCandidates = deltaChanged
			}
			if !repairFallback && !request.Scheduled && profile.UsesCodeGraph() && profile.CodeGraph.Enabled && s.codeGraph != nil {
				s.recordRunStage(&run, StageAnalyzingCodeGraph, 45)
				if resolvedImpact, impactErr := s.codeGraph.Impact(request.ProjectRoot, deltaChanged, profile.CodeGraph.ImpactDepth); impactErr == nil {
					impact = resolvedImpact
					impactAvailable = true
					extra := append(append(append(append([]string{}, impact.Routes...), impact.Callers...), impact.Callees...), impact.Tests...)
					manifestCandidates = uniquePathList(append(append([]string{}, deltaChanged...), filterPathList(extra, includedSet)...))
				} else {
					run.Warnings = append(run.Warnings, "CodeGraph impact analysis failed: "+boundedText(impactErr.Error(), 500))
				}
			}
			deltaFiles = len(manifestCandidates)
		}
	}

	manifest := []string(nil)
	manifestDropped := 0
	if strings.HasPrefix(manifestMode, "delta") {
		affectedNavigationPaths = append(append([]string{}, deltaChanged...), removedIncludedPaths...)
		manifestCandidates = uniquePathList(append(manifestCandidates, affectedNavigationReferences(existingKnowledge, affectedNavigationPaths, includedSet)...))
		manifest = append(manifest, deltaChanged...)
		remaining := manifestLimit - len(manifest)
		if remaining > 0 {
			changedSet := pathSet(deltaChanged)
			extras := make([]string, 0, len(manifestCandidates))
			for _, candidate := range manifestCandidates {
				if !changedSet[candidate] {
					extras = append(extras, candidate)
				}
			}
			extras, _ = LimitManifest(profile, extras, remaining)
			manifest = append(manifest, extras...)
		}
		manifestDropped = len(manifestCandidates) - len(manifest)
	} else {
		manifest, manifestDropped = LimitManifest(profile, manifestCandidates, manifestLimit)
	}
	if manifestDropped > 0 {
		limitName := "scan.limits.maxFilesPerRun"
		if strings.HasPrefix(manifestMode, "delta") {
			limitName = "scan.limits.maxFilesPerUpdate"
		}
		run.Warnings = append(run.Warnings, fmt.Sprintf("%s truncated the manifest: kept %d highest-priority files, dropped %d", limitName, len(manifest), manifestDropped))
	}
	run.Warnings = append(run.Warnings, ProfileWarnings(profile)...)
	manifestChars := ManifestArgvEstimate(manifest)
	run.Metadata = manifestRunMetadata(manifestMode, len(manifest), manifestChars, manifestDropped, changedFiles, deltaFiles, baseRevision)
	state.ProjectID = request.ProjectID
	state.ProjectRoot = filepath.Clean(request.ProjectRoot)
	state.Branch = gitState.Branch
	state.LastAttemptedCommit = gitState.Head
	state.LastCheckedAt = run.StartedAt
	state.LastError = ""
	state.Status = StatusChecking
	_ = s.store.SaveState(state)
	log.Printf("[knowledge-sync] compile project=%s run=%s kind=%s status=started branch=%s revision=%s manifest_mode=%s selected_files=%d manifest_chars=%d changed_files=%d delta_files=%d", request.ProjectID, run.ID, run.Kind, gitState.Branch, gitState.Head, manifestMode, len(manifest), manifestChars, changedFiles, deltaFiles)

	externalRoot := s.store.projectPath(request.ProjectID, "runs", safeID(run.ID), "external")
	s.recordRunStage(&run, StageFetchingExternalEvidence, 50)
	snapshots, err := ProjectExternalReferences(ctx, externalRoot, request.ExternalReferences, s.external)
	if err != nil && len(request.ExternalReferences) > 0 {
		return SyncResult{}, err
	}
	defer RemoveExternalSnapshots(externalRoot)
	compilerExternal := make([]wikicompiler.ExternalSource, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.Status != "ready" {
			run.Warnings = append(run.Warnings, snapshot.Warnings...)
			continue
		}
		compilerExternal = append(compilerExternal, wikicompiler.ExternalSource{
			Title: snapshot.Title, SourceURL: snapshot.SourceURL, LocalPath: snapshot.LocalPath, Revision: snapshot.Revision,
		})
	}
	s.recordRunStage(&run, StagePreparingKnowledge, 58)
	compileInput := wikicompiler.CompileInput{
		Navigation:    true,
		Model:         modelID,
		AffectedPaths: affectedNavigationPaths,
		ProjectID:     request.ProjectID, RunID: run.ID, ProjectRoot: request.ProjectRoot,
		Revision: gitState.Head, DataRoot: s.store.Root, KnowledgeRoot: profile.Knowledge.Root,
		Language: profile.Knowledge.Language, RequiredTopics: profile.Instructions.RequiredTopics,
		AdditionalInstructions: profile.Instructions.Additional, ScanManifest: manifest,
		SourceChanges: sourcePathChanges, RestrictToManifest: true, ExistingKnowledge: existingKnowledge,
		ExternalSources: compilerExternal,
		Timeout:         time.Duration(profile.OpenWiki.TimeoutMinutes) * time.Minute,
		Progress: func(done, total int, message string) {
			progress := 65
			if total > 0 {
				progress += done * 19 / total
			}
			run.StageMessage = message
			s.recordRunStage(&run, StageCompilingOpenWiki, progress)
		},
	}
	var generated wikicompiler.GeneratedBundle
	navigationRepair := false
	if len(exactRenames) > 0 {
		repairedFiles, hasNavigation, repairErr := wikicompiler.RepairNavigationRenames(existingKnowledge, profile.Knowledge.Root, exactRenames)
		if repairErr != nil {
			return SyncResult{}, repairErr
		}
		if hasNavigation {
			generated = wikicompiler.GeneratedBundle{Navigation: true, Files: repairedFiles, Version: profile.OpenWiki.Version}
			navigationRepair = true
			run.StageMessage = "已按 Git 等内容重命名修复导航路径"
		}
	}
	s.recordRunStage(&run, StageCompilingOpenWiki, 65)
	if navigationRepair {
		run.RequestedModel = ""
	} else {
		if update {
			generated, err = s.compiler.Update(ctx, compileInput)
		} else {
			generated, err = s.compiler.Initialize(ctx, compileInput)
		}
	}
	if err != nil {
		return SyncResult{}, err
	}
	if generated.Navigation {
		if err := mergeNavigationIndex(generated.Files, existingKnowledge, profile.Knowledge.Root); err != nil {
			return SyncResult{}, err
		}
	} else if repairFallback {
		if generated.Files == nil {
			generated.Files = make(map[string][]byte)
		}
		repairSourceReferenceMetadata(generated.Files, compileInput.ExistingKnowledge, sourcePathChanges)
	}
	s.recordRunStage(&run, StageValidatingProposal, 85)
	if err := ensureKnowledgeScaffold(request.ProjectRoot, generated.Files); err != nil {
		return SyncResult{}, err
	}
	wikicompiler.AnnotateProvenance(generated.Files, gitState.Head, generated.Version)
	var validation ProposalValidation
	if generated.Navigation {
		validation = validateNavigationBundle(request.ProjectRoot, generated.Files)
	} else {
		validation, err = validateGeneratedBundle(request.ProjectRoot, generated.Files)
		if err != nil {
			return SyncResult{}, err
		}
	}
	profileHash, err := ProfileHash(profile)
	if err != nil {
		return SyncResult{}, err
	}
	evidence := []ProposalEvidence{
		{Kind: "git", Source: request.ProjectRoot, Summary: fmt.Sprintf("%d tracked files selected for compilation", len(manifest)), Paths: manifest, Revision: gitState.Head},
	}
	if repairFallback {
		removedPaths := make([]string, 0, len(sourcePathChanges))
		for _, change := range sourcePathChanges {
			removedPaths = append(removedPaths, change.From)
		}
		evidence = append(evidence, ProposalEvidence{
			Kind: "git-source-repair", Source: "Git",
			Summary: "A full committed snapshot was compiled to repair references to removed or renamed included sources.",
			Paths:   removedPaths, Revision: gitState.Head,
		})
	}
	if !request.Scheduled && profile.UsesCodeGraph() && profile.CodeGraph.Enabled && s.codeGraph != nil {
		evidence = append(evidence, ProposalEvidence{Kind: "codegraph", Source: "CodeGraph", Summary: inventory.CodeGraph, Revision: gitState.Head})
	}
	if impactAvailable {
		evidence = append(evidence, ProposalEvidence{
			Kind: "codegraph-impact", Source: "CodeGraph",
			Summary:  fmt.Sprintf("routes=%d callers=%d callees=%d relatedTests=%d", len(impact.Routes), len(impact.Callers), len(impact.Callees), len(impact.Tests)),
			Paths:    append(append(append(append([]string{}, impact.Routes...), impact.Callers...), impact.Callees...), impact.Tests...),
			Revision: gitState.Head,
		})
	}
	for _, snapshot := range snapshots {
		evidence = append(evidence, ProposalEvidence{Kind: "external", Source: snapshot.SourceURL, Summary: "Initialization-only auxiliary evidence: " + snapshot.Title, Revision: snapshot.Revision})
	}
	s.recordRunStage(&run, StageGeneratingProposal, 94)
	proposal, err := BuildProposal(
		request.ProjectID, request.ProjectRoot, gitState.Branch, state.LastProcessedCommit, gitState.Head,
		profileHash, generated.Version, generated.Files, evidence, validation,
	)
	if err != nil {
		return SyncResult{}, err
	}
	proposal.Automatic = request.Scheduled
	if generated.Navigation {
		proposal.Directory = true
		proposal.RequestedModel = run.RequestedModel
		proposal.ID = DeterministicProposalID(request.ProjectID, gitState.Branch, state.LastProcessedCommit, gitState.Head, profileHash, generated.Version+"+directory-v2:"+proposal.RequestedModel)
		changes := proposal.Changes[:0]
		for _, change := range proposal.Changes {
			// An incremental generation does not authorize deprecating absent pages.
			if change.Action == "deprecate" {
				continue
			}
			if request.Scheduled && !navigationRepair {
				change.Selected = false
			}
			changes = append(changes, change)
		}
		proposal.Changes = changes
	} else if repairFallback {
		selectStructuralRepairChanges(&proposal, sourcePathChanges)
	}
	s.refreshStructureGraph(ctx, request.ProjectRequest, profile, &run)
	proposal.Warnings = append(proposal.Warnings, generated.Warnings...)
	proposal.Warnings = append(proposal.Warnings, run.Warnings...)
	proposal.Validation.Warnings = append(proposal.Validation.Warnings, generated.Warnings...)
	if active != nil {
		active.commitMu.Lock()
		commitLocked = true
	}
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	if err := s.store.SaveProposal(proposal); err != nil {
		return SyncResult{}, err
	}
	now := time.Now().Format(time.RFC3339)
	run.Status = "succeeded"
	run.ProposalID = proposal.ID
	run.Warnings = proposal.Warnings
	run.ReasonCode = "proposal_generated"
	run.Reason = "A reviewable Knowledge Proposal was generated without modifying project files."
	run.NextAction = "review_proposal"
	run.EndedAt = now
	s.recordRunStage(&run, StageCompleted, 100)
	state.Status = StatusProposalPending
	state.PendingProposalID = proposal.ID
	state.CompilerVersion = generated.Version
	state.ProfileHash = profileHash
	state.LastCheckedAt = now
	state.LastError = ""
	resetSyncFailures(&state)
	if err := s.store.SaveRun(run); err != nil {
		return SyncResult{}, err
	}
	if err := s.store.SaveState(state); err != nil {
		return SyncResult{}, err
	}
	log.Printf("[knowledge-sync] compile project=%s run=%s kind=%s status=succeeded duration_ms=%d proposal=%s changes=%d validation_errors=%d validation_warnings=%d warnings=%d", request.ProjectID, run.ID, run.Kind, time.Since(started).Milliseconds(), proposal.ID, len(proposal.Changes), len(proposal.Validation.Errors), len(proposal.Validation.Warnings), len(proposal.Warnings))
	return SyncResult{State: state, Run: run, Proposal: &proposal, Message: "Knowledge proposal generated; project files are unchanged until approval."}, nil
}

func (s *Service) CheckUpdates(ctx context.Context, request ProjectRequest) (SyncResult, error) {
	return s.checkUpdates(ctx, request, false)
}

func (s *Service) CheckScheduledUpdates(ctx context.Context, request ProjectRequest) (SyncResult, error) {
	if err := validateProjectRequest(request); err != nil {
		return SyncResult{}, err
	}
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return SyncResult{}, err
	}
	state, err := s.store.LoadState(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	if !profile.Schedule.Enabled || !profile.Schedule.CommittedChangesOnly {
		return SyncResult{State: state, Message: "Scheduled knowledge sync is disabled."}, nil
	}
	if state.LastProcessedCommit == "" {
		return SyncResult{State: state, Message: "Knowledge sync has no committed baseline; initialize or adopt the KB first."}, nil
	}
	return s.checkUpdates(ctx, request, true)
}

func (s *Service) checkUpdates(ctx context.Context, request ProjectRequest, scheduled bool) (SyncResult, error) {
	release, err := s.acquire(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer release()
	releaseOpenWiki, err := s.acquireOpenWiki(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer releaseOpenWiki()
	result, autoEnrich, err := s.checkUpdatesLocked(ctx, request, scheduled)
	if err != nil {
		return SyncResult{}, err
	}
	if autoEnrich {
		enriched, compileErr := s.compilePreviewWithLocks(ctx, InitializeRequest{ProjectRequest: request, Scheduled: scheduled}, true, nil)
		if compileErr != nil {
			return enriched, compileErr
		}
		result = enriched
		if !scheduled {
			result.Message = "Committed changes were detected; a review proposal was generated automatically."
		}
	}
	if scheduled {
		releaseOpenWiki()
		release()
		return s.applyScheduledProposal(ctx, request, result)
	}
	return result, nil
}

func (s *Service) checkUpdatesLocked(ctx context.Context, request ProjectRequest, scheduled bool) (SyncResult, bool, error) {
	if err := validateProjectRequest(request); err != nil {
		return SyncResult{}, false, err
	}
	state, err := s.store.LoadState(request.ProjectID)
	if err != nil {
		return SyncResult{}, false, err
	}
	gitState, err := ReadGitState(ctx, s.git, request.ProjectRoot)
	if err != nil {
		return SyncResult{}, false, err
	}
	now := time.Now().Format(time.RFC3339)
	run := SyncRun{
		ID: newRunID(request.ProjectID, "check"), ProjectID: request.ProjectID, Kind: "check",
		Trigger: "manual",
		Branch:  gitState.Branch, BaseRevision: state.LastProcessedCommit, TargetRevision: gitState.Head,
		Status: "succeeded", StartedAt: now, EndedAt: now, Warnings: []string{},
	}
	if scheduled {
		run.Trigger = "scheduled"
	}
	invalidProposalAtCurrentHead := false
	if state.PendingProposalID != "" {
		pending, loadErr := s.store.LoadProposal(request.ProjectID, state.PendingProposalID)
		if scheduled && loadErr == nil && pending.Status == ProposalInvalid && pending.TargetRevision == gitState.Head {
			invalidProposalAtCurrentHead = true
		}
		pendingActive := loadErr == nil && (pending.Status == ProposalPending || pending.Status == ProposalPartiallyApplied)
		if pendingActive &&
			pending.Validation.Valid && len(pending.Validation.Errors) == 0 &&
			pending.TargetRevision == gitState.Head {
			state.Status = StatusProposalPending
			state.LastCheckedAt = now
			run.ReasonCode = "pending_proposal_valid"
			run.Reason = "A valid Proposal already targets the current HEAD."
			run.NextAction = "review_proposal"
			_ = s.store.SaveState(state)
			_ = s.store.SaveRun(run)
			return SyncResult{State: state, Run: run, Message: "A valid knowledge Proposal is already pending for the current HEAD; review it before generating another one."}, false, nil
		}
		if pendingActive {
			pending.ResolvedAt = now
			if !pending.Validation.Valid || len(pending.Validation.Errors) > 0 {
				if scheduled && pending.TargetRevision == gitState.Head {
					invalidProposalAtCurrentHead = true
				}
				pending.Status = ProposalInvalid
				run.ReasonCode = "pending_proposal_invalid"
				run.Reason = fmt.Sprintf("Pending Proposal %s failed validation and no longer blocks regeneration.", pending.ID)
			} else {
				pending.Status = ProposalStale
				run.ReasonCode = "pending_proposal_stale"
				run.Reason = fmt.Sprintf("Pending Proposal %s targets an older HEAD and was marked stale.", pending.ID)
			}
			_ = s.store.SaveProposal(pending)
		} else {
			run.ReasonCode = "pending_proposal_missing"
			run.Reason = "The state pointed to a missing or already-resolved Proposal; regeneration is allowed."
		}
		state.PendingProposalID = ""
		state.Status = StatusReady
		state.LastCheckedAt = now
		_ = s.store.SaveState(state)
	}
	if invalidProposalAtCurrentHead {
		state.Status = StatusUpdateAvailable
		state.LastCheckedAt = now
		run.ReasonCode = "invalid_proposal_manual_review"
		run.Reason = "An invalid Proposal already targets this HEAD; automatic regeneration is disabled until new commits arrive."
		run.NextAction = "manual_review"
		_ = s.store.SaveState(state)
		_ = s.store.SaveRun(run)
		return SyncResult{State: state, Run: run, Message: "The existing Proposal is invalid; it was left for manual review and will not be regenerated for this commit."}, false, nil
	}
	pendingWasResolved := run.ReasonCode == "pending_proposal_invalid" ||
		run.ReasonCode == "pending_proposal_stale" ||
		run.ReasonCode == "pending_proposal_missing"
	if state.LastProcessedCommit == gitState.Head && !pendingWasResolved {
		state.Status = StatusUpToDate
		state.LastCheckedAt = now
		resetSyncFailures(&state)
		run.ReasonCode = "head_unchanged"
		run.Reason = "HEAD is unchanged and there is no active Proposal."
		run.NextAction = "none"
		_ = s.store.SaveState(state)
		_ = s.store.SaveRun(run)
		return SyncResult{State: state, Run: run, Message: "HEAD is unchanged; OpenWiki and model calls were skipped."}, false, nil
	}
	changes, diffErr := DiffCommitted(ctx, s.git, request.ProjectRoot, state.LastProcessedCommit, gitState.Head)
	if diffErr != nil && !errors.Is(diffErr, ErrGitBaseMissing) {
		return SyncResult{}, false, diffErr
	}
	if errors.Is(diffErr, ErrGitBaseMissing) {
		run.ChangeClass = ChangeHighRisk
		run.ReasonCode = "git_base_missing"
		run.Reason = "The previous processed revision is unavailable; a full enrichment proposal will be generated."
		run.NextAction = "generate_full_proposal"
		run.Warnings = append(run.Warnings, "The previous base revision is unavailable; a full comparison proposal will be generated.")
		state.Status = StatusUpdateAvailable
		state.LastCheckedAt = now
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		if scheduled {
			run.ReasonCode = "git_base_missing_manual_review"
			run.NextAction = "manual_review"
			run.Reason = "The processed Git base is unavailable; automatic full comparisons are disabled."
			state.Status = StatusUpdateAvailable
			_ = s.store.SaveRun(run)
			_ = s.store.SaveState(state)
			return SyncResult{State: state, Run: run, Message: "Git history changed; review it manually before generating a full proposal."}, false, nil
		}
		return SyncResult{State: state, Run: run, Message: "Git history changed; a full enrichment proposal will be generated automatically."}, true, nil
	}
	classified := ClassifyChanges(changes)
	run.ChangeClass = classified.Class
	if pendingWasResolved && len(changes) == 0 {
		state.Status = StatusUpdateAvailable
		state.LastCheckedAt = now
		run.ReasonCode = "pending_proposal_regeneration"
		if run.Reason == "" {
			run.Reason = "The previous Proposal was resolved without changing the current HEAD; regeneration is required."
		}
		run.NextAction = "generate_proposal"
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		if scheduled {
			return SyncResult{State: state, Run: run, Message: "The previous Proposal needs manual review; automatic regeneration was skipped for this unchanged commit."}, false, nil
		}
		return SyncResult{State: state, Run: run, Message: "The previous Proposal was invalid or stale; a replacement review proposal will be generated automatically."}, true, nil
	}
	if scheduled && classified.Class == ChangeHighRisk {
		state.Status = StatusUpdateAvailable
		state.LastCheckedAt = now
		run.ReasonCode = "high_risk_manual_review"
		run.Reason = "The committed change set is classified as high risk and requires manual review."
		run.NextAction = "manual_review"
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		return SyncResult{State: state, Run: run, Message: "High-risk committed changes were found; automatic proposal generation was skipped for manual review."}, false, nil
	}
	switch classified.Class {
	case ChangeKnowledgeOnly:
		report, err := knowledgebase.Validate(request.ProjectRoot)
		if err != nil {
			return SyncResult{}, false, err
		}
		_ = s.export(request.ProjectID, request.ProjectRoot)
		state.LastProcessedCommit = gitState.Head
		state.LastSuccessfulAt = now
		state.LastKnowledgeHash, _ = knowledgeHash(request.ProjectRoot)
		state.Status = StatusUpToDate
		resetSyncFailures(&state)
		run.Warnings = validationWarnings(report)
		run.ReasonCode = "knowledge_only_change"
		run.Reason = "Only approved KnowledgeBase files changed."
		run.NextAction = "gbrain_sync"
		run.MessageFallback()
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		s.queueKnowledgeGraphFromProject(request, gitState.Branch, gitState.Head)
		return SyncResult{State: state, Run: run, Message: "Only approved KB files changed; validation and export were refreshed without OpenWiki."}, false, nil
	case ChangeTestsOnly, ChangeGenerated:
		state.LastProcessedCommit = gitState.Head
		state.LastSuccessfulAt = now
		state.Status = StatusUpToDate
		resetSyncFailures(&state)
		run.ReasonCode = map[ChangeClass]string{
			ChangeTestsOnly: "tests_only_change",
			ChangeGenerated: "generated_only_change",
		}[classified.Class]
		run.Reason = "No stable knowledge impact was detected."
		run.NextAction = "none"
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		return SyncResult{State: state, Run: run, Message: "No stable knowledge impact was detected; OpenWiki was skipped."}, false, nil
	default:
		state.Status = StatusUpdateAvailable
		state.LastCheckedAt = now
		run.ReasonCode = "stable_change_detected"
		run.Reason = fmt.Sprintf("Committed changes were classified as %s.", classified.Class)
		run.NextAction = "generate_proposal"
		_ = s.store.SaveRun(run)
		_ = s.store.SaveState(state)
		return SyncResult{State: state, Run: run, Message: "Relevant committed changes detected; a review proposal will be generated automatically."}, true, nil
	}
}

func (s *Service) applyScheduledProposal(ctx context.Context, request ProjectRequest, result SyncResult) (SyncResult, error) {
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return result, err
	}
	if !profile.Schedule.Enabled || !profile.Schedule.CommittedChangesOnly {
		return result, nil
	}
	state, err := s.store.LoadState(request.ProjectID)
	if err != nil {
		return result, err
	}
	proposalID := state.PendingProposalID
	if proposalID == "" && result.Proposal != nil {
		proposalID = result.Proposal.ID
	}
	if proposalID == "" {
		return result, nil
	}
	proposal, err := s.store.LoadProposal(request.ProjectID, proposalID)
	if err != nil {
		return result, err
	}
	result.Proposal = &proposal
	result.State = state
	if !proposal.Automatic || (proposal.Status != ProposalPending && proposal.Status != ProposalPartiallyApplied) ||
		!proposal.Validation.Valid || len(proposal.Validation.Errors) > 0 {
		return result, nil
	}
	if len(proposal.Changes) == 0 {
		proposal.Status = ProposalApplied
		proposal.ResolvedAt = time.Now().Format(time.RFC3339)
		if err := s.store.SaveProposal(proposal); err != nil {
			return result, err
		}
		state.LastProcessedCommit = proposal.TargetRevision
		state.PendingProposalID = ""
		state.Status = StatusUpToDate
		state.LastCheckedAt = proposal.ResolvedAt
		state.LastSuccessfulAt = proposal.ResolvedAt
		state.LastKnowledgeHash, _ = knowledgeHash(request.ProjectRoot)
		if err := s.store.SaveState(state); err != nil {
			return result, err
		}
		result.Run.ReasonCode = "proposal_no_changes"
		result.Run.Reason = "The scheduled Proposal contained no KB changes; the committed baseline was advanced."
		result.Run.NextAction = "none"
		result.Run.EndedAt = proposal.ResolvedAt
		_ = s.store.SaveRun(result.Run)
		result.State = state
		result.Proposal = &proposal
		result.Message = "The automatic Proposal contained no KB changes; the committed baseline was advanced without applying files."
		return result, nil
	}
	paths, err := automaticProposalPaths(ctx, s.git, request.ProjectRoot, proposal)
	if err != nil {
		return result, err
	}
	if len(paths) == 0 {
		result.Message = "The automatic Proposal contains no unapplied safe paths; remaining changes are waiting for manual review."
		return result, nil
	}
	applied, err := s.ApplyProposal(ctx, request, proposal.ID, ApplyProposalInput{
		Paths: paths, requireUnchanged: true, preserveSelection: true,
	})
	if err != nil {
		return applied, err
	}
	applied.Message = "Safe default-selected KB changes were applied locally; human-managed and destructive changes remain for review."
	return applied, nil
}

func automaticProposalPaths(ctx context.Context, runner GitRunner, projectRoot string, proposal KnowledgeProposal) ([]string, error) {
	committedKnowledge, err := readCommittedExistingKnowledge(ctx, runner, projectRoot, proposal.TargetRevision)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, change := range proposal.Changes {
		if !change.Selected || change.Applied || change.ManagedBy != "openwiki" ||
			(change.Action != "create" && change.Action != "update") ||
			!strings.HasPrefix(normalizeRelativePath(change.Path), DefaultKnowledgeRoot+"/") ||
			strings.ToLower(filepath.Ext(change.Path)) != ".md" {
			continue
		}
		committed, existsAtTarget := committedKnowledge[normalizeRelativePath(change.Path)]
		target, err := SafeProjectPath(projectRoot, change.Path)
		if err != nil {
			continue
		}
		current, err := os.ReadFile(target)
		if os.IsNotExist(err) {
			if !existsAtTarget && change.Action == "create" && change.Before == "" {
				paths = append(paths, change.Path)
			}
			continue
		}
		if err == nil && existsAtTarget && bytes.Equal(current, committed) && string(current) == change.Before {
			paths = append(paths, change.Path)
		}
	}
	return paths, nil
}

func (r *SyncRun) MessageFallback() {}

func (s *Service) ApplyProposal(ctx context.Context, request ProjectRequest, proposalID string, input ApplyProposalInput) (SyncResult, error) {
	started := time.Now()
	log.Printf("[knowledge-sync] apply project=%s proposal=%s status=started selected_paths=%d", request.ProjectID, proposalID, len(input.Paths))
	release, err := s.acquire(request.ProjectID)
	if err != nil {
		log.Printf("[knowledge-sync] apply project=%s proposal=%s status=failed duration_ms=%d error=%q", request.ProjectID, proposalID, time.Since(started).Milliseconds(), boundedText(err.Error(), 500))
		return SyncResult{}, err
	}
	defer release()
	proposal, err := s.store.LoadProposal(request.ProjectID, proposalID)
	if err != nil {
		return SyncResult{}, err
	}
	if proposal.Directory {
		input.requireUnchanged = true
		selected := pathSet(input.Paths)
		files := map[string][]byte{}
		for _, change := range proposal.Changes {
			if !change.Applied && (input.Paths == nil || selected[change.Path]) {
				files[change.Path] = []byte(change.After)
			}
		}
		validation := validateNavigationBundle(request.ProjectRoot, files)
		if !validation.Valid {
			return SyncResult{}, fmt.Errorf("directory targets changed: %s", strings.Join(validation.Errors, "; "))
		}
	}
	state, _ := s.store.LoadState(request.ProjectID)
	state.Status = StatusApplying
	_ = s.store.SaveState(state)
	applied, err := ApplyProposal(ctx, s.git, s.store, request.ProjectRoot, proposal, input)
	if err != nil {
		state.Status = StatusFailed
		state.LastError = err.Error()
		_ = s.store.SaveState(state)
		log.Printf("[knowledge-sync] apply project=%s proposal=%s status=failed duration_ms=%d error=%q", request.ProjectID, proposalID, time.Since(started).Milliseconds(), boundedText(err.Error(), 500))
		return SyncResult{}, err
	}
	warnings := []string{}
	if !proposal.Directory {
		report, err := knowledgebase.Validate(request.ProjectRoot)
		if err != nil {
			return SyncResult{}, err
		}
		warnings = validationWarnings(report)
	}
	_ = s.export(request.ProjectID, request.ProjectRoot)
	now := time.Now().Format(time.RFC3339)
	state.ProjectID = request.ProjectID
	state.ProjectRoot = filepath.Clean(request.ProjectRoot)
	state.Branch = applied.Branch
	state.LastKnowledgeHash, _ = knowledgeHash(request.ProjectRoot)
	state.LastSuccessfulAt = now
	state.LastCheckedAt = now
	if applied.Status == ProposalPartiallyApplied {
		state.Status = StatusProposalPending
		state.PendingProposalID = applied.ID
	} else {
		state.LastProcessedCommit = applied.TargetRevision
		state.Status = StatusReady
		state.PendingProposalID = ""
	}
	state.LastError = ""
	resetSyncFailures(&state)
	if err := s.store.SaveState(state); err != nil {
		return SyncResult{}, err
	}
	run := SyncRun{
		ID: newRunID(request.ProjectID, "apply"), ProjectID: request.ProjectID, Kind: "apply",
		Status: "succeeded", Branch: applied.Branch, BaseRevision: applied.BaseRevision,
		TargetRevision: applied.TargetRevision, ProposalID: applied.ID,
		Warnings: warnings, StartedAt: now, EndedAt: now,
	}
	_ = s.store.SaveRun(run)
	log.Printf("[knowledge-sync] apply project=%s proposal=%s status=succeeded duration_ms=%d applied_paths=%d validation_warnings=%d", request.ProjectID, proposalID, time.Since(started).Milliseconds(), selectedProposalChangeCount(applied.Changes), len(run.Warnings))
	if !proposal.Directory {
		s.queueKnowledgeGraphFromProject(request, applied.Branch, applied.TargetRevision)
	}
	return SyncResult{State: state, Run: run, Proposal: &applied, Message: "Selected knowledge files were applied locally; review and commit them through the normal project PR flow."}, nil
}

func (s *Service) KnowledgeGraphStatus(projectID string) (knowledgegraph.SyncState, error) {
	if s.knowledgeGraph == nil {
		return knowledgegraph.SyncState{
			ProjectID: projectID, Status: knowledgegraph.SyncStatusDisabled,
			DocumentHashes: map[string]string{},
		}, nil
	}
	return s.knowledgeGraph.State(projectID)
}

func (s *Service) KnowledgeGraphRuns(projectID string) ([]knowledgegraph.SyncRun, error) {
	if s.knowledgeGraph == nil {
		return []knowledgegraph.SyncRun{}, nil
	}
	return s.knowledgeGraph.Runs(projectID)
}

func (s *Service) QueueKnowledgeGraphShadowSearch(request ProjectRequest, retrieval knowledgebase.RetrievalResult, latency time.Duration) error {
	coordinator, profile, err := s.shadowSearchCoordinator(request)
	if err != nil {
		return err
	}
	return coordinator.QueueShadowSearch(shadowSearchRequest(profile, request, retrieval, latency, nil))
}

func (s *Service) CompareKnowledgeGraphSearch(ctx context.Context, request ProjectRequest, retrieval knowledgebase.RetrievalResult, latency time.Duration, expectedPaths []string) (knowledgegraph.ShadowSearchRun, error) {
	return s.CompareKnowledgeGraphSearchScoped(ctx, request, []ScopedKnowledgeRetrieval{{
		ProjectRequest: request, Retrieval: retrieval, Latency: latency,
	}}, "project", "", expectedPaths)
}

type ScopedKnowledgeRetrieval struct {
	ProjectRequest
	Retrieval knowledgebase.RetrievalResult
	Latency   time.Duration
}

func (s *Service) CompareKnowledgeGraphSearchScoped(
	ctx context.Context,
	primary ProjectRequest,
	retrievals []ScopedKnowledgeRetrieval,
	scope string,
	groupID string,
	expectedPaths []string,
) (knowledgegraph.ShadowSearchRun, error) {
	coordinator, primaryProfile, err := s.shadowSearchCoordinator(primary)
	if err != nil {
		return knowledgegraph.ShadowSearchRun{}, err
	}
	request, err := scopedShadowSearchRequest(primaryProfile, primary, retrievals, scope, groupID, expectedPaths)
	if err != nil {
		return knowledgegraph.ShadowSearchRun{}, err
	}
	return coordinator.ShadowSearchNow(ctx, request)
}

func (s *Service) KnowledgeGraphShadowRuns(projectID string, limit int) ([]knowledgegraph.ShadowSearchRun, error) {
	coordinator, ok := s.knowledgeGraph.(knowledgegraph.ShadowSearchCoordinator)
	if !ok {
		return []knowledgegraph.ShadowSearchRun{}, nil
	}
	return coordinator.ShadowSearchRuns(projectID, limit)
}

func (s *Service) KnowledgeGraphShadowSummary(projectID string) (knowledgegraph.ShadowSearchSummary, error) {
	coordinator, ok := s.knowledgeGraph.(knowledgegraph.ShadowSearchCoordinator)
	if !ok {
		return knowledgegraph.ShadowSearchSummary{ProjectID: projectID}, nil
	}
	return coordinator.ShadowSearchSummary(projectID)
}

func (s *Service) shadowSearchCoordinator(request ProjectRequest) (knowledgegraph.ShadowSearchCoordinator, Profile, error) {
	if err := validateProjectRequest(request); err != nil {
		return nil, Profile{}, err
	}
	coordinator, ok := s.knowledgeGraph.(knowledgegraph.ShadowSearchCoordinator)
	if !ok {
		return nil, Profile{}, knowledgegraph.ErrProviderDisabled
	}
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return nil, Profile{}, err
	}
	if !profile.KnowledgeGraph.Enabled || !profile.KnowledgeGraph.Query.ShadowEnabled {
		return nil, Profile{}, knowledgegraph.ErrProviderDisabled
	}
	return coordinator, profile, nil
}

func shadowSearchRequest(profile Profile, request ProjectRequest, retrieval knowledgebase.RetrievalResult, latency time.Duration, expectedPaths []string) knowledgegraph.ShadowSearchRequest {
	sourceID := graphSourceID(profile, request.ProjectID)
	paths := make([]string, 0, len(retrieval.Required)+len(retrieval.Optional)+len(retrieval.Related))
	required := make([]string, 0, len(retrieval.Required))
	for _, item := range retrieval.Required {
		paths = append(paths, item.Path)
		required = append(required, item.Path)
	}
	for _, item := range retrieval.Optional {
		paths = append(paths, item.Path)
	}
	for _, item := range retrieval.Related {
		paths = append(paths, item.Path)
	}
	return knowledgegraph.ShadowSearchRequest{
		ProjectID: request.ProjectID, ProjectRoot: request.ProjectRoot, SourceID: sourceID,
		SourceIDs: []string{sourceID}, Scope: "project",
		Query: retrieval.Query, SearchQuery: normalizedGraphSearchQuery(retrieval),
		Limit:         profile.KnowledgeGraph.Query.MaxResults,
		Timeout:       time.Duration(profile.KnowledgeGraph.Query.TimeoutSeconds) * time.Second,
		ExpectedPaths: expectedPaths,
		FTS5: knowledgegraph.ShadowSearchBaseline{
			MatchedProject: len(paths) > 0, MatchedDomain: retrieval.MatchedDomain,
			SourceIDs: []string{sourceID},
			Paths:     paths, RequiredPaths: required, MissingPaths: retrieval.MissingFiles,
			LatencyMS: latency.Milliseconds(), TokenCount: retrieval.TokenBudget.UsedTokens,
		},
	}
}

func scopedShadowSearchRequest(
	primaryProfile Profile,
	primary ProjectRequest,
	retrievals []ScopedKnowledgeRetrieval,
	scope string,
	groupID string,
	expectedPaths []string,
) (knowledgegraph.ShadowSearchRequest, error) {
	if len(retrievals) == 0 {
		return knowledgegraph.ShadowSearchRequest{}, fmt.Errorf("shadow search scope has no projects")
	}
	var primaryRetrieval knowledgebase.RetrievalResult
	sourceIDs := make([]string, 0, len(retrievals))
	paths := make([]string, 0)
	required := make([]string, 0)
	scopedPaths := make([]string, 0)
	scopedRequired := make([]string, 0)
	missing := make([]string, 0)
	var totalLatency time.Duration
	totalTokens := 0
	for _, item := range retrievals {
		profile, err := LoadProfile(item.ProjectRoot)
		if err != nil {
			if errors.Is(err, ErrProfileNotFound) {
				continue
			}
			return knowledgegraph.ShadowSearchRequest{}, err
		}
		if !profile.KnowledgeGraph.Enabled || !profile.KnowledgeGraph.Query.ShadowEnabled {
			continue
		}
		sourceID := graphSourceID(profile, item.ProjectID)
		sourceIDs = append(sourceIDs, sourceID)
		if item.ProjectID == primary.ProjectID {
			primaryRetrieval = item.Retrieval
		}
		for _, contextItem := range item.Retrieval.Required {
			paths = append(paths, contextItem.Path)
			required = append(required, contextItem.Path)
			scopedPaths = append(scopedPaths, sourceID+"::"+contextItem.Path)
			scopedRequired = append(scopedRequired, sourceID+"::"+contextItem.Path)
		}
		for _, contextItem := range item.Retrieval.Optional {
			paths = append(paths, contextItem.Path)
			scopedPaths = append(scopedPaths, sourceID+"::"+contextItem.Path)
		}
		for _, contextItem := range item.Retrieval.Related {
			paths = append(paths, contextItem.Path)
			scopedPaths = append(scopedPaths, sourceID+"::"+contextItem.Path)
		}
		for _, missingPath := range item.Retrieval.MissingFiles {
			missing = append(missing, sourceID+"::"+missingPath)
		}
		totalLatency += item.Latency
		totalTokens += item.Retrieval.TokenBudget.UsedTokens
	}
	sourceIDs = uniqueSorted(sourceIDs)
	if len(sourceIDs) == 0 {
		return knowledgegraph.ShadowSearchRequest{}, fmt.Errorf("shadow search scope has no knowledge graph sources")
	}
	if strings.TrimSpace(primaryRetrieval.Query) == "" {
		primaryRetrieval = retrievals[0].Retrieval
	}
	primarySourceID := graphSourceID(primaryProfile, primary.ProjectID)
	return knowledgegraph.ShadowSearchRequest{
		ProjectID: primary.ProjectID, ProjectRoot: primary.ProjectRoot,
		SourceID: primarySourceID, SourceIDs: sourceIDs,
		Scope: strings.ToLower(strings.TrimSpace(scope)), GroupID: strings.TrimSpace(groupID),
		Query: primaryRetrieval.Query, SearchQuery: normalizedGraphSearchQuery(primaryRetrieval),
		Limit:         primaryProfile.KnowledgeGraph.Query.MaxResults,
		Timeout:       time.Duration(primaryProfile.KnowledgeGraph.Query.TimeoutSeconds) * time.Second,
		ExpectedPaths: expectedPaths,
		FTS5: knowledgegraph.ShadowSearchBaseline{
			MatchedProject: len(scopedPaths) > 0, MatchedDomain: primaryRetrieval.MatchedDomain,
			SourceIDs: sourceIDs,
			Paths:     paths, RequiredPaths: required,
			ScopedPaths: scopedPaths, ScopedRequiredPaths: scopedRequired,
			MissingPaths: missing, LatencyMS: totalLatency.Milliseconds(), TokenCount: totalTokens,
		},
	}, nil
}

func graphSourceID(profile Profile, projectID string) string {
	sourceID := strings.TrimSpace(profile.KnowledgeGraph.SourceID)
	if sourceID == "" || sourceID == "project:auto" {
		sourceID = "project:" + projectID
	}
	return sourceID
}

func normalizedGraphSearchQuery(retrieval knowledgebase.RetrievalResult) string {
	if value := strings.TrimSpace(retrieval.QueryRewrite.EnglishQuery); value != "" {
		return value
	}
	if value := strings.TrimSpace(retrieval.MatchedAlias.PairedAlias); value != "" && isASCIIQuery(value) {
		return value
	}
	if value := strings.TrimSpace(retrieval.MatchedDomain); value != "" {
		return strings.ReplaceAll(value, "-", " ")
	}
	values := make([]string, 0, 6)
	seen := map[string]bool{}
	for _, term := range append(append([]string(nil), retrieval.QueryRewrite.Keywords...), retrieval.Terms...) {
		term = strings.TrimSpace(term)
		if term == "" || !isASCIIQuery(term) || seen[strings.ToLower(term)] {
			continue
		}
		seen[strings.ToLower(term)] = true
		values = append(values, term)
		if len(values) == 6 {
			break
		}
	}
	if len(values) > 0 {
		return strings.Join(values, " ")
	}
	return retrieval.Query
}

func isASCIIQuery(value string) bool {
	for _, char := range value {
		if char > 127 {
			return false
		}
	}
	return true
}

func (s *Service) SyncKnowledgeGraph(ctx context.Context, request ProjectRequest, force bool) (knowledgegraph.GraphSyncResult, error) {
	if s.knowledgeGraph == nil {
		return knowledgegraph.GraphSyncResult{}, knowledgegraph.ErrProviderDisabled
	}
	if err := validateProjectRequest(request); err != nil {
		return knowledgegraph.GraphSyncResult{}, err
	}
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		return knowledgegraph.GraphSyncResult{}, err
	}
	if !profile.KnowledgeGraph.Enabled {
		return knowledgegraph.GraphSyncResult{}, knowledgegraph.ErrProviderDisabled
	}
	gitState, err := ReadGitState(ctx, s.git, request.ProjectRoot)
	if err != nil {
		return knowledgegraph.GraphSyncResult{}, err
	}
	return s.knowledgeGraph.SyncNow(ctx, graphSyncRequest(profile, request, gitState.Branch, gitState.Head, force))
}

func (s *Service) queueKnowledgeGraphFromProject(request ProjectRequest, branch, revision string) {
	profile, err := LoadProfile(request.ProjectRoot)
	if err != nil {
		log.Printf("[knowledge-graph] queue project=%s status=skipped error=%q", request.ProjectID, boundedText(err.Error(), 500))
		return
	}
	s.queueKnowledgeGraph(profile, request, branch, revision)
}

func (s *Service) queueKnowledgeGraph(profile Profile, request ProjectRequest, branch, revision string) {
	if s.knowledgeGraph == nil || !profile.KnowledgeGraph.Enabled || !profile.KnowledgeGraph.Sync.OnProposalApplied {
		return
	}
	graphRequest := graphSyncRequest(profile, request, branch, revision, false)
	if err := s.knowledgeGraph.QueueSync(graphRequest); err != nil {
		log.Printf("[knowledge-graph] queue project=%s source=%s status=failed error=%q",
			request.ProjectID, graphRequest.SourceID, boundedText(err.Error(), 500))
		return
	}
	log.Printf("[knowledge-graph] queue project=%s source=%s status=pending revision=%s",
		request.ProjectID, graphRequest.SourceID, revision)
}

func graphSyncRequest(profile Profile, request ProjectRequest, branch, revision string, force bool) knowledgegraph.SyncRequest {
	sourceID := strings.TrimSpace(profile.KnowledgeGraph.SourceID)
	if sourceID == "" || sourceID == "project:auto" {
		sourceID = "project:" + request.ProjectID
	}
	return knowledgegraph.SyncRequest{
		ProjectID: request.ProjectID, ProjectRoot: request.ProjectRoot,
		SourceID: sourceID, Branch: branch, Revision: revision, Force: force,
		RetryDelay:      time.Duration(profile.KnowledgeGraph.Sync.RetryMinutes) * time.Minute,
		MaxRetries:      profile.KnowledgeGraph.Sync.MaxRetries,
		IncludeDomains:  profile.KnowledgeGraph.Export.IncludeDomains,
		IncludeFeatures: profile.KnowledgeGraph.Export.IncludeFeatures,
	}
}

func (s *Service) RejectProposal(request ProjectRequest, proposalID string) (SyncResult, error) {
	release, err := s.acquire(request.ProjectID)
	if err != nil {
		return SyncResult{}, err
	}
	defer release()
	proposal, err := s.store.LoadProposal(request.ProjectID, proposalID)
	if err != nil {
		return SyncResult{}, err
	}
	if proposal.Status != ProposalPending && proposal.Status != ProposalPartiallyApplied {
		return SyncResult{}, fmt.Errorf("proposal is not pending")
	}
	proposal.Status = ProposalRejected
	proposal.ResolvedAt = time.Now().Format(time.RFC3339)
	if err := s.store.SaveProposal(proposal); err != nil {
		return SyncResult{}, err
	}
	state, _ := s.store.LoadState(request.ProjectID)
	state.PendingProposalID = ""
	state.Status = StatusReady
	state.LastCheckedAt = time.Now().Format(time.RFC3339)
	if gitState, gitErr := ReadGitState(context.Background(), s.git, request.ProjectRoot); gitErr == nil && gitState.Head == proposal.TargetRevision {
		state.LastProcessedCommit = proposal.TargetRevision
		state.LastSuccessfulAt = state.LastCheckedAt
		state.LastKnowledgeHash, _ = knowledgeHash(request.ProjectRoot)
	}
	resetSyncFailures(&state)
	if err := s.store.SaveState(state); err != nil {
		return SyncResult{}, err
	}
	run := SyncRun{
		ID: newRunID(request.ProjectID, "reject"), ProjectID: request.ProjectID, Kind: "reject",
		Status: "succeeded", ProposalID: proposal.ID, TargetRevision: proposal.TargetRevision,
		StartedAt: state.LastCheckedAt, EndedAt: state.LastCheckedAt, Warnings: []string{},
	}
	_ = s.store.SaveRun(run)
	log.Printf("[knowledge-sync] reject project=%s proposal=%s status=succeeded", request.ProjectID, proposalID)
	return SyncResult{State: state, Run: run, Proposal: &proposal, Message: "Proposal rejected; no project files were changed."}, nil
}

func selectedProposalChangeCount(changes []ProposalChange) int {
	count := 0
	for _, change := range changes {
		if change.Selected {
			count++
		}
	}
	return count
}

func (s *Service) acquire(projectID string) (func(), error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[projectID] {
		return nil, ErrProjectSyncBusy
	}
	s.running[projectID] = true
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.running, projectID)
			s.mu.Unlock()
		})
	}, nil
}

func (s *Service) acquireInitialization(ctx context.Context, projectID string) (context.Context, *activeInitialization, func(), error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, nil, nil, fmt.Errorf("project id is empty")
	}
	for {
		s.mu.Lock()
		if s.running == nil {
			s.running = map[string]bool{}
		}
		if s.activeInitializations == nil {
			s.activeInitializations = map[string]*activeInitialization{}
		}
		if s.running[projectID] {
			active := s.activeInitializations[projectID]
			if active == nil {
				s.mu.Unlock()
				return nil, nil, nil, ErrProjectSyncBusy
			}
			done := active.done
			s.mu.Unlock()

			active.commitMu.Lock()
			active.cancel()
			active.commitMu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, nil, nil, ctx.Err()
			}
		}
		if s.openWikiProjectID != "" {
			activeProjectID := s.openWikiProjectID
			s.mu.Unlock()
			return nil, nil, nil, &OpenWikiBusyError{ActiveProjectID: activeProjectID}
		}

		runCtx, cancel := context.WithCancel(ctx)
		active := &activeInitialization{cancel: cancel, done: make(chan struct{})}
		s.running[projectID] = true
		s.activeInitializations[projectID] = active
		s.openWikiProjectID = projectID
		s.mu.Unlock()

		var once sync.Once
		release := func() {
			once.Do(func() {
				cancel()
				s.mu.Lock()
				if s.activeInitializations[projectID] == active {
					delete(s.activeInitializations, projectID)
					delete(s.running, projectID)
					if s.openWikiProjectID == projectID {
						s.openWikiProjectID = ""
					}
				}
				close(active.done)
				s.mu.Unlock()
			})
		}
		return runCtx, active, release, nil
	}
}

func (s *Service) cancelOrphanedInitializations(projectID string) error {
	runs, err := s.store.ListRuns(projectID)
	if err != nil {
		return err
	}
	now := time.Now().Format(time.RFC3339)
	cancelledAny := false
	for _, run := range runs {
		if run.Kind != "initialize" || run.Status != "running" {
			continue
		}
		run.Status = "cancelled"
		run.Stage = StageCancelled
		run.StageMessage = ""
		run.ReasonCode = "orphaned_initialization_replaced"
		run.Reason = "A newer initialization replaced a run that was no longer active."
		run.Error = ""
		run.EndedAt = now
		run.UpdatedAt = now
		if err := s.store.SaveRun(run); err != nil {
			return err
		}
		cancelledAny = true
	}
	if !cancelledAny {
		return nil
	}
	state, err := s.store.LoadState(projectID)
	if err != nil {
		return err
	}
	if state.Status == StatusChecking {
		if state.LastProcessedCommit == "" {
			state.Status = StatusUninitialized
		} else {
			state.Status = StatusReady
		}
	}
	state.LastError = ""
	return s.store.SaveState(state)
}

func (s *Service) acquireOpenWiki(projectID string) (func(), error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is empty")
	}
	s.mu.Lock()
	if s.openWikiProjectID != "" {
		activeProjectID := s.openWikiProjectID
		s.mu.Unlock()
		return nil, &OpenWikiBusyError{ActiveProjectID: activeProjectID}
	}
	s.openWikiProjectID = projectID
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			if s.openWikiProjectID == projectID {
				s.openWikiProjectID = ""
			}
			s.mu.Unlock()
		})
	}, nil
}

func (s *Service) export(projectID, projectRoot string) error {
	if s.exportRoot == nil {
		return nil
	}
	_, err := knowledgebase.ExportProjectKnowledge(projectID, projectRoot, s.exportRoot(projectID))
	return err
}

func validateProjectRequest(request ProjectRequest) error {
	if strings.TrimSpace(request.ProjectID) == "" {
		return fmt.Errorf("project id is empty")
	}
	info, err := os.Stat(request.ProjectRoot)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("project root is not a directory")
	}
	return nil
}

func readExistingKnowledge(projectRoot string) (map[string][]byte, error) {
	root := filepath.Join(projectRoot, filepath.FromSlash(DefaultKnowledgeRoot))
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".md" {
			return nil
		}
		relative, err := filepath.Rel(projectRoot, filePath)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = data
		return nil
	})
	if os.IsNotExist(err) {
		return files, nil
	}
	return files, err
}

func readCommittedExistingKnowledge(ctx context.Context, runner GitRunner, projectRoot, revision string) (map[string][]byte, error) {
	if strings.TrimSpace(revision) == "" {
		return nil, fmt.Errorf("committed KnowledgeBase revision is empty")
	}
	tracked, err := runner.Run(ctx, projectRoot, "ls-tree", "-r", "--name-only", "-z", revision, "--", knowledgebase.DefaultRoot)
	if err != nil {
		return nil, fmt.Errorf("list committed KnowledgeBase at %s: %w", revision, err)
	}
	if len(tracked) == 0 {
		return map[string][]byte{}, nil
	}
	archive, err := runner.Run(ctx, projectRoot, "archive", "--format=tar", revision, "--", knowledgebase.DefaultRoot)
	if err != nil {
		return nil, fmt.Errorf("read committed KnowledgeBase at %s: %w", revision, err)
	}
	files := map[string][]byte{}
	reader := tar.NewReader(bytes.NewReader(archive))
	for {
		header, nextErr := reader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return nil, nextErr
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		relative := normalizeRelativePath(header.Name)
		if relative == "" || relative == "." || strings.HasPrefix(relative, "../") ||
			!strings.HasPrefix(relative, knowledgebase.DefaultRoot+"/") ||
			strings.ToLower(filepath.Ext(relative)) != ".md" {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, header.Size))
		if readErr != nil {
			return nil, readErr
		}
		files[relative] = data
	}
	return files, nil
}

func validateGeneratedBundle(projectRoot string, generated map[string][]byte) (ProposalValidation, error) {
	tempRoot, err := os.MkdirTemp("", "nexus-kb-validation-*")
	if err != nil {
		return ProposalValidation{}, err
	}
	defer os.RemoveAll(tempRoot)
	sourceKnowledge := filepath.Join(projectRoot, knowledgebase.DefaultRoot)
	targetKnowledge := filepath.Join(tempRoot, knowledgebase.DefaultRoot)
	if err := copyDirectory(sourceKnowledge, targetKnowledge); err != nil {
		return ProposalValidation{}, err
	}
	if err := os.MkdirAll(targetKnowledge, 0o755); err != nil {
		return ProposalValidation{}, err
	}
	generatedPaths := make(map[string]bool, len(generated))
	for relative := range generated {
		generatedPaths[normalizeRelativePath(relative)] = true
	}
	projectKnowledge := filepath.Join(targetKnowledge, "project")
	if err := filepath.WalkDir(projectKnowledge, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".md" {
			return nil
		}
		relative, err := filepath.Rel(tempRoot, filePath)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if generatedPaths[relative] || !isFlatGeneratedProjectPath(relative) {
			return nil
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		frontmatter, _, _ := knowledgebase.ParseFrontmatter(string(data))
		if frontmatter.ManagedBy == "openwiki" {
			return os.Remove(filePath)
		}
		return nil
	}); err != nil {
		return ProposalValidation{}, err
	}
	for relative, content := range map[string]string{
		"KnowledgeBase/index.md": "# Knowledge Base\n",
		"KnowledgeBase/log.md":   "# Knowledge Log\n",
	} {
		target, _ := SafeProjectPath(tempRoot, relative)
		if _, err := os.Stat(target); os.IsNotExist(err) {
			if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
				return ProposalValidation{}, err
			}
		}
	}
	for relative, data := range generated {
		if !isWritableKnowledgePath(relative) || relative == ProfileRelativePath {
			return ProposalValidation{}, fmt.Errorf("invalid generated path %s", relative)
		}
		target, err := SafeProjectPath(tempRoot, relative)
		if err != nil {
			return ProposalValidation{}, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return ProposalValidation{}, err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return ProposalValidation{}, err
		}
	}
	report, err := knowledgebase.Validate(tempRoot)
	if err != nil {
		return ProposalValidation{}, err
	}
	validation := ProposalValidation{Valid: report.Summary.Errors == 0, Errors: []string{}, Warnings: []string{}}
	for _, issue := range report.Issues {
		message := issue.Path + ": " + issue.Message
		if issue.Severity == "error" {
			validation.Errors = append(validation.Errors, message)
		} else {
			validation.Warnings = append(validation.Warnings, message)
		}
	}
	return validation, nil
}

func ensureKnowledgeScaffold(projectRoot string, generated map[string][]byte) error {
	if generated == nil {
		return fmt.Errorf("generated knowledge bundle is nil")
	}
	scaffold := map[string]string{
		"KnowledgeBase/index.md": "# Knowledge Base\n\n- [Project knowledge](project/index.md) - Generated and reviewed project-specific knowledge.\n",
		"KnowledgeBase/log.md":   "# Knowledge Log\n\n- Knowledge sync initialized through a reviewed Nexus Proposal.\n",
	}
	for relative, content := range scaffold {
		if _, exists := generated[relative]; exists {
			continue
		}
		target, err := SafeProjectPath(projectRoot, relative)
		if err != nil {
			return err
		}
		if _, err := os.Stat(target); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		generated[relative] = []byte(content)
	}
	return nil
}

func copyDirectory(source, destination string) error {
	return filepath.WalkDir(source, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, filePath)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func validationWarnings(report knowledgebase.ValidationReport) []string {
	var warnings []string
	for _, issue := range report.Issues {
		warnings = append(warnings, issue.Severity+": "+issue.Path+": "+issue.Message)
	}
	return warnings
}

func knowledgeHash(projectRoot string) (string, error) {
	files, err := readExistingKnowledge(projectRoot)
	if err != nil {
		return "", err
	}
	keys := sortedMapKeys(files)
	hash := sha256.New()
	for _, key := range keys {
		hash.Write([]byte(key))
		hash.Write([]byte{0})
		hash.Write(files[key])
		hash.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}
