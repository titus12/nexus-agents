package migration

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nexus-agents/internal/catalog"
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
	CodeGraphExisted   bool           `json:"codeGraphExisted"`
}

func newMigrationLog(project ProjectRef, preview catalog.TemplateInitializationPreview) (migrationLog, error) {
	log := migrationLog{
		ProjectID:          project.ID,
		Root:               project.Root,
		GraphifyOutExisted: directoryExists(filepath.Join(project.Root, "graphify-out")),
		CodeGraphExisted:   directoryExists(filepath.Join(project.Root, ".codegraph")),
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
	for _, write := range preview.Writes {
		switch write.Action {
		case "create", "update":
			if err := add(write.RelativePath); err != nil {
				return migrationLog{}, err
			}
		}
	}
	if err := add("KnowledgeBase/Setting.yaml"); err != nil {
		return migrationLog{}, err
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
	if !log.GraphifyOutExisted {
		rememberIfExists(&firstErr, os.RemoveAll(filepath.Join(log.Root, "graphify-out")))
	}
	if !log.CodeGraphExisted {
		rememberIfExists(&firstErr, os.RemoveAll(filepath.Join(log.Root, ".codegraph")))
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
