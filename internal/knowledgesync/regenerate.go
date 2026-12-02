package knowledgesync

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/projectjobs"
)

var ErrRegenerateConflict = errors.New("knowledge map regeneration is not allowed")
var ErrRegenerateRunning = errors.New("knowledge map regeneration is already running")

var regenerateRename = os.Rename

type JobRef struct {
	JobID string `json:"jobId"`
}

type ReplacePreviewFile struct {
	Path      string `json:"path"`
	ManagedBy string `json:"managedBy"`
}

type ReplacePreview struct {
	Total int                  `json:"total"`
	Files []ReplacePreviewFile `json:"files"`
}

type RegenerateStatus struct {
	JobID      string `json:"jobId,omitempty"`
	State      string `json:"state"`
	Phase      string `json:"phase,omitempty"`
	Message    string `json:"message,omitempty"`
	Done       int    `json:"done,omitempty"`
	Total      int    `json:"total,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

type regenerateJob struct {
	mu     sync.Mutex
	status RegenerateStatus
	cancel context.CancelFunc
}

func newRegenerateJob(jobID string) *regenerateJob {
	return &regenerateJob{
		status: RegenerateStatus{
			JobID:     jobID,
			State:     "running",
			Phase:     knowledgemap.PhaseScan,
			Message:   "正在准备重新生成地图",
			StartedAt: time.Now().UTC().Format(time.RFC3339),
		},
	}
}

func (j *regenerateJob) set(update func(*RegenerateStatus)) {
	j.mu.Lock()
	update(&j.status)
	j.mu.Unlock()
}

func (j *regenerateJob) snapshot() RegenerateStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

func (j *regenerateJob) progress(event knowledgemap.ProgressEvent) {
	j.set(func(status *RegenerateStatus) {
		if event.Phase != "" {
			status.Phase = event.Phase
		}
		if event.Message != "" {
			status.Message = event.Message
		}
		status.Done = event.Done
		status.Total = event.Total
	})
}

func (s *Service) ReplacePreview(ctx context.Context, request ProjectRequest) (ReplacePreview, error) {
	if err := validateProjectRequest(request); err != nil {
		return ReplacePreview{}, err
	}
	projectDir := filepath.Join(request.ProjectRoot, filepath.FromSlash(knowledgemapProjectRelative))
	files := make([]ReplacePreviewFile, 0)
	err := filepath.Walk(projectDir, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info == nil || info.IsDir() {
			return nil
		}
		// .gitkeep is recreated with the new map, so it is not a document the
		// user is about to lose.
		if info.Name() == ".gitkeep" {
			return nil
		}
		relative, err := filepath.Rel(request.ProjectRoot, current)
		if err != nil {
			return err
		}
		data, _ := os.ReadFile(current)
		files = append(files, ReplacePreviewFile{
			Path:      filepath.ToSlash(relative),
			ManagedBy: frontmatterManagedBy(data),
		})
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return ReplacePreview{}, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return ReplacePreview{Total: len(files), Files: files}, nil
}

func (s *Service) RegenerateMap(ctx context.Context, request ProjectRequest) (JobRef, error) {
	if err := validateProjectRequest(request); err != nil {
		return JobRef{}, err
	}
	if err := s.regenerateGuard(ctx, request.ProjectRoot); err != nil {
		return JobRef{}, err
	}
	s.regenerateMu.Lock()
	if existing := s.regenerateJobs[request.ProjectID]; existing != nil && existing.snapshot().State == "running" {
		s.regenerateMu.Unlock()
		return JobRef{}, ErrRegenerateRunning
	}
	jobID := fmt.Sprintf("map-%d", time.Now().UnixNano())
	runContext, cancel := context.WithCancel(context.Background())
	job := newRegenerateJob(jobID)
	job.cancel = cancel
	s.regenerateJobs[request.ProjectID] = job
	s.regenerateMu.Unlock()

	go s.runRegenerate(runContext, request, job)
	return JobRef{JobID: jobID}, nil
}

func (s *Service) RegenerateStatus(projectID string) RegenerateStatus {
	s.regenerateMu.Lock()
	job := s.regenerateJobs[projectID]
	s.regenerateMu.Unlock()
	if job != nil {
		return job.snapshot()
	}
	if s.history != nil {
		entries := s.history.List(projectID)["regenerate"]
		if len(entries) > 0 {
			entry := entries[0]
			status := RegenerateStatus{State: "done", StartedAt: entry.At.UTC().Format(time.RFC3339), FinishedAt: entry.At.UTC().Format(time.RFC3339)}
			if !entry.OK {
				status.State = "failed"
				status.Message = entry.Reason
			} else {
				status.Message = entry.Summary
			}
			return status
		}
	}
	return RegenerateStatus{State: "unknown"}
}

func (s *Service) cancelRegenerate(projectID string) {
	s.regenerateMu.Lock()
	job := s.regenerateJobs[projectID]
	s.regenerateMu.Unlock()
	if job != nil && job.cancel != nil {
		job.cancel()
	}
}

func (s *Service) runRegenerate(ctx context.Context, request ProjectRequest, job *regenerateJob) {
	started := time.Now()
	jobID := job.snapshot().JobID
	entry := projectjobs.HistoryEntry{Kind: "regenerate", At: started}
	head, _ := ReadGitState(ctx, s.git, request.ProjectRoot)
	entry.Commit = strings.TrimSpace(head.Head)

	fail := func(err error) {
		job.set(func(status *RegenerateStatus) {
			status.State = "failed"
			status.Phase = ""
			status.Message = boundedText(err.Error(), 500)
			status.Done = 0
			status.Total = 0
			status.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		})
		entry.OK = false
		entry.Reason = boundedText(err.Error(), 500)
		entry.Summary = "regeneration failed; old documents were kept"
		s.recordRegenerate(entry, request.ProjectID)
		log.Printf("[knowledge-map] regenerate project=%s status=failed error=%q", request.ProjectID, entry.Reason)
	}

	var warnings []string
	run := func(runContext context.Context) error {
		if err := s.regenerateGuard(runContext, request.ProjectRoot); err != nil {
			return err
		}
		stagingRoot := filepath.Join(request.ProjectRoot, "KnowledgeBase", ".map-staging-"+jobID)
		defer os.RemoveAll(stagingRoot)
		if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
			return err
		}
		existing, err := knowledgemap.Load(request.ProjectRoot)
		if err != nil {
			return err
		}
		generator, err := s.mapGeneratorFor(request.ProjectRoot, entry.Commit, existing)
		if err != nil {
			return err
		}
		generator.Progress = job.progress
		refs := make([]knowledgemap.DomainRef, 0, len(existing))
		for _, domain := range existing {
			refs = append(refs, knowledgemap.DomainRef{ID: domain.ID, Description: domain.Description})
		}
		domains, err := generator.GenerateDomains(runContext, refs)
		if err != nil {
			return err
		}
		warnings = append(warnings, generator.Warnings...)
		warnings = append(warnings, graphSeedWarnings(request.ProjectRoot, domains)...)
		warnings = append(warnings, knowledgemap.LanguageWarnings(MapLanguage(request.ProjectRoot), domains)...)
		if len(domains) == 0 {
			return fmt.Errorf("OpenWiki produced no map domains")
		}
		if err := ensureMapNotShrunk(existing, domains); err != nil {
			return err
		}
		for index, domain := range domains {
			if err := runContext.Err(); err != nil {
				return err
			}
			job.progress(knowledgemap.ProgressEvent{
				Phase:   knowledgemap.PhaseWrite,
				Message: fmt.Sprintf("正在写入 %d/%d 个领域", index+1, len(domains)),
				Done:    index + 1,
				Total:   len(domains),
			})
			if err := knowledgemap.SaveDomain(stagingRoot, domain, ""); err != nil {
				return err
			}
		}
		stagedProject := filepath.Join(stagingRoot, "KnowledgeBase", "project")
		if err := os.MkdirAll(stagedProject, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stagedProject, ".gitkeep"), nil, 0o644); err != nil {
			return err
		}
		if err := s.regenerateGuard(runContext, request.ProjectRoot); err != nil {
			return err
		}
		job.progress(knowledgemap.ProgressEvent{Phase: knowledgemap.PhaseWrite, Message: "正在替换旧的地图文档"})
		return replaceKnowledgeProject(request.ProjectRoot, stagedProject, jobID)
	}

	var err error
	if s.exclusive != nil {
		err = s.exclusive(ctx, request.ProjectID, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		fail(err)
		return
	}
	message := "map regenerated and old documents replaced"
	if len(warnings) > 0 {
		message = fmt.Sprintf("%s; %d warnings, first: %s", message, len(warnings), boundedText(warnings[0], 200))
	}
	job.set(func(status *RegenerateStatus) {
		status.State = "done"
		status.Phase = knowledgemap.PhaseDone
		status.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		status.Message = message
		status.Done = 1
		status.Total = 1
	})
	entry.OK = true
	entry.Summary = message
	s.recordRegenerate(entry, request.ProjectID)
	log.Printf("[knowledge-map] regenerate project=%s status=done duration_ms=%d warnings=%d", request.ProjectID, time.Since(started).Milliseconds(), len(warnings))
}

const knowledgemapProjectRelative = "KnowledgeBase/project"

func (s *Service) mapGeneratorFor(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error) {
	if s.mapGenerator != nil {
		return s.mapGenerator(root, head, existing)
	}
	navigator, err := NewOpenWikiNavigator()
	if err != nil {
		return nil, err
	}
	return &knowledgemap.Generator{Root: root, Navigator: navigator, Head: head, Existing: existing, Language: MapLanguage(root)}, nil
}

func (s *Service) recordRegenerate(entry projectjobs.HistoryEntry, projectID string) {
	if s.history != nil {
		s.history.Record(projectID, entry)
	}
}

// ensureMapNotShrunk refuses a regenerated map that covers far less of the
// project than the map it would replace. OpenWiki occasionally returns a single
// Domain for a project that already has several; replacing in that case would
// silently drop everything else.
func ensureMapNotShrunk(existing, generated []knowledgemap.Domain) error {
	if len(existing) < 3 || len(generated)*2 >= len(existing) {
		return nil
	}
	return fmt.Errorf("OpenWiki returned %d domains for a project that already has %d; old map kept", len(generated), len(existing))
}

func replaceKnowledgeProject(root, stagedProject, jobID string) error {
	parent := filepath.Join(root, "KnowledgeBase")
	current := filepath.Join(parent, "project")
	backup := filepath.Join(parent, "project.old-"+jobID)
	movedOld := false
	if _, err := os.Stat(current); err == nil {
		if err := regenerateRename(current, backup); err != nil {
			return fmt.Errorf("move old map aside: %w", err)
		}
		movedOld = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := regenerateRename(stagedProject, current); err != nil {
		if movedOld {
			_ = regenerateRename(backup, current)
		}
		return fmt.Errorf("move regenerated map into place: %w", err)
	}
	if movedOld {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func (s *Service) regenerateGuard(ctx context.Context, root string) error {
	guardContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	output, err := s.git.Run(guardContext, root, "status", "--porcelain", "-uall", "--", knowledgemapProjectRelative)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if index := strings.Index(path, " -> "); index >= 0 {
			path = strings.TrimSpace(path[index+4:])
		}
		if path == "" || strings.HasSuffix(path, "/.gitkeep") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if readErr != nil {
			return fmt.Errorf("%w: %s has uncommitted changes", ErrRegenerateConflict, path)
		}
		if frontmatterManagedBy(data) != "nexus-map" {
			return fmt.Errorf("%w: %s has uncommitted changes", ErrRegenerateConflict, path)
		}
	}
	return nil
}

func frontmatterManagedBy(data []byte) string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	if !strings.HasPrefix(strings.TrimLeft(text, " \t\n"), "---\n") {
		return ""
	}
	lines := strings.Split(text, "\n")
	inFrontmatter := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			if inFrontmatter {
				break
			}
			inFrontmatter = true
			continue
		}
		if !inFrontmatter {
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok || strings.TrimSpace(key) != "managedBy" {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), "\"'")
	}
	return ""
}
