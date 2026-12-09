package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

const projectTemplateSyncSchemaVersion = 1

type ProjectTemplateSyncFile struct {
	Path         string `json:"path"`
	Action       string `json:"action"`
	Reason       string `json:"reason"`
	TemplateHash string `json:"templateHash,omitempty"`
	TargetHash   string `json:"targetHash,omitempty"`
	UnifiedDiff  string `json:"unifiedDiff,omitempty"`
}

type ProjectTemplateSyncPreview struct {
	PlanID                string                    `json:"planId"`
	ProjectID             string                    `json:"projectId"`
	ProjectName           string                    `json:"projectName"`
	ProjectType           string                    `json:"projectType"`
	ManifestSchemaVersion int                       `json:"manifestSchemaVersion"`
	TemplateRevision      string                    `json:"templateRevision"`
	LastSyncedRevision    string                    `json:"lastSyncedRevision,omitempty"`
	LastSyncedAt          string                    `json:"lastSyncedAt,omitempty"`
	Created               int                       `json:"created"`
	Updated               int                       `json:"updated"`
	Deleted               int                       `json:"deleted"`
	Unchanged             int                       `json:"unchanged"`
	Preserved             int                       `json:"preserved"`
	Skipped               int                       `json:"skipped"`
	Files                 []ProjectTemplateSyncFile `json:"files"`
}

type ProjectTemplateSyncPlan struct {
	ProjectTemplateSyncPreview
	project      Project
	projectRoot  string
	templateRoot string
	nextManifest map[string]string
}

type ProjectTemplateSyncApplyResult struct {
	Project          Project       `json:"project"`
	Copies           []ProjectCopy `json:"copies"`
	Created          int           `json:"created"`
	Updated          int           `json:"updated"`
	Deleted          int           `json:"deleted"`
	Unchanged        int           `json:"unchanged"`
	Preserved        int           `json:"preserved"`
	Skipped          int           `json:"skipped"`
	TemplateRevision string        `json:"templateRevision"`
	SyncedAt         string        `json:"syncedAt"`
}

func (s *Store) PreviewProjectTemplateSync(projectID string) (ProjectTemplateSyncPlan, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	s.mu.RUnlock()
	if !ok {
		return ProjectTemplateSyncPlan{}, false, nil
	}

	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectTemplateSyncPlan{}, true, fmt.Errorf("project %s has no local path", projectID)
	}
	stat, err := os.Stat(projectRoot)
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, err
	}
	if !stat.IsDir() {
		return ProjectTemplateSyncPlan{}, true, fmt.Errorf("project root %s is not a directory", projectRoot)
	}
	templateRoot, err := nexusTemplatesRoot()
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, err
	}
	templateRevision, err := templateTreeRevision(templateRoot)
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, err
	}
	storedSchemaVersion, lastSyncedRevision, lastSyncedAt := projectTemplateSyncVersion(projectRoot)
	if storedSchemaVersion > projectTemplateSyncSchemaVersion {
		return ProjectTemplateSyncPlan{}, true, fmt.Errorf("project template sync manifest schema %d is newer than supported schema %d", storedSchemaVersion, projectTemplateSyncSchemaVersion)
	}
	previousHistory, err := loadPreviousTemplateHistory()
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, err
	}
	historyNeeded := projectTemplateSyncHistoryNeeded(projectRoot)
	plan, ok, err := buildProjectTemplateSyncPlan(
		project,
		projectRoot,
		templateRoot,
		projectTemplateSyncFiles(projectRoot),
		previousHistory.Files,
		previousHistory.NormalizedFiles,
		historyNeeded,
	)
	if err != nil || !ok {
		return plan, ok, err
	}
	plan.ManifestSchemaVersion = projectTemplateSyncSchemaVersion
	plan.TemplateRevision = templateRevision
	plan.LastSyncedRevision = lastSyncedRevision
	plan.LastSyncedAt = lastSyncedAt
	return plan, true, nil
}

func buildProjectTemplateSyncPlan(
	project Project,
	projectRoot string,
	templateRoot string,
	manifest map[string]string,
	previousHashes map[string]string,
	previousNormalizedHashes map[string]string,
	historyNeeded bool,
) (ProjectTemplateSyncPlan, bool, error) {
	plan := ProjectTemplateSyncPlan{
		ProjectTemplateSyncPreview: ProjectTemplateSyncPreview{
			ProjectID:   project.ID,
			ProjectName: project.Name,
			ProjectType: normalizeStoredTemplateProjectType(project.ProjectType),
			Files:       []ProjectTemplateSyncFile{},
		},
		project:      project,
		projectRoot:  projectRoot,
		templateRoot: templateRoot,
		nextManifest: cloneTemplateSyncFileHashes(manifest),
	}
	if plan.nextManifest == nil {
		plan.nextManifest = map[string]string{}
	}

	sources := map[string][]byte{}
	err := filepath.WalkDir(templateRoot, func(templatePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(templateRoot, templatePath)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(filepath.Clean(relative))
		if isProjectTypeSpecificTemplatePath(relative) && !projectTypeSpecificTemplatePath(relative, plan.ProjectType) {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "skip_project_type", Reason: "This template is for a different project type."})
			return nil
		}
		if isProtectedProjectKnowledgePath(filepath.FromSlash(relative)) {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "skip_protected", Reason: "Project KnowledgeBase policy and approved knowledge are protected."})
			return nil
		}
		data, err := os.ReadFile(templatePath)
		if err != nil {
			return fmt.Errorf("read template %s: %w", relative, err)
		}
		sources[relative] = data
		return nil
	})
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, fmt.Errorf("walk template tree: %w", err)
	}

	currentPaths := make([]string, 0, len(sources))
	for relative := range sources {
		currentPaths = append(currentPaths, relative)
	}
	sort.Strings(currentPaths)
	for _, relative := range currentPaths {
		templateData := sources[relative]
		templateHash := hashTemplateSyncContent(templateData)
		destination, err := safeProjectDestination(projectRoot, filepath.FromSlash(relative))
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, err
		}
		unsafe, err := projectDestinationContainsSymlink(projectRoot, destination)
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, err
		}
		if unsafe {
			plan.addFile(ProjectTemplateSyncFile{
				Path:         relative,
				Action:       "preserve_unmanaged",
				Reason:       "The target path contains a symbolic link; Nexus will not follow or replace it.",
				TemplateHash: templateHash,
			})
			continue
		}
		targetData, err := os.ReadFile(destination)
		if os.IsNotExist(err) {
			plan.addFile(ProjectTemplateSyncFile{
				Path:         relative,
				Action:       "create",
				Reason:       "The template file is new in the project.",
				TemplateHash: templateHash,
				UnifiedDiff:  computeUnifiedDiff("/dev/null", "nexus/"+relative, "", string(templateData)),
			})
			plan.nextManifest[relative] = templateHash
			continue
		}
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, fmt.Errorf("read project file %s: %w", relative, err)
		}
		targetHash := hashTemplateSyncContent(targetData)
		managedHash, managed := manifest[relative]
		previousHash, existedInPreviousTemplates := previousHashes[relative]
		if !historyNeeded {
			existedInPreviousTemplates = false
		}
		fileDiff := computeUnifiedDiff("project/"+relative, "nexus/"+relative, string(targetData), string(templateData))
		switch {
		case targetHash == templateHash:
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "unchanged", Reason: "Project content already matches the current Nexus template.", TemplateHash: templateHash, TargetHash: targetHash})
			plan.nextManifest[relative] = templateHash
		case managed && targetHash == managedHash:
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "update", Reason: "The Nexus template changed and the project copy has no local edits.", TemplateHash: templateHash, TargetHash: targetHash, UnifiedDiff: fileDiff})
			plan.nextManifest[relative] = templateHash
		case !managed && existedInPreviousTemplates && targetHash == previousHash:
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "update", Reason: "This project copy exactly matches the previous Nexus template.", TemplateHash: templateHash, TargetHash: targetHash, UnifiedDiff: fileDiff})
			plan.nextManifest[relative] = templateHash
		case managed || existedInPreviousTemplates:
			baselineHash := managedHash
			if !managed {
				baselineHash = previousHash
			}
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "preserve_modified", Reason: "The project copy differs from both the current template and its last known Nexus version; review it manually.", TemplateHash: templateHash, TargetHash: targetHash, UnifiedDiff: fileDiff})
			plan.nextManifest[relative] = baselineHash
		default:
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "preserve_unmanaged", Reason: "This path exists in the project but has no matching Nexus ownership record.", TemplateHash: templateHash, TargetHash: targetHash, UnifiedDiff: fileDiff})
		}
	}

	retiredPaths := map[string]struct{}{}
	for relative := range manifest {
		retiredPaths[relative] = struct{}{}
	}
	if historyNeeded {
		for relative := range previousHashes {
			retiredPaths[relative] = struct{}{}
		}
	}
	orderedRetiredPaths := make([]string, 0, len(retiredPaths))
	for relative := range retiredPaths {
		if _, current := sources[relative]; !current {
			orderedRetiredPaths = append(orderedRetiredPaths, relative)
		}
	}
	sort.Strings(orderedRetiredPaths)
	for _, relative := range orderedRetiredPaths {
		if isProjectTypeSpecificTemplatePath(relative) && !projectTypeSpecificTemplatePath(relative, plan.ProjectType) {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "skip_project_type", Reason: "The retired template belongs to a different project type."})
			continue
		}
		if isProtectedProjectKnowledgePath(filepath.FromSlash(relative)) {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "skip_protected", Reason: "Project KnowledgeBase policy and approved knowledge are protected."})
			continue
		}
		destination, err := safeProjectDestination(projectRoot, filepath.FromSlash(relative))
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, err
		}
		unsafe, err := projectDestinationContainsSymlink(projectRoot, destination)
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, err
		}
		if unsafe {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "preserve_modified", Reason: "The retired target path contains a symbolic link; Nexus will not remove it."})
			continue
		}
		targetData, err := os.ReadFile(destination)
		if os.IsNotExist(err) {
			delete(plan.nextManifest, relative)
			continue
		}
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, fmt.Errorf("read retired project file %s: %w", relative, err)
		}
		targetHash := hashTemplateSyncContent(targetData)
		baselineHash, managed := manifest[relative]
		if !managed {
			if !historyNeeded {
				continue
			}
			baselineHash, managed = previousHashes[relative]
		}
		if !managed {
			delete(plan.nextManifest, relative)
			continue
		}
		historicalHash, hasHistoricalHash := previousHashes[relative]
		normalizedHistoricalHash, hasNormalizedHistoricalHash := previousNormalizedHashes[relative]
		sameHistoricalText := hasHistoricalHash && hasNormalizedHistoricalHash &&
			baselineHash == historicalHash &&
			normalizedTemplateSyncContentHash(targetData) == normalizedHistoricalHash
		if targetHash == baselineHash || sameHistoricalText {
			plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "delete", Reason: "This file matches a removed Nexus template; LF/CRLF newline differences are ignored.", TargetHash: targetHash})
			delete(plan.nextManifest, relative)
			continue
		}
		plan.addFile(ProjectTemplateSyncFile{Path: relative, Action: "preserve_modified", Reason: "Nexus removed this template, but the project file has local edits; it is preserved for review.", TargetHash: targetHash})
		plan.nextManifest[relative] = baselineHash
	}

	gitignorePath := filepath.Join(projectRoot, ".gitignore")
	gitignoreUnsafe, err := projectDestinationContainsSymlink(projectRoot, gitignorePath)
	if err != nil {
		return ProjectTemplateSyncPlan{}, true, err
	}
	gitignoreWrite := TemplateInitializationWrite{RelativePath: ".gitignore", Action: "unchanged", Reason: "The Nexus-managed ignore block is not changed."}
	if gitignoreUnsafe {
		gitignoreWrite.Action = "preserve_unmanaged"
		gitignoreWrite.Reason = "The .gitignore path contains a symbolic link; Nexus will not follow or replace it."
	} else {
		gitignoreWrite, err = templateInitializationGitignoreWrite(projectRoot)
		if err != nil {
			return ProjectTemplateSyncPlan{}, true, err
		}
	}
	gitignoreTargetHash := ""
	if data, readErr := os.ReadFile(gitignorePath); readErr == nil {
		gitignoreTargetHash = hashTemplateSyncContent(data)
	} else if !os.IsNotExist(readErr) {
		return ProjectTemplateSyncPlan{}, true, fmt.Errorf("read project .gitignore: %w", readErr)
	}
	gitignoreTemplateHash := hashTemplateSyncContent([]byte(nexusGitignoreBlock))
	plan.addFile(ProjectTemplateSyncFile{
		Path:         ".gitignore",
		Action:       gitignoreWrite.Action,
		Reason:       gitignoreWrite.Reason,
		TemplateHash: gitignoreTemplateHash,
		TargetHash:   gitignoreTargetHash,
	})
	return plan, true, nil
}

func (plan *ProjectTemplateSyncPlan) addFile(file ProjectTemplateSyncFile) {
	plan.Files = append(plan.Files, file)
	switch file.Action {
	case "create":
		plan.Created++
	case "update":
		plan.Updated++
	case "delete":
		plan.Deleted++
	case "unchanged":
		plan.Unchanged++
	case "preserve_modified", "preserve_unmanaged":
		plan.Preserved++
	case "skip_project_type", "skip_protected":
		plan.Skipped++
	}
}

func (s *Store) ApplyProjectTemplateSync(plan ProjectTemplateSyncPlan) (ProjectTemplateSyncApplyResult, bool, error) {
	return s.ApplyProjectTemplateSyncSelected(plan, nil)
}

func (s *Store) ApplyProjectTemplateSyncSelected(plan ProjectTemplateSyncPlan, selectedPaths []string) (ProjectTemplateSyncApplyResult, bool, error) {
	fresh, ok, err := s.PreviewProjectTemplateSync(plan.ProjectID)
	if err != nil || !ok {
		return ProjectTemplateSyncApplyResult{}, ok, err
	}
	if !sameProjectTemplateSyncPlan(plan, fresh) {
		return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("template sync preview is stale; review a new preview before applying")
	}

	selective := len(selectedPaths) > 0
	selectedSet := make(map[string]bool, len(selectedPaths))
	for _, p := range selectedPaths {
		if normalized := normalizeProjectRelativePath(p); normalized != "" {
			selectedSet[normalized] = true
		}
	}

	previousManifest := projectTemplateSyncFiles(fresh.projectRoot)
	effectiveManifest := cloneTemplateSyncFileHashes(fresh.nextManifest)
	if selective {
		effectiveManifest = cloneTemplateSyncFileHashes(previousManifest)
		if effectiveManifest == nil {
			effectiveManifest = map[string]string{}
		}
		// Keep unchanged current-template matches adopted in manifest.
		for _, f := range fresh.Files {
			if f.Action == "unchanged" && f.Path != ".gitignore" && f.TemplateHash != "" {
				effectiveManifest[f.Path] = f.TemplateHash
			}
		}
	}

	appliedCreated, appliedUpdated, appliedDeleted, appliedUnchanged, appliedPreserved, appliedSkipped := 0, 0, 0, 0, 0, 0
	for _, file := range fresh.Files {
		isSelected := !selective || selectedSet[normalizeProjectRelativePath(file.Path)]
		switch file.Action {
		case "create", "update":
			if !isSelected {
				appliedSkipped++
				continue
			}
			if file.Path == ".gitignore" {
				continue
			}
			source := filepath.Join(fresh.templateRoot, filepath.FromSlash(file.Path))
			destination, err := safeProjectDestination(fresh.projectRoot, filepath.FromSlash(file.Path))
			if err != nil {
				return ProjectTemplateSyncApplyResult{}, true, err
			}
			unsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, destination)
			if err != nil || unsafe {
				if err == nil {
					err = fmt.Errorf("project path %s now contains a symbolic link", file.Path)
				}
				return ProjectTemplateSyncApplyResult{}, true, err
			}
			currentTarget, targetErr := os.ReadFile(destination)
			if file.TargetHash == "" {
				if targetErr == nil {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("project file %s appeared after preview; generate a new preview", file.Path)
				}
				if !os.IsNotExist(targetErr) {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("read project file %s before creation: %w", file.Path, targetErr)
				}
			} else if targetErr != nil || hashTemplateSyncContent(currentTarget) != file.TargetHash {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("project file %s changed after preview; generate a new preview", file.Path)
			}
			data, err := os.ReadFile(source)
			if err != nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("read template %s: %w", file.Path, err)
			}
			if hashTemplateSyncContent(data) != file.TemplateHash {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("template %s changed after preview; generate a new preview", file.Path)
			}
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("create template destination: %w", err)
			}
			if err := os.WriteFile(destination, data, 0o644); err != nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("write template %s: %w", file.Path, err)
			}
			effectiveManifest[file.Path] = file.TemplateHash
			if file.Action == "create" {
				appliedCreated++
			} else {
				appliedUpdated++
			}
		case "delete":
			if !isSelected {
				appliedSkipped++
				continue
			}
			destination, err := safeProjectDestination(fresh.projectRoot, filepath.FromSlash(file.Path))
			if err != nil {
				return ProjectTemplateSyncApplyResult{}, true, err
			}
			unsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, destination)
			if err != nil || unsafe {
				if err == nil {
					err = fmt.Errorf("project path %s now contains a symbolic link", file.Path)
				}
				return ProjectTemplateSyncApplyResult{}, true, err
			}
			data, err := os.ReadFile(destination)
			if err != nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("read retired template %s before deletion: %w", file.Path, err)
			}
			if hashTemplateSyncContent(data) != file.TargetHash {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("project file %s changed after preview; generate a new preview", file.Path)
			}
			if err := os.Remove(destination); err != nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("remove retired template %s: %w", file.Path, err)
			}
			cleanupEmptyHarnessDirs(fresh.projectRoot, []string{filepath.Dir(destination)})
			delete(effectiveManifest, file.Path)
			appliedDeleted++
		case "unchanged":
			appliedUnchanged++
		case "preserve_modified", "preserve_unmanaged":
			if selective && isSelected && file.TemplateHash != "" {
				// Explicit user opt-in to overwrite a modified/unmanaged file with the Nexus template.
				source := filepath.Join(fresh.templateRoot, filepath.FromSlash(file.Path))
				destination, err := safeProjectDestination(fresh.projectRoot, filepath.FromSlash(file.Path))
				if err != nil {
					return ProjectTemplateSyncApplyResult{}, true, err
				}
				unsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, destination)
				if err != nil || unsafe {
					if err == nil {
						err = fmt.Errorf("project path %s now contains a symbolic link", file.Path)
					}
					return ProjectTemplateSyncApplyResult{}, true, err
				}
				data, err := os.ReadFile(source)
				if err != nil {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("read template %s: %w", file.Path, err)
				}
				if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("create template destination: %w", err)
				}
				if err := os.WriteFile(destination, data, 0o644); err != nil {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("write template %s: %w", file.Path, err)
				}
				effectiveManifest[file.Path] = file.TemplateHash
				appliedUpdated++
			} else if selective && isSelected && file.TemplateHash == "" {
				// Explicit user opt-in to remove a retired modified template.
				destination, err := safeProjectDestination(fresh.projectRoot, filepath.FromSlash(file.Path))
				if err != nil {
					return ProjectTemplateSyncApplyResult{}, true, err
				}
				unsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, destination)
				if err != nil || unsafe {
					if err == nil {
						err = fmt.Errorf("project path %s now contains a symbolic link", file.Path)
					}
					return ProjectTemplateSyncApplyResult{}, true, err
				}
				if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
					return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("remove retired template %s: %w", file.Path, err)
				}
				cleanupEmptyHarnessDirs(fresh.projectRoot, []string{filepath.Dir(destination)})
				delete(effectiveManifest, file.Path)
				appliedDeleted++
			} else {
				appliedPreserved++
			}
		default:
			appliedSkipped++
		}
	}

	applyGitignore := !selective || selectedSet[".gitignore"]
	for _, file := range fresh.Files {
		if file.Path != ".gitignore" {
			continue
		}
		if file.Action == "preserve_unmanaged" || !applyGitignore {
			applyGitignore = false
			continue
		}
		gitignorePath := filepath.Join(fresh.projectRoot, ".gitignore")
		unsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, gitignorePath)
		if err != nil || unsafe {
			if err == nil {
				err = fmt.Errorf("project .gitignore now contains a symbolic link")
			}
			return ProjectTemplateSyncApplyResult{}, true, err
		}
		current, err := os.ReadFile(gitignorePath)
		if file.TargetHash == "" {
			if err == nil {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("project .gitignore appeared after preview; generate a new preview")
			}
			if !os.IsNotExist(err) {
				return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("read project .gitignore before creation: %w", err)
			}
		} else if err != nil || hashTemplateSyncContent(current) != file.TargetHash {
			return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("project .gitignore changed after preview; generate a new preview")
		}
	}
	if applyGitignore {
		if err := synchronizeTemplateGitignore(fresh.projectRoot); err != nil {
			return ProjectTemplateSyncApplyResult{}, true, err
		}
	}
	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := persistProjectTemplateSyncFiles(fresh.project, effectiveManifest, fresh.TemplateRevision, syncedAt); err != nil {
		return ProjectTemplateSyncApplyResult{}, true, fmt.Errorf("persist template sync manifest: %w", err)
	}
	rescanned, copies, ok, err := s.RescanProject(fresh.project.ID)
	if err != nil {
		return ProjectTemplateSyncApplyResult{}, true, err
	}
	if !ok {
		return ProjectTemplateSyncApplyResult{}, false, nil
	}
	return ProjectTemplateSyncApplyResult{
		Project:          rescanned,
		Copies:           copies,
		Created:          appliedCreated,
		Updated:          appliedUpdated,
		Deleted:          appliedDeleted,
		Unchanged:        appliedUnchanged,
		Preserved:        appliedPreserved,
		Skipped:          appliedSkipped,
		TemplateRevision: fresh.TemplateRevision,
		SyncedAt:         syncedAt,
	}, true, nil
}

func sameProjectTemplateSyncPlan(left ProjectTemplateSyncPlan, right ProjectTemplateSyncPlan) bool {
	left.PlanID = ""
	right.PlanID = ""
	return left.ProjectID == right.ProjectID &&
		left.ProjectType == right.ProjectType &&
		left.TemplateRevision == right.TemplateRevision &&
		left.LastSyncedRevision == right.LastSyncedRevision &&
		left.LastSyncedAt == right.LastSyncedAt &&
		left.projectRoot == right.projectRoot &&
		left.templateRoot == right.templateRoot &&
		reflect.DeepEqual(left.Files, right.Files) &&
		reflect.DeepEqual(left.nextManifest, right.nextManifest)
}

func hashTemplateSyncContent(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:])
}

func normalizedTemplateSyncContentHash(content []byte) string {
	if bytes.IndexByte(content, 0) >= 0 {
		return hashTemplateSyncContent(content)
	}
	// Windows CRLF and repository LF files have the same text content.
	normalized := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	return hashTemplateSyncContent(normalized)
}

func templateTreeRevision(templateRoot string) (string, error) {
	type revisionEntry struct {
		path string
		hash string
	}

	entries := []revisionEntry{}
	err := filepath.WalkDir(templateRoot, func(templatePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(templateRoot, templatePath)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(filepath.Clean(relative))
		content, err := os.ReadFile(templatePath)
		if err != nil {
			return fmt.Errorf("read template %s for revision: %w", relative, err)
		}
		entries = append(entries, revisionEntry{path: relative, hash: hashTemplateSyncContent(content)})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("walk template tree for revision: %w", err)
	}
	sort.Slice(entries, func(i int, j int) bool { return entries[i].path < entries[j].path })
	revisionHash := sha256.New()
	for _, entry := range entries {
		_, _ = revisionHash.Write([]byte(entry.path))
		_, _ = revisionHash.Write([]byte{0})
		_, _ = revisionHash.Write([]byte(entry.hash))
		_, _ = revisionHash.Write([]byte{'\n'})
	}
	return "sha256:" + hex.EncodeToString(revisionHash.Sum(nil)), nil
}

func projectDestinationContainsSymlink(projectRoot string, destination string) (bool, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return false, err
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return false, err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 {
		return true, nil
	}
	if !rootInfo.IsDir() {
		return false, fmt.Errorf("project root %s is not a directory", root)
	}
	target, err := filepath.Abs(destination)
	if err != nil {
		return false, err
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return true, fmt.Errorf("template path escapes project root")
	}
	current := root
	parts := strings.Split(relative, string(filepath.Separator))
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}
