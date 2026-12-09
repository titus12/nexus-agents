package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type UserProjectRecord struct {
	ProjectID                 string            `json:"projectId"`
	ProjectName               string            `json:"projectName"`
	Path                      string            `json:"path"`
	RepoKey                   string            `json:"repoKey"`
	ProjectType               string            `json:"projectType,omitempty"`
	ImportedAt                string            `json:"importedAt"`
	LastScannedAt             string            `json:"lastScannedAt"`
	TemplateSyncFiles         map[string]string `json:"templateSyncFiles,omitempty"`
	TemplateSyncInitialized   bool              `json:"templateSyncInitialized,omitempty"`
	TemplateSyncSchemaVersion int               `json:"templateSyncSchemaVersion,omitempty"`
	TemplateRevision          string            `json:"templateRevision,omitempty"`
	TemplateSyncedAt          string            `json:"templateSyncedAt,omitempty"`
	ProjectOwnedPaths         []string          `json:"projectOwnedPaths,omitempty"`
}

type UserProjectIndex struct {
	Version       int                 `json:"version"`
	Projects      []UserProjectRecord `json:"projects"`
	ProjectGroups []ProjectGroup      `json:"projectGroups,omitempty"`
}

func prepareImportedProject(name string, projectPath string) (string, string, error) {
	if projectPath == "" {
		return "", "", fmt.Errorf("project path is empty")
	}
	localPath, err := filepath.Abs(projectPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve project path: %w", err)
	}
	stat, err := os.Stat(localPath)
	if err != nil {
		return "", "", fmt.Errorf("stat project path: %w", err)
	}
	if !stat.IsDir() {
		return "", "", fmt.Errorf("project path %s is not a directory", localPath)
	}
	return localPath, detectRepoKey(localPath, name), nil
}

func readUserProjectIndex() (UserProjectIndex, bool) {
	var data []byte
	for _, candidate := range []string{userNexusPath(), legacyUserNexusPath()} {
		stat, err := os.Stat(candidate)
		if err != nil || stat.IsDir() {
			continue
		}
		data, err = os.ReadFile(candidate)
		if err == nil {
			break
		}
	}
	if len(data) == 0 {
		return UserProjectIndex{}, false
	}
	var index UserProjectIndex
	if err := json.Unmarshal(stripUTF8BOM(data), &index); err != nil {
		return UserProjectIndex{}, false
	}
	if index.Version == 0 {
		index.Version = 1
	}
	if index.Projects == nil {
		index.Projects = []UserProjectRecord{}
	}
	if index.ProjectGroups == nil {
		index.ProjectGroups = []ProjectGroup{}
	}
	return index, true
}

func writeUserProjectIndex(index UserProjectIndex) error {
	if index.Version == 0 {
		index.Version = 1
	}
	if len(index.Projects) == 0 && len(index.ProjectGroups) == 0 {
		if err := os.Remove(userNexusPath()); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove user project index: %w", err)
		}
		_ = os.Remove(userNexusRoot())
		return nil
	}
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal user project index: %w", err)
	}
	data = append(data, '\n')
	if err := prepareUserNexusDirectory(); err != nil {
		return err
	}
	if err := os.WriteFile(userNexusPath(), data, 0o644); err != nil {
		return fmt.Errorf("write user project index: %w", err)
	}
	return nil
}

func prepareUserNexusDirectory() error {
	root := userNexusRoot()
	stat, err := os.Stat(root)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return fmt.Errorf("create user .nexus directory: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat user .nexus path: %w", err)
	}
	if stat.IsDir() {
		return nil
	}

	legacyPath := root + ".projects-legacy.json"
	if err := os.Remove(legacyPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale legacy project index: %w", err)
	}
	if err := os.Rename(root, legacyPath); err != nil {
		return fmt.Errorf("preserve legacy user .nexus project index: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		_ = os.Rename(legacyPath, root)
		return fmt.Errorf("create user .nexus directory: %w", err)
	}
	return nil
}

func upsertUserProjectRecord(record UserProjectRecord) error {
	index, _ := readUserProjectIndex()
	now := time.Now().Format(time.RFC3339)
	if record.ImportedAt == "" {
		record.ImportedAt = now
	}
	if record.LastScannedAt == "" {
		record.LastScannedAt = now
	}
	replaced := false
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, record.Path) {
			if record.ImportedAt == "" {
				record.ImportedAt = index.Projects[i].ImportedAt
			}
			if record.TemplateSyncFiles == nil {
				record.TemplateSyncFiles = cloneTemplateSyncFileHashes(index.Projects[i].TemplateSyncFiles)
			}
			if index.Projects[i].TemplateSyncInitialized {
				record.TemplateSyncInitialized = true
			}
			if record.TemplateSyncSchemaVersion == 0 {
				record.TemplateSyncSchemaVersion = index.Projects[i].TemplateSyncSchemaVersion
			}
			if record.TemplateRevision == "" {
				record.TemplateRevision = index.Projects[i].TemplateRevision
			}
			if record.TemplateSyncedAt == "" {
				record.TemplateSyncedAt = index.Projects[i].TemplateSyncedAt
			}
			if record.ProjectOwnedPaths == nil {
				record.ProjectOwnedPaths = append([]string(nil), index.Projects[i].ProjectOwnedPaths...)
			}
			index.Projects[i] = record
			replaced = true
			break
		}
	}
	if !replaced {
		index.Projects = append(index.Projects, record)
	}
	return writeUserProjectIndex(index)
}

func projectTemplateSyncFiles(projectPath string) map[string]string {
	index, ok := readUserProjectIndex()
	if !ok {
		return nil
	}
	for _, record := range index.Projects {
		if sameProjectPath(record.Path, projectPath) {
			return cloneTemplateSyncFileHashes(record.TemplateSyncFiles)
		}
	}
	return nil
}

func projectTemplateSyncVersion(projectPath string) (int, string, string) {
	index, ok := readUserProjectIndex()
	if !ok {
		return 0, "", ""
	}
	for _, record := range index.Projects {
		if sameProjectPath(record.Path, projectPath) {
			return record.TemplateSyncSchemaVersion, record.TemplateRevision, record.TemplateSyncedAt
		}
	}
	return 0, "", ""
}

func projectTemplateSyncHistoryNeeded(projectPath string) bool {
	index, ok := readUserProjectIndex()
	if ok {
		for _, record := range index.Projects {
			if sameProjectPath(record.Path, projectPath) {
				return !record.TemplateSyncInitialized
			}
		}
	}
	return true
}

func persistProjectTemplateSyncFiles(project Project, files map[string]string, revision string, syncedAt string) error {
	projectPath := projectLocalRoot(project)
	if projectPath == "" {
		return fmt.Errorf("project %s has no local path for template sync metadata", project.ID)
	}
	if syncedAt == "" {
		syncedAt = time.Now().UTC().Format(time.RFC3339)
	}
	index, _ := readUserProjectIndex()
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, projectPath) {
			index.Projects[i].TemplateSyncFiles = cloneTemplateSyncFileHashes(files)
			index.Projects[i].TemplateSyncInitialized = true
			index.Projects[i].TemplateSyncSchemaVersion = 1
			index.Projects[i].TemplateRevision = revision
			index.Projects[i].TemplateSyncedAt = syncedAt
			return writeUserProjectIndex(index)
		}
	}
	now := time.Now().Format(time.RFC3339)
	index.Projects = append(index.Projects, UserProjectRecord{
		ProjectID:                 project.ID,
		ProjectName:               project.Name,
		Path:                      projectPath,
		RepoKey:                   project.RepoKey,
		ProjectType:               project.ProjectType,
		ImportedAt:                now,
		LastScannedAt:             now,
		TemplateSyncFiles:         cloneTemplateSyncFileHashes(files),
		TemplateSyncInitialized:   true,
		TemplateSyncSchemaVersion: 1,
		TemplateRevision:          revision,
		TemplateSyncedAt:          syncedAt,
	})
	return writeUserProjectIndex(index)
}

func cloneTemplateSyncFileHashes(files map[string]string) map[string]string {
	if files == nil {
		return nil
	}
	cloned := make(map[string]string, len(files))
	for path, hash := range files {
		cloned[path] = hash
	}
	return cloned
}

func projectOwnedPaths(projectPath string) map[string]bool {
	index, ok := readUserProjectIndex()
	if !ok {
		return map[string]bool{}
	}
	for _, record := range index.Projects {
		if sameProjectPath(record.Path, projectPath) {
			owned := make(map[string]bool, len(record.ProjectOwnedPaths))
			for _, p := range record.ProjectOwnedPaths {
				normalized := normalizeProjectRelativePath(p)
				if normalized != "" {
					owned[normalized] = true
				}
			}
			return owned
		}
	}
	return map[string]bool{}
}

func addProjectOwnedPaths(project Project, paths []string) error {
	projectPath := projectLocalRoot(project)
	if projectPath == "" || len(paths) == 0 {
		return nil
	}
	index, _ := readUserProjectIndex()
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, projectPath) {
			existing := make(map[string]bool, len(index.Projects[i].ProjectOwnedPaths)+len(paths))
			next := make([]string, 0, len(index.Projects[i].ProjectOwnedPaths)+len(paths))
			for _, p := range index.Projects[i].ProjectOwnedPaths {
				normalized := normalizeProjectRelativePath(p)
				if normalized != "" && !existing[normalized] {
					existing[normalized] = true
					next = append(next, normalized)
				}
			}
			for _, p := range paths {
				normalized := normalizeProjectRelativePath(p)
				if normalized != "" && !existing[normalized] {
					existing[normalized] = true
					next = append(next, normalized)
				}
			}
			index.Projects[i].ProjectOwnedPaths = next
			return writeUserProjectIndex(index)
		}
	}
	return nil
}

func removeProjectOwnedPaths(project Project, paths []string) error {
	projectPath := projectLocalRoot(project)
	if projectPath == "" || len(paths) == 0 {
		return nil
	}
	toRemove := make(map[string]bool, len(paths))
	for _, p := range paths {
		if normalized := normalizeProjectRelativePath(p); normalized != "" {
			toRemove[normalized] = true
		}
	}
	index, ok := readUserProjectIndex()
	if !ok {
		return nil
	}
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, projectPath) {
			if len(index.Projects[i].ProjectOwnedPaths) == 0 {
				return nil
			}
			next := make([]string, 0, len(index.Projects[i].ProjectOwnedPaths))
			for _, p := range index.Projects[i].ProjectOwnedPaths {
				normalized := normalizeProjectRelativePath(p)
				if normalized != "" && !toRemove[normalized] {
					next = append(next, normalized)
				}
			}
			index.Projects[i].ProjectOwnedPaths = next
			return writeUserProjectIndex(index)
		}
	}
	return nil
}

func upsertProjectTemplateSyncHashes(project Project, updates map[string]string) error {
	projectPath := projectLocalRoot(project)
	if projectPath == "" || len(updates) == 0 {
		return nil
	}
	index, ok := readUserProjectIndex()
	if !ok {
		return nil
	}
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, projectPath) {
			if index.Projects[i].TemplateSyncFiles == nil {
				index.Projects[i].TemplateSyncFiles = map[string]string{}
			}
			for rel, hash := range updates {
				normalized := normalizeProjectRelativePath(rel)
				if normalized != "" && hash != "" {
					index.Projects[i].TemplateSyncFiles[normalized] = hash
				}
			}
			return writeUserProjectIndex(index)
		}
	}
	return nil
}

func removeProjectTemplateSyncPaths(project Project, paths []string) error {
	projectPath := projectLocalRoot(project)
	if projectPath == "" || len(paths) == 0 {
		return nil
	}
	index, ok := readUserProjectIndex()
	if !ok {
		return nil
	}
	for i := range index.Projects {
		if sameProjectPath(index.Projects[i].Path, projectPath) {
			if len(index.Projects[i].TemplateSyncFiles) == 0 {
				return nil
			}
			changed := false
			for _, p := range paths {
				normalized := normalizeProjectRelativePath(p)
				if _, exists := index.Projects[i].TemplateSyncFiles[normalized]; exists {
					delete(index.Projects[i].TemplateSyncFiles, normalized)
					changed = true
				}
			}
			if changed {
				return writeUserProjectIndex(index)
			}
			return nil
		}
	}
	return nil
}

func normalizeProjectRelativePath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	return strings.TrimPrefix(filepath.ToSlash(filepath.Clean(trimmed)), "./")
}

func removeUserProjectRecord(projectPath string) error {
	index, ok := readUserProjectIndex()
	if !ok {
		return nil
	}
	filtered := index.Projects[:0]
	for _, item := range index.Projects {
		if sameProjectPath(item.Path, projectPath) {
			continue
		}
		filtered = append(filtered, item)
	}
	index.Projects = filtered
	return writeUserProjectIndex(index)
}

func persistUserProjectGroups(groups []ProjectGroup) error {
	index, _ := readUserProjectIndex()
	index.Version = max(index.Version, 2)
	index.ProjectGroups = cloneProjectGroups(groups)
	return writeUserProjectIndex(index)
}

func restoreProjectsFromUserIndex(library TemplateLibrary) ([]Project, map[string][]ProjectCopy, []ProjectGroup) {
	index, ok := readUserProjectIndex()
	if !ok {
		return nil, map[string][]ProjectCopy{}, []ProjectGroup{}
	}
	projects := make([]Project, 0, len(index.Projects))
	configSets := make(map[string][]ProjectCopy, len(index.Projects))
	filtered := make([]UserProjectRecord, 0, len(index.Projects))
	for _, record := range index.Projects {
		localPath := strings.TrimSpace(record.Path)
		if localPath == "" {
			continue
		}
		if stat, err := os.Stat(localPath); err != nil || !stat.IsDir() {
			continue
		}
		copies, err := scanProjectConfigSetForProject(projectTokenFromID(record.ProjectID), localPath, library)
		if err != nil {
			continue
		}
		project := Project{
			ID:            record.ProjectID,
			Name:          record.ProjectName,
			Path:          localPath,
			ProjectType:   normalizeStoredTemplateProjectType(record.ProjectType),
			Status:        "draft",
			UpdatedAt:     latestProjectConfigStamp(localPath),
			ConfigSummary: summarizeProjectCopies(copies),
			RepoKey:       record.RepoKey,
			LocalPath:     localPath,
		}
		projects = append(projects, project)
		configSets[project.ID] = copies
		record.LastScannedAt = time.Now().Format(time.RFC3339)
		filtered = append(filtered, record)
	}
	index.Projects = filtered
	projectIDs := map[string]bool{}
	for _, project := range projects {
		projectIDs[project.ID] = true
	}
	groups := make([]ProjectGroup, 0, len(index.ProjectGroups))
	for _, group := range index.ProjectGroups {
		group.ID = strings.TrimSpace(group.ID)
		group.Name = strings.TrimSpace(group.Name)
		if group.ID == "" || group.Name == "" {
			continue
		}
		filteredProjectIDs := make([]string, 0, len(group.ProjectIDs))
		for _, projectID := range uniqueProjectIDs(group.ProjectIDs) {
			if projectIDs[projectID] {
				filteredProjectIDs = append(filteredProjectIDs, projectID)
			}
		}
		group.ProjectIDs = filteredProjectIDs
		groups = append(groups, group)
	}
	index.ProjectGroups = cloneProjectGroups(groups)
	_ = writeUserProjectIndex(index)
	return projects, configSets, groups
}

func userNexusPath() string {
	return filepath.Join(userNexusRoot(), "projects.json")
}

func legacyUserNexusPath() string {
	return userNexusRoot()
}

func userNexusRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".nexus"
	}
	return filepath.Join(home, ".nexus")
}

func sameProjectPath(left string, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}

func projectTokenFromID(projectID string) string {
	if projectID == "" {
		return "project"
	}
	return strings.ReplaceAll(slugify(projectID), "-", "_")
}

func stripUTF8BOM(data []byte) []byte {
	return bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
}

func detectRepoKey(projectRoot string, fallbackName string) string {
	if remote := readGitOriginURL(projectRoot); remote != "" {
		return normalizeRepoKey(remote)
	}
	if fallbackName == "" {
		fallbackName = baseName(projectRoot)
	}
	return "local:" + slugify(fallbackName)
}

func readGitOriginURL(projectRoot string) string {
	data, err := os.ReadFile(filepath.Join(projectRoot, ".git", "config"))
	if err != nil {
		return ""
	}
	inOrigin := false
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inOrigin = strings.EqualFold(trimmed, `[remote "origin"]`)
			continue
		}
		if inOrigin && strings.HasPrefix(trimmed, "url") {
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1])
			}
		}
	}
	return ""
}

func normalizeRepoKey(remote string) string {
	value := strings.TrimSpace(remote)
	value = strings.TrimSuffix(value, ".git")
	value = strings.TrimPrefix(value, "git@")
	value = strings.ReplaceAll(value, ":", "/")
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	return value
}
