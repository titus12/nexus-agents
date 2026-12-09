package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/projectjobs"
)

var ErrMigrationRunning = errors.New("a migration is already running for this project")
var ErrPreflightFailed = errors.New("migration preflight failed")

type MigrateStep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type MapJobRef struct {
	JobID string `json:"jobId"`
}

type MigrateResult struct {
	Steps  []MigrateStep `json:"steps"`
	MapJob *MapJobRef    `json:"mapJob,omitempty"`
}

type MigratorOptions struct {
	Runner              Runner
	StateDir            string
	PreviewInit         func(catalog.TemplateInitializationInput) (catalog.TemplateInitializationPreview, error)
	ApplyInit           func(catalog.TemplateInitializationInput) (catalog.TemplateInitializationResult, error)
	RegisterJobs        func(projectID, root string)
	StartMapJob         func(ctx context.Context, projectID, root string) (string, error)
	History             *projectjobs.History
	GeneratorConfigured func() bool
	GraphBuildLimit     time.Duration
}

type Migrator struct {
	opts    MigratorOptions
	mu      sync.Mutex
	running map[string]bool
}

func NewMigrator(options MigratorOptions) *Migrator {
	if options.Runner == nil {
		options.Runner = ExecRunner{}
	}
	if options.PreviewInit == nil {
		options.PreviewInit = catalog.PreviewTemplateInitialization
	}
	if options.ApplyInit == nil {
		options.ApplyInit = catalog.ApplyTemplateInitialization
	}
	if options.StateDir == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			options.StateDir = filepath.Join(".nexus", "migration")
		} else {
			options.StateDir = filepath.Join(home, ".nexus", "migration")
		}
	}
	if options.GraphBuildLimit <= 0 {
		options.GraphBuildLimit = knowledgesync.GraphBuildLimit()
	}
	if options.GeneratorConfigured == nil {
		options.GeneratorConfigured = defaultGeneratorConfigured
	}
	return &Migrator{opts: options, running: map[string]bool{}}
}

func defaultGeneratorConfigured() bool {
	return knowledgesync.OpenWikiConfigured()
}

func (m *Migrator) runner() Runner {
	if m.opts.Runner == nil {
		return ExecRunner{}
	}
	return m.opts.Runner
}

func (m *Migrator) generatorConfigured() bool {
	if m.opts.GeneratorConfigured == nil {
		return defaultGeneratorConfigured()
	}
	return m.opts.GeneratorConfigured()
}

func (m *Migrator) Migrate(ctx context.Context, project ProjectRef) (MigrateResult, error) {
	if strings.TrimSpace(project.ID) == "" || strings.TrimSpace(project.Root) == "" {
		return MigrateResult{}, fmt.Errorf("project id and root are required")
	}
	m.mu.Lock()
	if m.running[project.ID] {
		m.mu.Unlock()
		return MigrateResult{}, ErrMigrationRunning
	}
	m.running[project.ID] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, project.ID)
		m.mu.Unlock()
	}()

	report := m.Preflight(ctx, project)
	if !report.OK {
		detail := "前置检查未通过"
		for _, item := range report.Items {
			if item.Blocking && !item.OK {
				detail = item.Name + ": " + item.Detail
				break
			}
		}
		return MigrateResult{}, fmt.Errorf("%w: %s", ErrPreflightFailed, detail)
	}
	if err := m.RecoverPending(project.ID, project.Root); err != nil {
		return MigrateResult{}, err
	}
	profile, profileErr := knowledgesync.LoadProfile(project.Root)
	if profileErr != nil && !errors.Is(profileErr, knowledgesync.ErrProfileNotFound) {
		return MigrateResult{}, profileErr
	}
	if errors.Is(profileErr, knowledgesync.ErrProfileNotFound) {
		profile = knowledgesync.DefaultProfile()
	}
	head := m.readHead(ctx, project.Root)
	historyEntry := projectjobs.HistoryEntry{Kind: "migrate", Commit: head, At: time.Now()}
	result := MigrateResult{Steps: make([]MigrateStep, 0, 6)}
	fail := func(step MigrateStep, err error) (MigrateResult, error) {
		result.Steps = append(result.Steps, step)
		historyEntry.OK = false
		historyEntry.Summary = summarizeSteps(result.Steps)
		historyEntry.Reason = boundedText(err.Error(), 500)
		if m.opts.History != nil {
			m.opts.History.Record(project.ID, historyEntry)
		}
		return result, err
	}

	if profile.Migration.Version >= knowledgesync.CurrentMigrationVersion && fileExists(filepath.Join(project.Root, "graphify-out", "graph.json")) {
		result.Steps = append(result.Steps, MigrateStep{ID: "already-migrated", Name: "已迁移", Status: "skipped", Detail: "项目已完成迁移"})
		if m.opts.RegisterJobs != nil {
			m.opts.RegisterJobs(project.ID, project.Root)
		}
		return result, nil
	}

	input := catalog.TemplateInitializationInput{TargetPath: project.Root, ProjectType: resolveProjectType(project)}
	preview, err := m.opts.PreviewInit(input)
	if err != nil {
		return fail(MigrateStep{ID: "snapshot", Name: "项目快照", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	log, err := newMigrationLog(project, preview)
	if err != nil {
		return fail(MigrateStep{ID: "snapshot", Name: "项目快照", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	if err := m.saveLog(log); err != nil {
		return fail(MigrateStep{ID: "snapshot", Name: "项目快照", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	rollback := func() {
		if restoreErr := m.restore(log); restoreErr != nil {
			logf("migration rollback project=%s error=%v", project.ID, restoreErr)
		}
		_ = m.removeLog(project.ID)
	}

	if err := knowledgesync.SaveProfile(project.Root, profile); err != nil {
		rollback()
		return fail(MigrateStep{ID: "settings", Name: "写入配置", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	result.Steps = append(result.Steps, MigrateStep{ID: "settings", Name: "写入配置", Status: "ok", Detail: "Setting.yaml 已更新"})

	if _, err := m.opts.ApplyInit(input); err != nil {
		rollback()
		return fail(MigrateStep{ID: "templates", Name: "写入 agent 配置与规则", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	result.Steps = append(result.Steps, MigrateStep{ID: "templates", Name: "写入 agent 配置与规则", Status: "ok", Detail: "opencode、Codex、Claude Code 配置已写入"})

	integrationSteps, err := m.InstallIntegration(ctx, project.Root)
	if err != nil {
		rollback()
		failed := integrationSteps[len(integrationSteps)-1]
		result.Steps = append(result.Steps, integrationSteps[:len(integrationSteps)-1]...)
		return fail(failed, err)
	}
	result.Steps = append(result.Steps, integrationSteps...)
	result.Steps = append(result.Steps, removeRetiredRoutingRule(project.Root))

	if err := m.buildGraph(ctx, project.Root); err != nil {
		rollback()
		return fail(MigrateStep{ID: "graph", Name: "首次建图", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	result.Steps = append(result.Steps, MigrateStep{ID: "graph", Name: "首次建图", Status: "ok", Detail: "graphify-out/graph.json 已生成"})

	profile.Migration.Version = knowledgesync.CurrentMigrationVersion
	if err := knowledgesync.SaveProfile(project.Root, profile); err != nil {
		rollback()
		return fail(MigrateStep{ID: "marker", Name: "写入迁移标记", Status: "failed", Detail: boundedText(err.Error(), 300)}, err)
	}
	result.Steps = append(result.Steps, MigrateStep{ID: "marker", Name: "写入迁移标记", Status: "ok", Detail: fmt.Sprintf("migration.version=%d", knowledgesync.CurrentMigrationVersion)})
	_ = m.removeLog(project.ID)

	if m.opts.RegisterJobs != nil {
		m.opts.RegisterJobs(project.ID, project.Root)
		result.Steps = append(result.Steps, MigrateStep{ID: "register", Name: "注册后台任务", Status: "ok", Detail: "图谱刷新与地图维护已注册"})
	} else {
		result.Steps = append(result.Steps, MigrateStep{ID: "register", Name: "注册后台任务", Status: "skipped", Detail: "未配置任务注册"})
	}

	if m.opts.StartMapJob != nil {
		jobID, mapErr := m.opts.StartMapJob(ctx, project.ID, project.Root)
		if mapErr != nil {
			result.Steps = append(result.Steps, MigrateStep{ID: "map", Name: "生成地图", Status: "failed", Detail: boundedText(mapErr.Error(), 300)})
			historyEntry.Reason = "map generation failed: " + boundedText(mapErr.Error(), 300)
		} else {
			result.MapJob = &MapJobRef{JobID: jobID}
			result.Steps = append(result.Steps, MigrateStep{ID: "map", Name: "生成地图", Status: "queued", Detail: "地图生成任务已启动"})
		}
	}

	// The CodeGraph index cannot be restored once deleted, so it goes last, after every step that
	// could still fail and roll the migration back. A failure here is reported, not fatal.
	if cleanup, existed := removeRetiredCodeGraphIndex(project.Root); existed {
		result.Steps = append(result.Steps, cleanup)
		if cleanup.Status == "failed" {
			historyEntry.Reason = "codegraph cleanup failed: " + cleanup.Detail
		}
	}

	historyEntry.OK = true
	historyEntry.Summary = summarizeSteps(result.Steps)
	if m.opts.History != nil {
		m.opts.History.Record(project.ID, historyEntry)
	}
	logf("migration project=%s status=done steps=%s", project.ID, summarizeSteps(result.Steps))
	return result, nil
}

func (m *Migrator) buildGraph(ctx context.Context, root string) error {
	limit := m.opts.GraphBuildLimit
	buildContext, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	output, err := m.runner().Run(buildContext, root, "graphify", "update", ".")
	if err == nil {
		if !fileExists(filepath.Join(root, "graphify-out", "graph.json")) {
			return fmt.Errorf("graphify update finished without graphify-out/graph.json")
		}
		return nil
	}
	detail := boundedOutputTail(string(output), 300)
	if errors.Is(buildContext.Err(), context.DeadlineExceeded) {
		if detail == "" {
			return fmt.Errorf("graphify update timed out after %s (raise %s for large repositories)", limit, knowledgesync.GraphBuildLimitEnv)
		}
		return fmt.Errorf("graphify update timed out after %s (raise %s for large repositories): %s", limit, knowledgesync.GraphBuildLimitEnv, detail)
	}
	if detail == "" {
		return fmt.Errorf("graphify update: %w", err)
	}
	return fmt.Errorf("graphify update: %w: %s", err, detail)
}

func (m *Migrator) readHead(ctx context.Context, root string) string {
	readContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	output, err := m.runner().Run(readContext, root, "git", "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func resolveProjectType(project ProjectRef) string {
	switch projectType := strings.ToLower(strings.TrimSpace(project.ProjectType)); projectType {
	case catalog.TemplateProjectTypeGo, catalog.TemplateProjectTypeUnity, catalog.TemplateProjectTypeDotNet:
		return projectType
	default:
		return detectProjectType(project.Root)
	}
}

func detectProjectType(root string) string {
	if fileExists(filepath.Join(root, "go.mod")) {
		return catalog.TemplateProjectTypeGo
	}
	if directoryExists(filepath.Join(root, "ProjectSettings")) && directoryExists(filepath.Join(root, "Assets")) {
		return catalog.TemplateProjectTypeUnity
	}
	if matches, _ := filepath.Glob(filepath.Join(root, "*.csproj")); len(matches) > 0 {
		return catalog.TemplateProjectTypeDotNet
	}
	return catalog.TemplateProjectTypeGeneral
}

func fileExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && !stat.IsDir()
}

func summarizeSteps(steps []MigrateStep) string {
	parts := make([]string, 0, len(steps))
	for _, step := range steps {
		parts = append(parts, step.ID+"="+step.Status)
	}
	return strings.Join(parts, "; ")
}

func logf(format string, args ...any) {
	// Migration logs are intentionally short: no prompts and no credentials.
	prefixed := "[migration] " + format
	fmt.Fprintf(os.Stderr, prefixed+"\n", args...)
}

func writeJSONFile(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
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
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
