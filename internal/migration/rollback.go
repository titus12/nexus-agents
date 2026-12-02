package migration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgesync"
)

type snapshotFile struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Content []byte `json:"content,omitempty"`
}

type migrationLog struct {
	ProjectID          string         `json:"projectId"`
	Root               string         `json:"root"`
	Files              []snapshotFile `json:"files"`
	GraphifyOutExisted bool           `json:"graphifyOutExisted"`
	// SkipGraphifyOutCleanup keeps an integration-only snapshot from deleting graphify-out on
	// rollback. Migration snapshots leave it false so recovery still removes the graph they built.
	SkipGraphifyOutCleanup bool `json:"skipGraphifyOutCleanup,omitempty"`
	// GitHooksExisted records whether graphify's git hooks were already installed, so a rollback
	// removes only the hooks this migration added.
	GitHooksExisted bool `json:"gitHooksExisted"`
}

func newMigrationLog(project ProjectRef, preview catalog.TemplateInitializationPreview) (migrationLog, error) {
	paths := make([]string, 0, len(preview.Writes)+1+len(integrationSnapshotPaths))
	for _, write := range preview.Writes {
		switch write.Action {
		case "create", "update":
			paths = append(paths, write.RelativePath)
		}
	}
	paths = append(paths, "KnowledgeBase/Setting.yaml")
	paths = append(paths, integrationSnapshotPaths...)
	return newSnapshotLog(project, paths)
}

// newIntegrationLog snapshots only the files graphify's installers touch.
func newIntegrationLog(project ProjectRef) (migrationLog, error) {
	log, err := newSnapshotLog(project, integrationSnapshotPaths)
	if err != nil {
		return migrationLog{}, err
	}
	log.SkipGraphifyOutCleanup = true
	return log, nil
}

func newSnapshotLog(project ProjectRef, relativePaths []string) (migrationLog, error) {
	log := migrationLog{
		ProjectID:          project.ID,
		Root:               project.Root,
		GraphifyOutExisted: directoryExists(filepath.Join(project.Root, "graphify-out")),
		GitHooksExisted:    knowledgesync.GraphifyGitHooksInstalled(project.Root),
	}
	seen := map[string]bool{}
	add := func(relative string) error {
		relative = filepath.ToSlash(strings.TrimSpace(relative))
		if relative == "" || seen[relative] {
			return nil
		}
		seen[relative] = true
		absolute := filepath.Join(project.Root, filepath.FromSlash(relative))
		data, err := os.ReadFile(absolute)
		if err != nil {
			if os.IsNotExist(err) {
				log.Files = append(log.Files, snapshotFile{Path: relative})
				return nil
			}
			return err
		}
		log.Files = append(log.Files, snapshotFile{Path: relative, Existed: true, Content: data})
		return nil
	}
	for _, relative := range relativePaths {
		if err := add(relative); err != nil {
			return migrationLog{}, err
		}
	}
	return log, nil
}

func (m *Migrator) logPath(projectID string) string {
	return filepath.Join(m.opts.StateDir, safeProjectID(projectID)+".json")
}

func safeProjectID(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			builder.WriteRune('_')
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func (m *Migrator) saveLog(log migrationLog) error {
	return writeJSONFile(m.logPath(log.ProjectID), log)
}

func (m *Migrator) removeLog(projectID string) error {
	err := os.Remove(m.logPath(projectID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (m *Migrator) loadLog(projectID string) (migrationLog, bool) {
	data, err := os.ReadFile(m.logPath(projectID))
	if err != nil {
		return migrationLog{}, false
	}
	var log migrationLog
	if err := json.Unmarshal(data, &log); err != nil {
		return migrationLog{}, false
	}
	return log, true
}

func (m *Migrator) RecoverPending(projectID, projectRoot string) error {
	log, ok := m.loadLog(projectID)
	if !ok {
		return nil
	}
	if strings.TrimSpace(log.Root) == "" {
		log.Root = projectRoot
	}
	if err := m.restore(log); err != nil {
		return fmt.Errorf("recover interrupted migration: %w", err)
	}
	return m.removeLog(projectID)
}

func (m *Migrator) restore(log migrationLog) error {
	var firstErr error
	remember := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	// Uninstall first: it also edits .gitattributes, and the snapshot restore below then sets
	// every file back to exactly its original content.
	if !log.GitHooksExisted && knowledgesync.GraphifyGitHooksInstalled(log.Root) {
		hookContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		remember(uninstallGitHooks(hookContext, m.runner(), log.Root))
		cancel()
	}
	for _, file := range log.Files {
		target := filepath.Join(log.Root, filepath.FromSlash(file.Path))
		if !file.Existed {
			if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
				remember(err)
			}
			removeEmptyParents(filepath.Dir(target), log.Root)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			remember(err)
			continue
		}
		if err := os.WriteFile(target, file.Content, 0o644); err != nil {
			remember(err)
		}
	}
	if !log.SkipGraphifyOutCleanup && !log.GraphifyOutExisted {
		rememberIfExists(&firstErr, os.RemoveAll(filepath.Join(log.Root, "graphify-out")))
	}
	return firstErr
}

func rememberIfExists(target *error, err error) {
	if err != nil && *target == nil {
		*target = err
	}
}

func removeEmptyParents(directory, root string) {
	root = filepath.Clean(root)
	for {
		directory = filepath.Clean(directory)
		if directory == root || !strings.HasPrefix(directory, root) {
			return
		}
		entries, err := os.ReadDir(directory)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(directory); err != nil {
			return
		}
		directory = filepath.Dir(directory)
	}
}

func directoryExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && stat.IsDir()
}

// RecoverInterrupted restores projects whose previous migration process exited
// before writing the completion marker.
func RecoverInterrupted(stateDir string, projects []ProjectRef) {
	migrator := NewMigrator(MigratorOptions{StateDir: stateDir})
	for _, project := range projects {
		if err := migrator.RecoverPending(project.ID, project.Root); err != nil {
			logf("recover project=%s error=%v", project.ID, err)
		}
	}
}
