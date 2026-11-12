package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"time"
)

type ProjectTemplateReverseSyncFile struct {
	Path        string `json:"path"`
	Action      string `json:"action"`
	Reason      string `json:"reason"`
	BaseHash    string `json:"baseHash,omitempty"`
	ProjectHash string `json:"projectHash,omitempty"`
	NexusHash   string `json:"nexusHash,omitempty"`
}

type ProjectTemplateReverseSyncPreview struct {
	PlanID                string                           `json:"planId"`
	ProjectID             string                           `json:"projectId"`
	ProjectName           string                           `json:"projectName"`
	ProjectType           string                           `json:"projectType"`
	ManifestSchemaVersion int                              `json:"manifestSchemaVersion"`
	TemplateRevision      string                           `json:"templateRevision"`
	LastSyncedRevision    string                           `json:"lastSyncedRevision,omitempty"`
	LastSyncedAt          string                           `json:"lastSyncedAt,omitempty"`
	Promoted              int                              `json:"promoted"`
	Conflicts             int                              `json:"conflicts"`
	Unchanged             int                              `json:"unchanged"`
	Skipped               int                              `json:"skipped"`
	Files                 []ProjectTemplateReverseSyncFile `json:"files"`
}

type ProjectTemplateReverseSyncPlan struct {
	ProjectTemplateReverseSyncPreview
	project      Project
	projectRoot  string
	templateRoot string
	nextManifest map[string]string
}

type ProjectTemplateReverseSyncApplyResult struct {
	Project          Project       `json:"project"`
	Copies           []ProjectCopy `json:"copies"`
	Promoted         int           `json:"promoted"`
	Conflicts        int           `json:"conflicts"`
	Unchanged        int           `json:"unchanged"`
	Skipped          int           `json:"skipped"`
	TemplateRevision string        `json:"templateRevision"`
	SyncedAt         string        `json:"syncedAt"`
}

func (s *Store) PreviewProjectTemplateReverseSync(projectID string) (ProjectTemplateReverseSyncPlan, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	s.mu.RUnlock()
	if !ok {
		return ProjectTemplateReverseSyncPlan{}, false, nil
	}

	projectRoot := projectLocalRoot(project)
	if projectRoot == "" {
		return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("project %s has no local path", projectID)
	}
	stat, err := os.Stat(projectRoot)
	if err != nil {
		return ProjectTemplateReverseSyncPlan{}, true, err
	}
	if !stat.IsDir() {
		return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("project root %s is not a directory", projectRoot)
	}
	templateRoot, err := nexusTemplatesRoot()
	if err != nil {
		return ProjectTemplateReverseSyncPlan{}, true, err
	}
	templateRevision, err := templateTreeRevision(templateRoot)
	if err != nil {
		return ProjectTemplateReverseSyncPlan{}, true, err
	}
	manifest := projectTemplateSyncFiles(projectRoot)
	storedSchemaVersion, lastSyncedRevision, lastSyncedAt := projectTemplateSyncVersion(projectRoot)
	if storedSchemaVersion > projectTemplateSyncSchemaVersion {
		return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("project template sync manifest schema %d is newer than supported schema %d", storedSchemaVersion, projectTemplateSyncSchemaVersion)
	}

	plan := ProjectTemplateReverseSyncPlan{
		ProjectTemplateReverseSyncPreview: ProjectTemplateReverseSyncPreview{
			ProjectID:             project.ID,
			ProjectName:           project.Name,
			ProjectType:           normalizeStoredTemplateProjectType(project.ProjectType),
			ManifestSchemaVersion: projectTemplateSyncSchemaVersion,
			TemplateRevision:      templateRevision,
			LastSyncedRevision:    lastSyncedRevision,
			LastSyncedAt:          lastSyncedAt,
			Files:                 []ProjectTemplateReverseSyncFile{},
		},
		project:      project,
		projectRoot:  projectRoot,
		templateRoot: templateRoot,
		nextManifest: cloneTemplateSyncFileHashes(manifest),
	}
	if plan.nextManifest == nil {
		plan.nextManifest = map[string]string{}
	}

	paths := make([]string, 0, len(manifest))
	for path := range manifest {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, relative := range paths {
		baselineHash := manifest[relative]
		if isProjectTypeSpecificTemplatePath(relative) && !projectTypeSpecificTemplatePath(relative, plan.ProjectType) {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "skip_project_type", Reason: "This managed template is for a different project type.", BaseHash: baselineHash})
			continue
		}
		if isProtectedProjectKnowledgePath(filepath.FromSlash(relative)) {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "skip_protected", Reason: "Project KnowledgeBase policy and approved knowledge are protected.", BaseHash: baselineHash})
			continue
		}

		projectPath, err := safeProjectDestination(projectRoot, filepath.FromSlash(relative))
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, err
		}
		templatePath, err := safeProjectDestination(templateRoot, filepath.FromSlash(relative))
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, err
		}
		projectUnsafe, err := projectDestinationContainsSymlink(projectRoot, projectPath)
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, err
		}
		templateUnsafe, err := projectDestinationContainsSymlink(templateRoot, templatePath)
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, err
		}
		if projectUnsafe || templateUnsafe {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "skip_unsafe", Reason: "A project or Nexus path contains a symbolic link; it will not be followed.", BaseHash: baselineHash})
			continue
		}

		projectInfo, err := os.Lstat(projectPath)
		if os.IsNotExist(err) {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "project_missing", Reason: "The managed project copy is missing; reverse sync will not remove or recreate it.", BaseHash: baselineHash})
			continue
		}
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("inspect project file %s: %w", relative, err)
		}
		if !projectInfo.Mode().IsRegular() {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "skip_unsafe", Reason: "The project path is not a regular file.", BaseHash: baselineHash})
			continue
		}
		projectData, err := os.ReadFile(projectPath)
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("read project file %s: %w", relative, err)
		}
		projectHash := hashTemplateSyncContent(projectData)

		templateInfo, err := os.Lstat(templatePath)
		if os.IsNotExist(err) {
			if projectHash == baselineHash {
				plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "source_removed", Reason: "Nexus removed this template; reverse sync will not recreate it.", BaseHash: baselineHash, ProjectHash: projectHash})
			} else {
				plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "conflict", Reason: "Nexus removed this template while the project copy has local edits; reconcile it manually.", BaseHash: baselineHash, ProjectHash: projectHash})
			}
			continue
		}
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("inspect Nexus template %s: %w", relative, err)
		}
		if !templateInfo.Mode().IsRegular() {
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "skip_unsafe", Reason: "The Nexus template path is not a regular file.", BaseHash: baselineHash, ProjectHash: projectHash})
			continue
		}
		templateData, err := os.ReadFile(templatePath)
		if err != nil {
			return ProjectTemplateReverseSyncPlan{}, true, fmt.Errorf("read Nexus template %s: %w", relative, err)
		}
		templateHash := hashTemplateSyncContent(templateData)

		switch {
		case projectHash == templateHash:
			plan.nextManifest[relative] = templateHash
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "unchanged", Reason: "Project and Nexus already contain the same content.", BaseHash: baselineHash, ProjectHash: projectHash, NexusHash: templateHash})
		case projectHash == baselineHash:
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "nexus_ahead", Reason: "The project copy is unchanged from its baseline; the Nexus template has newer content.", BaseHash: baselineHash, ProjectHash: projectHash, NexusHash: templateHash})
		case templateHash == baselineHash:
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "promote", Reason: "The project has local edits and Nexus still matches the last-synced baseline.", BaseHash: baselineHash, ProjectHash: projectHash, NexusHash: templateHash})
		default:
			plan.addFile(ProjectTemplateReverseSyncFile{Path: relative, Action: "conflict", Reason: "Both the project and Nexus changed since the last sync; neither side will overwrite the other.", BaseHash: baselineHash, ProjectHash: projectHash, NexusHash: templateHash})
		}
	}
	return plan, true, nil
}

func (plan *ProjectTemplateReverseSyncPlan) addFile(file ProjectTemplateReverseSyncFile) {
	plan.Files = append(plan.Files, file)
	switch file.Action {
	case "promote":
		plan.Promoted++
	case "conflict":
		plan.Conflicts++
	case "unchanged", "nexus_ahead":
		plan.Unchanged++
	default:
		plan.Skipped++
	}
}

func (s *Store) ApplyProjectTemplateReverseSync(plan ProjectTemplateReverseSyncPlan) (ProjectTemplateReverseSyncApplyResult, bool, error) {
	fresh, ok, err := s.PreviewProjectTemplateReverseSync(plan.ProjectID)
	if err != nil || !ok {
		return ProjectTemplateReverseSyncApplyResult{}, ok, err
	}
	if !sameProjectTemplateReverseSyncPlan(plan, fresh) {
		return ProjectTemplateReverseSyncApplyResult{}, true, fmt.Errorf("reverse template sync preview is stale; review a new preview before applying")
	}
	if fresh.Promoted == 0 {
		return ProjectTemplateReverseSyncApplyResult{}, true, fmt.Errorf("there are no conflict-free project edits to promote")
	}

	promotedData := map[string][]byte{}
	for _, file := range fresh.Files {
		if file.Action != "promote" {
			continue
		}
		projectPath, err := safeProjectDestination(fresh.projectRoot, filepath.FromSlash(file.Path))
		if err != nil {
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		templatePath, err := safeProjectDestination(fresh.templateRoot, filepath.FromSlash(file.Path))
		if err != nil {
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		projectUnsafe, err := projectDestinationContainsSymlink(fresh.projectRoot, projectPath)
		if err != nil || projectUnsafe {
			if err == nil {
				err = fmt.Errorf("project path %s now contains a symbolic link", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		templateUnsafe, err := projectDestinationContainsSymlink(fresh.templateRoot, templatePath)
		if err != nil || templateUnsafe {
			if err == nil {
				err = fmt.Errorf("Nexus template path %s now contains a symbolic link", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		projectData, err := os.ReadFile(projectPath)
		if err != nil || hashTemplateSyncContent(projectData) != file.ProjectHash {
			if err == nil {
				err = fmt.Errorf("project file %s changed after preview; generate a new preview", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		templateData, err := os.ReadFile(templatePath)
		if err != nil || hashTemplateSyncContent(templateData) != file.NexusHash || file.NexusHash != file.BaseHash {
			if err == nil {
				err = fmt.Errorf("Nexus template %s changed after preview; generate a new preview", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		promotedData[file.Path] = projectData
	}

	for _, file := range fresh.Files {
		data, promote := promotedData[file.Path]
		if !promote {
			continue
		}
		templatePath, err := safeProjectDestination(fresh.templateRoot, filepath.FromSlash(file.Path))
		if err != nil {
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		unsafe, err := projectDestinationContainsSymlink(fresh.templateRoot, templatePath)
		if err != nil || unsafe {
			if err == nil {
				err = fmt.Errorf("Nexus template path %s now contains a symbolic link", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		current, err := os.ReadFile(templatePath)
		if err != nil || hashTemplateSyncContent(current) != file.NexusHash {
			if err == nil {
				err = fmt.Errorf("Nexus template %s changed during apply; generate a new preview", file.Path)
			}
			return ProjectTemplateReverseSyncApplyResult{}, true, err
		}
		if err := os.WriteFile(templatePath, data, 0o644); err != nil {
			return ProjectTemplateReverseSyncApplyResult{}, true, fmt.Errorf("promote project template %s: %w", file.Path, err)
		}
		fresh.nextManifest[file.Path] = file.ProjectHash
	}

	revision, err := templateTreeRevision(fresh.templateRoot)
	if err != nil {
		return ProjectTemplateReverseSyncApplyResult{}, true, err
	}
	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := persistProjectTemplateSyncFiles(fresh.project, fresh.nextManifest, revision, syncedAt); err != nil {
		return ProjectTemplateReverseSyncApplyResult{}, true, fmt.Errorf("persist template sync manifest: %w", err)
	}
	rescanned, copies, ok, err := s.RescanProject(fresh.project.ID)
	if err != nil {
		return ProjectTemplateReverseSyncApplyResult{}, true, err
	}
	if !ok {
		return ProjectTemplateReverseSyncApplyResult{}, false, nil
	}
	return ProjectTemplateReverseSyncApplyResult{
		Project:          rescanned,
		Copies:           copies,
		Promoted:         fresh.Promoted,
		Conflicts:        fresh.Conflicts,
		Unchanged:        fresh.Unchanged,
		Skipped:          fresh.Skipped,
		TemplateRevision: revision,
		SyncedAt:         syncedAt,
	}, true, nil
}

func sameProjectTemplateReverseSyncPlan(left ProjectTemplateReverseSyncPlan, right ProjectTemplateReverseSyncPlan) bool {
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
