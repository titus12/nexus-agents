package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/codexrouter"
)

type BootstrapData struct {
	TemplateLibrary   TemplateLibrary          `json:"templateLibrary"`
	Projects          []Project                `json:"projects"`
	ProjectGroups     []ProjectGroup           `json:"projectGroups"`
	ProjectConfigSets map[string][]ProjectCopy `json:"projectConfigSets"`
}

type TemplateLibrary struct {
	Agents    []TemplateItem `json:"agents"`
	Rules     []TemplateItem `json:"rules"`
	Skills    []TemplateItem `json:"skills"`
	Workflows []TemplateItem `json:"-"`
}

type TemplateItem struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	Slug             string   `json:"slug"`
	Name             string   `json:"name"`
	Version          int      `json:"version"`
	Summary          string   `json:"summary"`
	Entry            string   `json:"entry,omitempty"`
	Files            []string `json:"files,omitempty"`
	UpdatedAt        string   `json:"updatedAt"`
	Status           string   `json:"status"`
	ModelTier        string   `json:"modelTier,omitempty"`
	RulesCount       int      `json:"rulesCount,omitempty"`
	SkillsCount      int      `json:"skillsCount,omitempty"`
	Source           string   `json:"source,omitempty"`
	ApplicableAgents []string `json:"applicableAgents,omitempty"`
	RelatedRules     []string `json:"relatedRules,omitempty"`
	RelatedSkills    []string `json:"relatedSkills,omitempty"`
	Tools            []string `json:"tools,omitempty"`
	MCP              []string `json:"mcp,omitempty"`
	SourcePaths      []string `json:"sourcePaths,omitempty"`
	Content          string   `json:"content,omitempty"`
	CodexProjection  string   `json:"codexProjection,omitempty"`
	ClaudeSource     string   `json:"claudeSource,omitempty"`
}

type TemplateInput struct {
	Name            string   `json:"name"`
	Slug            string   `json:"slug"`
	Summary         string   `json:"summary"`
	Entry           string   `json:"entry"`
	Files           []string `json:"files"`
	Status          string   `json:"status"`
	Content         string   `json:"content,omitempty"`
	CodexProjection string   `json:"codexProjection,omitempty"`
}

type Project struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Path               string        `json:"path"`
	ProjectType        string        `json:"projectType"`
	Status             string        `json:"status"`
	UpdatedAt          string        `json:"updatedAt"`
	ConfigSummary      ConfigSummary `json:"configSummary"`
	RepoKey            string        `json:"repoKey,omitempty"`
	LocalPath          string        `json:"localPath,omitempty"`
	LocalConfigPath    string        `json:"localConfigPath,omitempty"`
	LocalConfigIgnored bool          `json:"localConfigIgnored,omitempty"`
}

type ProjectInput struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	ProjectType string   `json:"projectType,omitempty"`
	GroupIDs    []string `json:"groupIds,omitempty"`
}

type ProjectGroup struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ProjectIDs []string `json:"projectIds"`
}

type ProjectGroupInput struct {
	Name       string   `json:"name"`
	ProjectIDs []string `json:"projectIds,omitempty"`
}

type ProjectGroupMembershipInput struct {
	GroupIDs []string `json:"groupIds"`
}

type ProjectRescanResult struct {
	Project Project       `json:"project"`
	Copies  []ProjectCopy `json:"copies"`
}

type ProjectTemplateSyncResult struct {
	Project     Project       `json:"project"`
	Copies      []ProjectCopy `json:"copies"`
	Overwritten int           `json:"overwritten"`
	Created     int           `json:"created"`
	Skipped     int           `json:"skipped"`
}

type ProjectTemplateInput struct {
	Kind       string `json:"kind"`
	TemplateID string `json:"templateId"`
}

type ConfigSummary struct {
	Agents    int `json:"agents"`
	Rules     int `json:"rules"`
	Skills    int `json:"skills"`
	Workflows int `json:"-"`
}

type ProjectCopyProjection struct {
	Client  string `json:"client"`
	Path    string `json:"path"`
	Hash    string `json:"hash,omitempty"`
	Status  string `json:"status"`
	Content string `json:"content,omitempty"`
}

type ProjectCopyIssue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type ProjectCopy struct {
	ID              string                  `json:"id"`
	Kind            string                  `json:"kind"`
	Name            string                  `json:"name"`
	Origin          *Origin                 `json:"origin"`
	LocalVersion    int                     `json:"localVersion"`
	SyncMode        string                  `json:"syncMode"`
	Status          string                  `json:"status"`
	Ownership       string                  `json:"ownership,omitempty"`
	Summary         string                  `json:"summary,omitempty"`
	Path            string                  `json:"path"`
	Diff            string                  `json:"diff"`
	UnifiedDiff     string                  `json:"unifiedDiff,omitempty"`
	Content         string                  `json:"content,omitempty"`
	TemplateContent string                  `json:"templateContent,omitempty"`
	RetiredReason   string                  `json:"retiredReason,omitempty"`
	SourcePaths     []string                `json:"sourcePaths,omitempty"`
	Projections     []ProjectCopyProjection `json:"projections,omitempty"`
	Issues          []ProjectCopyIssue      `json:"issues,omitempty"`
}

type Origin struct {
	TemplateID  string `json:"templateId"`
	BaseVersion int    `json:"baseVersion"`
	BaseHash    string `json:"baseHash"`
}

type WorkflowSummary struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	UpdatedAt string   `json:"updatedAt"`
	Owner     string   `json:"owner"`
	Trigger   string   `json:"trigger"`
	Tags      []string `json:"tags"`
	Summary   string   `json:"summary"`
	NodeCount int      `json:"nodeCount"`
	EdgeCount int      `json:"edgeCount"`
}

type WorkflowInput struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Trigger string `json:"trigger"`
	Summary string `json:"summary"`
}

type WorkflowGraph struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Nodes []WorkflowNode `json:"nodes"`
	Edges []WorkflowEdge `json:"edges"`
}

type WorkflowNode struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Category string `json:"category"`
	Label    string `json:"label"`
	Agent    string `json:"agent"`
	Detail   string `json:"detail"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
}

type WorkflowEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label"`
}

type ModelRoute struct {
	ID       string `json:"id"`
	Client   string `json:"client"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Auth     string `json:"auth"`
	Status   string `json:"status"`
}

type ModelRouteResolution struct {
	RouteID     string `json:"routeId"`
	Client      string `json:"client"`
	SourceModel string `json:"sourceModel"`
	TargetModel string `json:"targetModel"`
	Provider    string `json:"provider"`
	Endpoint    string `json:"endpoint"`
	Auth        string `json:"auth"`
	Passthrough bool   `json:"passthrough"`
}

type Store struct {
	mu             sync.RWMutex
	data           BootstrapData
	workflows      []WorkflowSummary
	workflowGraphs map[string]WorkflowGraph
}

func NewStore() *Store {
	data := TemplateBootstrapData()
	restoredProjects, restoredConfigSets, restoredGroups := restoreProjectsFromUserIndex(data.TemplateLibrary)
	data.Projects = restoredProjects
	data.ProjectConfigSets = restoredConfigSets
	data.ProjectGroups = restoredGroups
	return &Store{
		data:           cloneBootstrap(data),
		workflows:      cloneWorkflowSummaries(mockWorkflows()),
		workflowGraphs: cloneWorkflowGraphMap(btdWorkflowGraphs()),
	}
}

func NewStoreFromData(data BootstrapData, workflows []WorkflowSummary, workflowGraphs map[string]WorkflowGraph) *Store {
	if data.ProjectConfigSets == nil {
		data.ProjectConfigSets = map[string][]ProjectCopy{}
	}
	if workflowGraphs == nil {
		workflowGraphs = map[string]WorkflowGraph{}
	}
	return &Store{
		data:           cloneBootstrap(data),
		workflows:      cloneWorkflowSummaries(workflows),
		workflowGraphs: cloneWorkflowGraphMap(workflowGraphs),
	}
}

func (s *Store) Bootstrap() BootstrapData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return publicBootstrap(cloneBootstrap(s.data))
}

func (s *Store) Projects() []Project {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneProjects(s.data.Projects)
}

func (s *Store) ProjectGroups() []ProjectGroup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneProjectGroups(s.data.ProjectGroups)
}

func (s *Store) ProjectByID(projectID string) (Project, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.projectByIDLocked(projectID)
}

func (s *Store) ImportProject(input ProjectInput) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = baseName(input.Path)
	}
	if name == "" {
		name = "imported-project"
	}

	localPath, repoKey, err := prepareImportedProject(name, strings.TrimSpace(input.Path))
	if err != nil {
		return Project{}, err
	}
	id := s.uniqueProjectIDLocked(slugify(name))
	projectType := strings.ToLower(strings.TrimSpace(input.ProjectType))
	for _, project := range s.data.Projects {
		if project.RepoKey != "" && project.RepoKey == repoKey {
			id = project.ID
			name = project.Name
			if projectType == "" {
				projectType = project.ProjectType
			}
			break
		}
	}
	if projectType == "" {
		projectType = TemplateProjectTypeGeneral
	}
	if !isSupportedTemplateProjectType(projectType) {
		return Project{}, fmt.Errorf("unsupported project type %q", input.ProjectType)
	}
	if input.GroupIDs != nil {
		if err := validateProjectGroupIDs(input.GroupIDs, s.data.ProjectGroups); err != nil {
			return Project{}, err
		}
	}

	if err := upsertUserProjectRecord(UserProjectRecord{
		ProjectID:     id,
		ProjectName:   name,
		Path:          localPath,
		RepoKey:       repoKey,
		ProjectType:   projectType,
		ImportedAt:    time.Now().Format(time.RFC3339),
		LastScannedAt: time.Now().Format(time.RFC3339),
	}); err != nil {
		return Project{}, err
	}

	copies, err := scanProjectConfigSetForProject(projectTokenFromID(id), localPath, s.data.TemplateLibrary)
	if err != nil {
		return Project{}, err
	}
	project := Project{
		ID:            id,
		Name:          name,
		Path:          localPath,
		ProjectType:   projectType,
		Status:        "draft",
		UpdatedAt:     nowStamp(),
		ConfigSummary: summarizeProjectCopies(copies),
		RepoKey:       repoKey,
		LocalPath:     localPath,
	}
	for index := range s.data.Projects {
		if s.data.Projects[index].ID == id {
			s.data.Projects[index] = project
			s.data.ProjectConfigSets[id] = copies
			if input.GroupIDs != nil {
				groups := groupsWithProjectMembership(s.data.ProjectGroups, id, input.GroupIDs)
				if err := persistUserProjectGroups(groups); err != nil {
					return Project{}, err
				}
				s.data.ProjectGroups = groups
			}
			return project, nil
		}
	}
	s.data.Projects = append(s.data.Projects, project)
	s.data.ProjectConfigSets[id] = copies
	if input.GroupIDs != nil {
		groups := groupsWithProjectMembership(s.data.ProjectGroups, id, input.GroupIDs)
		if err := persistUserProjectGroups(groups); err != nil {
			return Project{}, err
		}
		s.data.ProjectGroups = groups
	}
	return project, nil
}

func (s *Store) RescanProject(projectID string) (Project, []ProjectCopy, bool, error) {
	s.mu.RLock()
	project, ok := s.projectByIDLocked(projectID)
	library := TemplateLibrary{
		Agents:    cloneTemplateItems(s.data.TemplateLibrary.Agents),
		Rules:     cloneTemplateItems(s.data.TemplateLibrary.Rules),
		Skills:    cloneTemplateItems(s.data.TemplateLibrary.Skills),
		Workflows: cloneTemplateItems(s.data.TemplateLibrary.Workflows),
	}
	s.mu.RUnlock()
	if !ok {
		return Project{}, nil, false, nil
	}

	localPath := strings.TrimSpace(project.LocalPath)
	if localPath == "" {
		localPath = strings.TrimSpace(project.Path)
	}
	if localPath == "" {
		return Project{}, nil, true, fmt.Errorf("project %s has no local path", projectID)
	}

	copies, err := scanProjectConfigSetForProject(projectTokenFromID(project.ID), localPath, library)
	if err != nil {
		return Project{}, nil, true, err
	}
	repoKey := strings.TrimSpace(project.RepoKey)
	if repoKey == "" {
		repoKey = detectRepoKey(localPath, project.Name)
	}
	if err := upsertUserProjectRecord(UserProjectRecord{
		ProjectID:     project.ID,
		ProjectName:   project.Name,
		Path:          localPath,
		RepoKey:       repoKey,
		ProjectType:   normalizeStoredTemplateProjectType(project.ProjectType),
		LastScannedAt: time.Now().Format(time.RFC3339),
	}); err != nil {
		return Project{}, nil, true, err
	}

	project.Path = localPath
	project.LocalPath = localPath
	project.RepoKey = repoKey
	project.ProjectType = normalizeStoredTemplateProjectType(project.ProjectType)
	project.ConfigSummary = summarizeProjectCopies(copies)
	project.UpdatedAt = latestProjectConfigStamp(localPath)

	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.data.Projects {
		if s.data.Projects[index].ID == projectID {
			s.data.Projects[index] = project
			s.data.ProjectConfigSets[projectID] = copies
			return project, cloneProjectCopies(copies), true, nil
		}
	}
	return Project{}, nil, false, nil
}

func (s *Store) DeleteProject(projectID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for index, project := range s.data.Projects {
		if project.ID == projectID {
			if err := removeUserProjectRecord(strings.TrimSpace(project.LocalPath)); err != nil {
				return true, err
			}
			s.data.Projects = append(s.data.Projects[:index], s.data.Projects[index+1:]...)
			delete(s.data.ProjectConfigSets, projectID)
			s.data.ProjectGroups = groupsWithProjectMembership(s.data.ProjectGroups, projectID, nil)
			if err := persistUserProjectGroups(s.data.ProjectGroups); err != nil {
				return true, err
			}
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) ProjectConfigSet(projectID string, kind string) ([]ProjectCopy, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.projectByIDLocked(projectID); !ok {
		return nil, false
	}
	copies := cloneProjectCopies(s.data.ProjectConfigSets[projectID])
	if kind == "" {
		return publicProjectCopies(copies), true
	}
	if strings.EqualFold(strings.TrimSpace(kind), "workflow") || strings.EqualFold(strings.TrimSpace(kind), "workflows") {
		return nil, false
	}

	filtered := make([]ProjectCopy, 0, len(copies))
	for _, copy := range copies {
		if copy.Kind == kind {
			filtered = append(filtered, copy)
		}
	}
	return filtered, true
}

func (s *Store) SyncPreview(projectID string) ([]ProjectCopy, bool) {
	return s.ProjectConfigSet(projectID, "")
}

func (s *Store) AddProjectCopyFromTemplate(projectID string, kind string, templateID string) (ProjectCopy, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	project, ok := s.projectByIDLocked(projectID)
	if !ok {
		return ProjectCopy{}, false, nil
	}
	collection, ok := collectionKind(kind)
	if !ok {
		return ProjectCopy{}, false, fmt.Errorf("unsupported template kind %q", kind)
	}
	itemKind, _ := singularKind(collection)
	template, ok := s.templateByIDLocked(collection, templateID)
	if !ok {
		return ProjectCopy{}, false, nil
	}
	copy := ProjectCopy{
		ID:           s.uniqueProjectCopyIDLocked(projectID, itemKind, projectTemplateStem(ProjectCopy{}, template)),
		Kind:         itemKind,
		Name:         template.Name,
		Origin:       &Origin{TemplateID: template.ID, BaseVersion: template.Version, BaseHash: templateContentHash(template)},
		LocalVersion: 1,
		SyncMode:     "manual",
		Status:       "synced",
		Path:         defaultProjectCopyPath(itemKind, template),
		Diff:         "Project file written from Template Library.",
	}
	if copy.Name == "" {
		copy.Name = template.ID
	}
	if isProjectRootTemplate(template) {
		conflict, err := projectRootTemplateConflict(projectLocalPath(project), template)
		if err != nil {
			return ProjectCopy{}, true, err
		}
		if conflict {
			copies, err := scanProjectConfigSetForProject(projectTokenFromID(project.ID), projectLocalPath(project), s.data.TemplateLibrary)
			if err != nil {
				return ProjectCopy{}, true, err
			}
			s.data.ProjectConfigSets[projectID] = copies
			s.updateProjectSummaryLocked(projectID)
			for _, scanned := range copies {
				if scanned.Kind == itemKind && scanned.Origin != nil && scanned.Origin.TemplateID == template.ID {
					return cloneProjectCopy(scanned), true, nil
				}
			}
			return ProjectCopy{}, true, fmt.Errorf("project root guide conflict was not found during project scan")
		}
	}
	if err := s.writeTemplateToProjectCopyLocked(project, copy, false); err != nil {
		return ProjectCopy{}, true, err
	}

	copies, err := scanProjectConfigSetForProject(projectTokenFromID(project.ID), projectLocalPath(project), s.data.TemplateLibrary)
	if err != nil {
		return ProjectCopy{}, true, err
	}
	s.data.ProjectConfigSets[projectID] = copies
	s.updateProjectSummaryLocked(projectID)
	for _, scanned := range copies {
		if scanned.Kind == itemKind && scanned.Origin != nil && scanned.Origin.TemplateID == template.ID {
			return cloneProjectCopy(scanned), true, nil
		}
	}
	return cloneProjectCopy(copy), true, nil
}

func (s *Store) SyncProjectCopy(projectID string, copyID string) (ProjectCopy, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	project, ok := s.projectByIDLocked(projectID)
	if !ok {
		return ProjectCopy{}, false, nil
	}
	copies := s.data.ProjectConfigSets[projectID]
	for index := range copies {
		if copies[index].ID == copyID {
			if err := s.writeTemplateToProjectCopyLocked(project, copies[index], true); err != nil {
				return ProjectCopy{}, true, err
			}
			template, hasTemplate := s.templateForProjectCopyLocked(copies[index])
			copies[index].Status = "synced"
			copies[index].Ownership = OwnershipNexusManaged
			copies[index].LocalVersion++
			if copies[index].Origin != nil && hasTemplate {
				copies[index].Origin.BaseVersion = template.Version
				copies[index].Origin.BaseHash = templateContentHash(template)
				if content, err := templatePrimaryContent(template); err == nil {
					copies[index].Content = string(content)
					copies[index].TemplateContent = string(content)
				}
			}
			copies[index].UnifiedDiff = ""
			copies[index].RetiredReason = ""
			copies[index].Diff = "Project file written from Template Library."
			if projectRoot := projectLocalRoot(project); projectRoot != "" {
				relPaths := projectCopyRelativePaths(project, copies[index])
				_ = removeProjectOwnedPaths(project, relPaths)
				if hasTemplate {
					if writes, err := projectTemplateWrites(copies[index], template); err == nil {
						updates := make(map[string]string, len(writes))
						for _, w := range writes {
							updates[filepath.ToSlash(w.relativePath)] = hashTemplateSyncContent(w.data)
						}
						_ = upsertProjectTemplateSyncHashes(project, updates)
					}
				}
				copies[index].Issues = lintProjectCopy(projectRoot, copies[index])
			}
			s.data.ProjectConfigSets[projectID] = copies
			s.updateProjectSummaryLocked(projectID)
			return cloneProjectCopy(copies[index]), true, nil
		}
	}
	return ProjectCopy{}, false, nil
}

func (s *Store) templateByIDLocked(collection string, templateID string) (TemplateItem, bool) {
	var items []TemplateItem
	switch collection {
	case "agents":
		items = s.data.TemplateLibrary.Agents
	case "rules":
		items = s.data.TemplateLibrary.Rules
	case "skills":
		items = s.data.TemplateLibrary.Skills
	default:
		return TemplateItem{}, false
	}
	for _, item := range items {
		if item.ID == templateID || item.Slug == templateID {
			return item, true
		}
	}
	return TemplateItem{}, false
}

func projectLocalPath(project Project) string {
	if strings.TrimSpace(project.LocalPath) != "" {
		return strings.TrimSpace(project.LocalPath)
	}
	return strings.TrimSpace(project.Path)
}

func defaultProjectCopyPath(kind string, template TemplateItem) string {
	for _, path := range templateFileCandidates(template) {
		if relative, ok := templateProjectRelativePath(path); ok {
			return relative
		}
	}
	return projectTemplateStem(ProjectCopy{}, template)
}

func (s *Store) templateForProjectCopyLocked(copy ProjectCopy) (TemplateItem, bool) {
	if copy.Origin == nil || strings.TrimSpace(copy.Origin.TemplateID) == "" {
		return TemplateItem{}, false
	}
	var items []TemplateItem
	switch copy.Kind {
	case "agent":
		items = s.data.TemplateLibrary.Agents
	case "rule":
		items = s.data.TemplateLibrary.Rules
	case "skill":
		items = s.data.TemplateLibrary.Skills
	default:
		return TemplateItem{}, false
	}
	for _, item := range items {
		if item.ID == copy.Origin.TemplateID {
			return item, true
		}
	}
	return TemplateItem{}, false
}

func (s *Store) workflowSkillTemplateForWorkflowLocked(workflowID string) (TemplateItem, bool) {
	skillID, ok := workflowSkillTemplateID(workflowID)
	if !ok {
		return TemplateItem{}, false
	}
	for _, item := range s.data.TemplateLibrary.Skills {
		if item.ID == skillID {
			return item, true
		}
	}
	return TemplateItem{}, false
}

func (s *Store) workflowSupportSkillTemplatesLocked(workflow TemplateItem) []TemplateItem {
	text := readFirstExistingText(templateFileCandidates(workflow))
	if !strings.Contains(text, ".agents/skills/nexus-taskrun-submit/") {
		return nil
	}
	for _, item := range s.data.TemplateLibrary.Skills {
		if item.ID == "nexus-taskrun-submit" {
			return []TemplateItem{item}
		}
	}
	return nil
}

func workflowSkillTemplateID(workflowID string) (string, bool) {
	switch workflowID {
	case "feature-development":
		return "wf-go-feat", true
	case "bugfix":
		return "wf-go-bugfix", true
	case "code-review":
		return "wf-go-review", true
	case "design":
		return "wf-design", true
	case "research":
		return "wf-research", true
	case "commit-gate":
		return "wf-commit", true
	case "lark-integration":
		return "wf-lark", true
	case "subagent-driven-development":
		return "wf-subagents", true
	case "bug-investigation":
		return "wf-unity-bugfix", true
	case "logic-modification":
		return "wf-unity-logic-mod", true
	case "ui-feature-development":
		return "wf-unity-ui-feature", true
	case "ui-quick":
		return "wf-unity-ui-quick", true
	case "dotnet-feature-development":
		return "wf-dotnet-feature", true
	case "dotnet-bugfix":
		return "wf-dotnet-bugfix", true
	case "dotnet-code-review":
		return "wf-dotnet-review", true
	default:
		return "", false
	}
}

func workflowCommandTemplatePath(workflowID string) (string, bool) {
	skillID, ok := workflowSkillTemplateID(workflowID)
	if !ok {
		return "", false
	}
	return "templates/.claude/commands/" + skillID + ".md", true
}

func workflowCommandTemplateWrites(workflowID string) ([]projectTemplateWrite, error) {
	path, ok := workflowCommandTemplatePath(workflowID)
	if !ok {
		return nil, nil
	}
	data, err := os.ReadFile(resolveDataPath(path))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workflow command template %s: %w", path, err)
	}
	return []projectTemplateWrite{{
		relativePath: mustTemplateProjectRelativePath(path),
		data:         data,
	}}, nil
}

func isWorkflowSkillTemplate(item TemplateItem) bool {
	if item.Kind != "skill" {
		return false
	}
	return strings.HasPrefix(item.ID, "wf-") && isCodexSkillTemplate(item)
}

func (s *Store) writeTemplateToProjectCopyLocked(project Project, copy ProjectCopy, allowOverwrite bool) error {
	template, ok := s.templateForProjectCopyLocked(copy)
	if !ok {
		return fmt.Errorf("copy %s has no template origin", copy.ID)
	}
	projectRoot := strings.TrimSpace(project.LocalPath)
	if projectRoot == "" {
		projectRoot = strings.TrimSpace(project.Path)
	}
	if projectRoot == "" {
		return fmt.Errorf("project %s has no local path", project.ID)
	}
	writes, err := projectTemplateWrites(copy, template)
	if err != nil {
		return err
	}
	if copy.Kind == "workflow" {
		if skill, ok := s.workflowSkillTemplateForWorkflowLocked(template.ID); ok {
			skillWrites, err := projectTemplateWrites(ProjectCopy{Kind: "skill"}, skill)
			if err != nil {
				return err
			}
			writes = append(writes, skillWrites...)
		}
		for _, skill := range s.workflowSupportSkillTemplatesLocked(template) {
			skillWrites, err := projectTemplateWrites(ProjectCopy{Kind: "skill"}, skill)
			if err != nil {
				return err
			}
			writes = append(writes, skillWrites...)
		}
		commandWrites, err := workflowCommandTemplateWrites(template.ID)
		if err != nil {
			return err
		}
		writes = append(writes, commandWrites...)
	}
	for _, write := range writes {
		target := filepath.Join(projectRoot, filepath.FromSlash(write.relativePath))
		if isProjectRootTemplate(template) && !allowOverwrite {
			if existing, err := os.ReadFile(target); err == nil {
				if string(existing) == string(write.data) {
					continue
				}
				return fmt.Errorf("refusing to overwrite existing %s; review the template diff and use an explicit sync after approval", write.relativePath)
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("read existing project guide %s: %w", write.relativePath, err)
			}
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create sync target directory: %w", err)
		}
		if err := os.WriteFile(target, write.data, 0o644); err != nil {
			return fmt.Errorf("write synced template %s: %w", write.relativePath, err)
		}
	}
	return nil
}

type projectTemplateWrite struct {
	relativePath string
	data         []byte
}

func projectTemplateWrites(copy ProjectCopy, template TemplateItem) ([]projectTemplateWrite, error) {
	writes := []projectTemplateWrite{}
	seen := map[string]bool{}
	for _, path := range templateFileCandidates(template) {
		relative, ok := templateProjectRelativePath(path)
		if !ok || seen[relative] {
			continue
		}
		data, err := os.ReadFile(resolveDataPath(path))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read template file %s: %w", path, err)
		}
		seen[relative] = true
		writes = append(writes, projectTemplateWrite{relativePath: relative, data: data})
	}
	if len(writes) == 0 && template.Content != "" {
		stem := projectTemplateStem(copy, template)
		switch copy.Kind {
		case "agent":
			return agentTemplateWrites(stem, template)
		case "rule":
			return markdownTemplateWrites(filepath.ToSlash(filepath.Join(".claude", "rules", stem+".md")), template)
		case "skill":
			if isCodexSkillTemplate(template) {
				return codexSkillTemplateWrites(template)
			}
			return markdownTemplateWrites(filepath.ToSlash(filepath.Join(".claude", "skills", stem+".md")), template)
		case "workflow":
			return workflowTemplateWrites(stem, template)
		default:
			return nil, fmt.Errorf("unsupported project copy kind %q", copy.Kind)
		}
	}
	if len(writes) == 0 {
		stem := projectTemplateStem(copy, template)
		switch copy.Kind {
		case "agent":
			return agentTemplateWrites(stem, template)
		case "rule":
			if isProjectRootTemplate(template) {
				return markdownTemplateWrites("AGENTS.md", template)
			}
			return markdownTemplateWrites(filepath.ToSlash(filepath.Join(".claude", "rules", stem+".md")), template)
		case "skill":
			if isCodexSkillTemplate(template) {
				return codexSkillTemplateWrites(template)
			}
			return markdownTemplateWrites(filepath.ToSlash(filepath.Join(".claude", "skills", stem+".md")), template)
		case "workflow":
			return workflowTemplateWrites(stem, template)
		default:
			return nil, fmt.Errorf("template %s has no files to sync", template.ID)
		}
	}
	return writes, nil
}

func templateProjectRelativePath(templatePath string) (string, bool) {
	const prefix = "templates/"
	slashed := filepath.ToSlash(strings.TrimSpace(templatePath))
	if !strings.HasPrefix(slashed, prefix) {
		return "", false
	}
	relative := strings.TrimPrefix(slashed, prefix)
	switch {
	case relative == "project-files/AGENTS.md":
		return "AGENTS.md", true
	case strings.HasPrefix(relative, "agents/claude/"):
		return ".claude/" + strings.TrimPrefix(relative, "agents/claude/"), true
	case strings.HasPrefix(relative, "agents/codex/"):
		return ".codex/" + strings.TrimPrefix(relative, "agents/codex/"), true
	case strings.HasPrefix(relative, "commands/claude/"):
		return ".claude/commands/" + strings.TrimPrefix(relative, "commands/claude/"), true
	case strings.HasPrefix(relative, "rules/"):
		return ".claude/rules/" + strings.TrimPrefix(relative, "rules/"), true
	case strings.HasPrefix(relative, "workflows/"):
		return ".claude/workflows/" + strings.TrimPrefix(relative, "workflows/"), true
	case strings.HasPrefix(relative, "skills/codex/"):
		return ".agents/skills/" + strings.TrimPrefix(relative, "skills/codex/"), true
	case strings.HasPrefix(relative, "skills/") && strings.HasSuffix(relative, ".md"):
		name := strings.TrimSuffix(filepath.Base(relative), ".md")
		return ".claude/skills/" + name + "/SKILL.md", true
	case strings.HasPrefix(relative, "knowledgebase/"):
		return "KnowledgeBase/" + strings.TrimPrefix(relative, "knowledgebase/"), true
	}
	if relative == "" || relative == "README.md" {
		return "", false
	}
	return relative, true
}

func mustTemplateProjectRelativePath(templatePath string) string {
	relative, ok := templateProjectRelativePath(templatePath)
	if !ok {
		panic("template path is not project-relative: " + templatePath)
	}
	return relative
}

func isProjectRootTemplate(template TemplateItem) bool {
	return template.Kind == "rule" && template.ID == "project-agents"
}

func projectRootTemplateConflict(projectRoot string, template TemplateItem) (bool, error) {
	if !isProjectRootTemplate(template) {
		return false, nil
	}
	templateData, err := templatePrimaryContent(template)
	if err != nil {
		return false, err
	}
	existing, err := os.ReadFile(filepath.Join(projectRoot, "AGENTS.md"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read existing AGENTS.md: %w", err)
	}
	return string(existing) != string(templateData), nil
}

func isCodexSkillTemplate(template TemplateItem) bool {
	for _, path := range templateFileCandidates(template) {
		slashed := filepath.ToSlash(path)
		if strings.HasPrefix(slashed, "templates/.agents/skills/") {
			return true
		}
		if strings.EqualFold(filepath.Base(filepath.FromSlash(slashed)), "SKILL.md") &&
			filepath.Base(filepath.Dir(filepath.FromSlash(slashed))) == template.ID {
			return true
		}
	}
	return false
}

func codexSkillTemplateWrites(template TemplateItem) ([]projectTemplateWrite, error) {
	writes := []projectTemplateWrite{}
	root := codexSkillTemplateRoot(template)
	if root == "" {
		return nil, fmt.Errorf("template %s has no codex skill root", template.ID)
	}
	for _, path := range codexSkillTemplateFiles(root) {
		slashed := filepath.ToSlash(path)
		data, err := os.ReadFile(resolveDataPath(path))
		if err != nil {
			continue
		}
		relative, err := filepath.Rel(root, filepath.FromSlash(slashed))
		if err != nil || strings.HasPrefix(relative, "..") {
			continue
		}
		relative = filepath.ToSlash(relative)
		if relative == "" {
			continue
		}
		writes = append(writes, projectTemplateWrite{
			relativePath: filepath.ToSlash(filepath.Join(".agents", "skills", template.ID, filepath.FromSlash(relative))),
			data:         data,
		})
	}
	if len(writes) == 0 {
		return nil, fmt.Errorf("template %s has no codex skill files to sync", template.ID)
	}
	return writes, nil
}

func codexSkillTemplateRoot(template TemplateItem) string {
	for _, path := range templateFileCandidates(template) {
		slashed := filepath.ToSlash(path)
		if strings.EqualFold(filepath.Base(filepath.FromSlash(slashed)), "SKILL.md") {
			return filepath.Dir(filepath.FromSlash(slashed))
		}
	}
	return ""
}

func projectTemplateStem(copy ProjectCopy, template TemplateItem) string {
	if stem := stemFromProjectPath(copy.Path); stem != "" {
		return stem
	}
	if stem := templateFilenameStem(template); stem != "" {
		return stem
	}
	if stem := templateFileStem(template); stem != "" {
		return stem
	}
	if copy.Name != "" {
		return slugify(copy.Name)
	}
	return slugify(template.ID)
}

func templateFileStem(template TemplateItem) string {
	for _, path := range templateFileCandidates(template) {
		base := filepath.Base(filepath.FromSlash(path))
		if strings.HasSuffix(strings.ToLower(base), ".graph.json") {
			continue
		}
		if ext := filepath.Ext(base); ext != "" {
			return strings.TrimSuffix(base, ext)
		}
	}
	return ""
}

func stemFromProjectPath(path string) string {
	before, _, _ := strings.Cut(path, "#")
	base := filepath.Base(filepath.FromSlash(strings.TrimSpace(before)))
	ext := filepath.Ext(base)
	if ext == "" {
		return ""
	}
	return strings.TrimSuffix(base, ext)
}

func agentTemplateWrites(stem string, template TemplateItem) ([]projectTemplateWrite, error) {
	writes := []projectTemplateWrite{}
	for _, path := range pathsMatching(template, "templates/.claude/agents/") {
		data, err := os.ReadFile(resolveDataPath(path))
		if err == nil {
			writes = append(writes, projectTemplateWrite{relativePath: filepath.ToSlash(filepath.Join(".claude", "agents", stem+".md")), data: data})
			break
		}
	}
	for _, path := range pathsMatching(template, "templates/.codex/agents/") {
		data, err := os.ReadFile(resolveDataPath(path))
		if err == nil {
			writes = append(writes, projectTemplateWrite{relativePath: filepath.ToSlash(filepath.Join(".codex", "agents", stem+".toml")), data: data})
			break
		}
	}
	if len(writes) == 0 {
		return markdownTemplateWrites(filepath.ToSlash(filepath.Join(".claude", "agents", stem+".md")), template)
	}
	return writes, nil
}

func markdownTemplateWrites(relativePath string, template TemplateItem) ([]projectTemplateWrite, error) {
	data, err := templatePrimaryContent(template)
	if err != nil {
		return nil, err
	}
	return []projectTemplateWrite{{relativePath: relativePath, data: data}}, nil
}

func workflowTemplateWrites(stem string, template TemplateItem) ([]projectTemplateWrite, error) {
	writes := []projectTemplateWrite{}
	for _, path := range templateFileCandidates(template) {
		resolved := resolveDataPath(path)
		data, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		slashed := filepath.ToSlash(path)
		switch {
		case strings.HasSuffix(strings.ToLower(slashed), ".graph.json"):
			writes = append(writes, projectTemplateWrite{relativePath: filepath.ToSlash(filepath.Join(".claude", "workflows", stem+".graph.json")), data: data})
		case strings.HasSuffix(strings.ToLower(slashed), ".md"):
			writes = append(writes, projectTemplateWrite{relativePath: filepath.ToSlash(filepath.Join(".claude", "workflows", stem+".md")), data: data})
		}
	}
	if len(writes) == 0 && template.Content != "" {
		writes = append(writes, projectTemplateWrite{relativePath: filepath.ToSlash(filepath.Join(".claude", "workflows", stem+".md")), data: []byte(template.Content)})
	}
	if len(writes) == 0 {
		return nil, fmt.Errorf("template %s has no workflow files to sync", template.ID)
	}
	return writes, nil
}

func templatePrimaryContent(template TemplateItem) ([]byte, error) {
	for _, path := range templateFileCandidates(template) {
		if strings.HasSuffix(strings.ToLower(filepath.ToSlash(path)), ".graph.json") {
			continue
		}
		data, err := os.ReadFile(resolveDataPath(path))
		if err == nil {
			return data, nil
		}
	}
	if template.Content != "" {
		return []byte(template.Content), nil
	}
	return nil, fmt.Errorf("template %s has no content to sync", template.ID)
}

func (s *Store) DetachProjectCopy(projectID string, copyID string) (ProjectCopy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	project, hasProject := s.projectByIDLocked(projectID)
	copies := s.data.ProjectConfigSets[projectID]
	for index := range copies {
		if copies[index].ID == copyID {
			relPaths := projectCopyRelativePaths(project, copies[index])
			if hasProject && projectLocalRoot(project) != "" && len(relPaths) > 0 {
				_ = addProjectOwnedPaths(project, relPaths)
				_ = removeProjectTemplateSyncPaths(project, relPaths)
			}
			copies[index].Origin = nil
			copies[index].Status = "detached"
			copies[index].Ownership = OwnershipProjectOwned
			copies[index].RetiredReason = ""
			copies[index].TemplateContent = ""
			copies[index].UnifiedDiff = ""
			copies[index].LocalVersion++
			copies[index].Diff = "Template origin detached. This project copy is now project-only."
			if hasProject && projectLocalRoot(project) != "" {
				copies[index].Issues = lintProjectCopy(projectLocalRoot(project), copies[index])
			}
			s.data.ProjectConfigSets[projectID] = copies
			return cloneProjectCopy(copies[index]), true
		}
	}
	return ProjectCopy{}, false
}

func (s *Store) Templates(kind string) ([]TemplateItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items, ok := s.templateItemsLocked(kind)
	if !ok {
		return nil, false
	}
	if kind == "skills" {
		return cloneTemplateItems(publicSkillTemplates(*items)), true
	}
	return cloneTemplateItems(*items), true
}

func (s *Store) CreateTemplate(kind string, input TemplateInput) (TemplateItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items, ok := s.templateItemsLocked(kind)
	if !ok {
		return TemplateItem{}, false
	}
	itemKind, _ := singularKind(kind)
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = fmt.Sprintf("new-%s", itemKind)
	}
	slug := strings.TrimSpace(input.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	id := uniqueTemplateID(*items, slug)
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "ready"
	}
	if itemKind == "rule" && input.Status == "" {
		status = "active"
	}

	item := TemplateItem{
		ID:        id,
		Kind:      itemKind,
		Slug:      slug,
		Name:      name,
		Version:   1,
		Summary:   defaultString(input.Summary, "New template item."),
		Entry:     input.Entry,
		Files:     append([]string(nil), input.Files...),
		UpdatedAt: nowStamp(),
		Status:    status,
	}
	*items = append(*items, item)
	return cloneTemplateItem(item), true
}

func (s *Store) UpdateTemplate(kind string, templateID string, input TemplateInput) (TemplateItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items, ok := s.templateItemsLocked(kind)
	if !ok {
		return TemplateItem{}, false
	}
	for index := range *items {
		if (*items)[index].ID == templateID {
			item := &(*items)[index]
			if input.Name != "" {
				item.Name = input.Name
			}
			if input.Slug != "" {
				item.Slug = input.Slug
			}
			if input.Summary != "" {
				item.Summary = input.Summary
			}
			if input.Entry != "" {
				item.Entry = input.Entry
			}
			if input.Files != nil {
				item.Files = append([]string(nil), input.Files...)
			}
			if input.Status != "" {
				item.Status = input.Status
			}
			if input.Content != "" {
				item.Content = input.Content
				_ = writeTemplateContentToDisk(*item, input.Content, input.CodexProjection)
			}
			if input.CodexProjection != "" {
				item.CodexProjection = input.CodexProjection
				if input.Content == "" {
					_ = writeTemplateContentToDisk(*item, "", input.CodexProjection)
				}
			}
			item.Version++
			item.UpdatedAt = nowStamp()
			return cloneTemplateItem(*item), true
		}
	}
	return TemplateItem{}, false
}

func (s *Store) DeleteTemplate(kind string, templateID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	items, ok := s.templateItemsLocked(kind)
	if !ok {
		return false
	}
	for index, item := range *items {
		if item.ID == templateID {
			*items = append((*items)[:index], (*items)[index+1:]...)
			return true
		}
	}
	return false
}

func (s *Store) Workflows() []WorkflowSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneWorkflowSummaries(s.workflows)
}

func (s *Store) WorkflowByID(workflowID string) (WorkflowGraph, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	graph, ok := s.workflowGraphs[workflowID]
	if !ok {
		return WorkflowGraph{}, false
	}
	return cloneWorkflowGraph(graph), true
}

func (s *Store) CreateWorkflow(input WorkflowInput) WorkflowSummary {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "new workflow"
	}
	id := s.uniqueWorkflowIDLocked(slugify(name))
	status := defaultString(input.Status, "draft")
	trigger := defaultString(input.Trigger, "manual")
	summary := defaultString(input.Summary, "New workflow process.")

	graph := WorkflowGraph{
		ID:   id,
		Name: name,
		Nodes: []WorkflowNode{
			{ID: "trigger", Type: "trigger", Category: "event", Label: "Manual trigger", Agent: "-", Detail: "Start the workflow from the console.", X: 48, Y: 180},
			{ID: "agent-action", Type: "agent", Category: "action", Label: "Agent action", Agent: "worker", Detail: "Run the first assigned role action.", X: 320, Y: 180},
		},
		Edges: []WorkflowEdge{{From: "trigger", To: "agent-action", Label: "request"}},
	}
	workflow := WorkflowSummary{
		ID:        id,
		Name:      name,
		Status:    status,
		UpdatedAt: nowStamp(),
		Owner:     "template-library",
		Trigger:   trigger,
		Tags:      []string{"manual", "draft"},
		Summary:   summary,
		NodeCount: len(graph.Nodes),
		EdgeCount: len(graph.Edges),
	}
	s.workflows = append(s.workflows, workflow)
	s.workflowGraphs[id] = graph
	s.data.TemplateLibrary.Workflows = append(s.data.TemplateLibrary.Workflows, TemplateItem{
		ID:        id,
		Kind:      "workflow",
		Slug:      id,
		Name:      name,
		Version:   1,
		Summary:   summary,
		Entry:     "templates/.claude/workflows/" + id + ".md",
		Files:     []string{"templates/.claude/workflows/" + id + ".md", "templates/.claude/workflows/" + id + ".graph.json"},
		UpdatedAt: workflow.UpdatedAt,
		Status:    status,
		Source:    "Template Library markdown",
		SourcePaths: []string{
			"templates/.claude/workflows/" + id + ".md",
			"templates/.claude/workflows/" + id + ".graph.json",
		},
		Content: "New workflow template represented as markdown plus graph JSON.",
	})
	return workflow
}

func (s *Store) DuplicateWorkflow(workflowID string) (WorkflowSummary, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var source WorkflowSummary
	found := false
	for _, workflow := range s.workflows {
		if workflow.ID == workflowID {
			source = workflow
			found = true
			break
		}
	}
	if !found {
		return WorkflowSummary{}, false
	}

	sourceGraph, ok := s.workflowGraphs[workflowID]
	if !ok {
		return WorkflowSummary{}, false
	}

	id := s.uniqueWorkflowIDLocked(workflowID + "-copy")
	graph := cloneWorkflowGraph(sourceGraph)
	graph.ID = id
	graph.Name = source.Name + " copy"

	workflow := source
	workflow.ID = id
	workflow.Name = graph.Name
	workflow.Status = "draft"
	workflow.UpdatedAt = nowStamp()
	workflow.Tags = append([]string(nil), source.Tags...)
	workflow.Tags = append(workflow.Tags, "copy")

	s.workflows = append(s.workflows, workflow)
	s.workflowGraphs[id] = graph
	s.data.TemplateLibrary.Workflows = append(s.data.TemplateLibrary.Workflows, TemplateItem{
		ID:        id,
		Kind:      "workflow",
		Slug:      id,
		Name:      workflow.Name,
		Version:   1,
		Summary:   workflow.Summary,
		Entry:     "templates/.claude/workflows/" + id + ".md",
		Files:     []string{"templates/.claude/workflows/" + id + ".md", "templates/.claude/workflows/" + id + ".graph.json"},
		UpdatedAt: workflow.UpdatedAt,
		Status:    workflow.Status,
		Source:    "Template Library markdown",
		SourcePaths: []string{
			"templates/.claude/workflows/" + id + ".md",
			"templates/.claude/workflows/" + id + ".graph.json",
		},
		Content: "Duplicated workflow template represented as markdown plus graph JSON.",
	})
	return workflow, true
}

func (s *Store) UpdateWorkflow(workflowID string, input WorkflowInput) (WorkflowSummary, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for index := range s.workflows {
		if s.workflows[index].ID == workflowID {
			if input.Name != "" {
				s.workflows[index].Name = input.Name
			}
			if input.Status != "" {
				s.workflows[index].Status = input.Status
			}
			if input.Trigger != "" {
				s.workflows[index].Trigger = input.Trigger
			}
			if input.Summary != "" {
				s.workflows[index].Summary = input.Summary
			}
			s.workflows[index].UpdatedAt = nowStamp()
			if graph, ok := s.workflowGraphs[workflowID]; ok {
				graph.Name = s.workflows[index].Name
				s.workflowGraphs[workflowID] = graph
			}
			return s.workflows[index], true
		}
	}
	return WorkflowSummary{}, false
}

func (s *Store) UpdateWorkflowGraph(workflowID string, graph WorkflowGraph) (WorkflowGraph, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.workflowGraphs[workflowID]; !ok {
		return WorkflowGraph{}, false
	}
	graph.ID = workflowID
	if strings.TrimSpace(graph.Name) == "" {
		graph.Name = s.workflowGraphs[workflowID].Name
	}
	cloned := cloneWorkflowGraph(graph)
	s.workflowGraphs[workflowID] = cloned

	for index := range s.workflows {
		if s.workflows[index].ID == workflowID {
			s.workflows[index].Name = graph.Name
			s.workflows[index].NodeCount = len(graph.Nodes)
			s.workflows[index].EdgeCount = len(graph.Edges)
			s.workflows[index].UpdatedAt = nowStamp()
			break
		}
	}
	for index := range s.data.TemplateLibrary.Workflows {
		if s.data.TemplateLibrary.Workflows[index].ID == workflowID {
			s.data.TemplateLibrary.Workflows[index].Name = graph.Name
			s.data.TemplateLibrary.Workflows[index].UpdatedAt = nowStamp()
			break
		}
	}

	return cloneWorkflowGraph(cloned), true
}

func (s *Store) DeleteWorkflow(workflowID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for index, workflow := range s.workflows {
		if workflow.ID == workflowID {
			s.workflows = append(s.workflows[:index], s.workflows[index+1:]...)
			delete(s.workflowGraphs, workflowID)
			for templateIndex, item := range s.data.TemplateLibrary.Workflows {
				if item.ID == workflowID {
					s.data.TemplateLibrary.Workflows = append(s.data.TemplateLibrary.Workflows[:templateIndex], s.data.TemplateLibrary.Workflows[templateIndex+1:]...)
					break
				}
			}
			return true
		}
	}
	return false
}

func (s *Store) projectByIDLocked(projectID string) (Project, bool) {
	for _, project := range s.data.Projects {
		if project.ID == projectID {
			return project, true
		}
	}
	return Project{}, false
}

func (s *Store) templateItemsLocked(kind string) (*[]TemplateItem, bool) {
	normalized, ok := collectionKind(kind)
	if !ok {
		return nil, false
	}
	switch normalized {
	case "agents":
		return &s.data.TemplateLibrary.Agents, true
	case "rules":
		return &s.data.TemplateLibrary.Rules, true
	case "skills":
		return &s.data.TemplateLibrary.Skills, true
	default:
		return nil, false
	}
}

func (s *Store) uniqueProjectIDLocked(base string) string {
	existing := make(map[string]bool, len(s.data.Projects))
	for _, project := range s.data.Projects {
		existing[project.ID] = true
	}
	return uniqueID(base, existing)
}

func (s *Store) uniqueWorkflowIDLocked(base string) string {
	existing := make(map[string]bool, len(s.workflows))
	for _, workflow := range s.workflows {
		existing[workflow.ID] = true
	}
	return uniqueID(base, existing)
}

func Projects() []Project {
	return NewStore().Projects()
}

func ProjectByID(projectID string) (Project, bool) {
	return NewStore().ProjectByID(projectID)
}

func ProjectConfigSet(projectID string, kind string) []ProjectCopy {
	copies, _ := NewStore().ProjectConfigSet(projectID, kind)
	return copies
}

func Templates(kind string) []TemplateItem {
	items, ok := NewStore().Templates(kind)
	if !ok {
		return nil
	}
	return items
}

func Workflows() []WorkflowSummary {
	return mockWorkflows()
}

func WorkflowByID(workflowID string) (WorkflowGraph, bool) {
	graph, ok := btdWorkflowGraphs()[workflowID]
	if ok {
		return graph, true
	}
	return WorkflowGraph{}, false
}

func ModelRoutes() []ModelRoute {
	config := codexrouter.DefaultConfig()
	routes := make([]ModelRoute, 0, len(config.Routes))
	for _, route := range config.Routes {
		routes = append(routes, ModelRoute{
			ID:       modelProxyRouteID(route.ID),
			Client:   "Codex Responses",
			Source:   route.ID,
			Target:   route.Model,
			Provider: modelProxyProvider(route),
			Endpoint: modelProxyEndpoint(route),
			Auth:     modelProxyAuth(route),
			Status:   "ready",
		})
	}
	return routes
}

func ResolveModelRoute(client string, model string) (ModelRouteResolution, bool) {
	normalizedClient := strings.ToLower(client)
	normalizedModel := strings.ToLower(model)

	switch normalizedClient {
	case "codex", "codex responses":
		for _, route := range codexrouter.DefaultConfig().Routes {
			if strings.ToLower(route.ID) != normalizedModel {
				continue
			}
			return ModelRouteResolution{
				RouteID:     modelProxyRouteID(route.ID),
				Client:      "Codex Responses",
				SourceModel: model,
				TargetModel: route.Model,
				Provider:    modelProxyProvider(route),
				Endpoint:    modelProxyEndpoint(route),
				Auth:        modelProxyAuth(route),
				Passthrough: route.API == "responses" && route.AuthMode == "codex_openai",
			}, true
		}
	}

	return ModelRouteResolution{}, false
}

func modelProxyRouteID(modelID string) string {
	replacer := strings.NewReplacer(".", "", "-", "-")
	return "codex-" + replacer.Replace(modelID)
}

func modelProxyProvider(route codexrouter.Route) string {
	if route.AuthMode == "codex_openai" {
		return "ChatGPT Subscription"
	}
	return route.Provider
}

func modelProxyEndpoint(route codexrouter.Route) string {
	if route.API == "responses" {
		return strings.TrimRight(route.BaseURL, "/") + "/responses"
	}
	if route.API == "chat_completions" {
		return strings.TrimRight(route.BaseURL, "/") + "/chat/completions"
	}
	return route.BaseURL
}

func modelProxyAuth(route codexrouter.Route) string {
	switch route.AuthMode {
	case "codex_openai":
		return "Codex bearer"
	case "api_key":
		return route.APIKeyEnv
	default:
		return route.AuthMode
	}
}

func TemplateBootstrapData() BootstrapData {
	library := hydrateTemplateLibraryFromFiles(TemplateLibrary{
		Agents: btdAgentTemplates(),
		Rules:  btdRuleTemplates(),
		Skills: btdSkillTemplates(),
	})
	return BootstrapData{
		TemplateLibrary:   library,
		Projects:          []Project{},
		ProjectConfigSets: map[string][]ProjectCopy{},
	}
}

func btdAgentTemplates() []TemplateItem {
	type agentSpec struct {
		id        string
		summary   string
		model     string
		effort    string
		skills    []string
		tools     []string
		mcp       []string
		content   string
		updatedAt string
	}

	specs := []agentSpec{}

	items := make([]TemplateItem, 0, len(specs))
	for _, spec := range specs {
		items = append(items, TemplateItem{
			ID:              spec.id,
			Kind:            "agent",
			Slug:            spec.id,
			Name:            spec.id,
			Version:         1,
			Summary:         spec.summary,
			UpdatedAt:       spec.updatedAt,
			Status:          "ready",
			ModelTier:       spec.model,
			RulesCount:      5,
			SkillsCount:     len(spec.skills),
			RelatedRules:    agentRelatedRules(spec.id),
			RelatedSkills:   append([]string(nil), spec.skills...),
			Tools:           append([]string(nil), spec.tools...),
			MCP:             append([]string(nil), spec.mcp...),
			SourcePaths:     agentTemplateSourcePaths(spec.id),
			Content:         spec.content,
			CodexProjection: fmt.Sprintf("name = %q\nmodel = %q\nmodel_reasoning_effort = %q", spec.id, spec.model, spec.effort),
			ClaudeSource:    agentTemplateSourcePaths(spec.id)[0],
		})
	}
	return items
}

func agentRelatedRules(id string) []string {
	if strings.HasPrefix(id, "dotnet-") {
		return []string{
			"dotnet-01-project-model",
			"dotnet-02-runtime-safety",
			"dotnet-03-library-compatibility",
		}
	}
	return []string{"01-communication", "02-safety", "go-coding"}
}

func agentTemplateSourcePaths(id string) []string {
	claudePath := "templates/.claude/agents/" + id + ".md"
	codexPath := "templates/.codex/agents/" + id + ".toml"
	if _, err := os.Stat(resolveDataPath(claudePath)); err == nil {
		return []string{claudePath, codexPath, ".claude/agents/" + id + ".md", ".codex/agents/" + id + ".toml"}
	}
	return []string{"templates/.claude/agents/go-" + id + ".md", "templates/.codex/agents/go-" + id + ".toml", ".claude/agents/" + id + ".md", ".codex/agents/" + id + ".toml"}
}

func btdRuleTemplates() []TemplateItem {
	specs := []struct {
		id        string
		summary   string
		content   string
		updatedAt string
	}{
		{
			id:        "01-communication",
			summary:   "定义中文沟通、何时提问、何时直接做，以及简洁输出格式。",
			content:   "始终中文回复；需求明确且范围可验证时直接执行；代码位置使用 file.go:123；避免无意义过渡句。",
			updatedAt: "2026-06-20 10:25",
		},
		{
			id:        "project-agents",
			summary:   "项目根目录 AGENTS.md 的通用工具入口、来源声明、角色约定与执行底线。",
			content:   "作为可选根文件模板安装到 AGENTS.md；默认不覆盖现有项目文件，需显式同步后才可替换。",
			updatedAt: "2026-07-15 18:10",
		},
		{
			id:        "02-safety",
			summary:   "定义 Git、文件、验证和不可逆操作的安全边界。",
			content:   "不 force push、不 reset --hard、不覆盖未知修改；修改代码后必须 go build；删除数据等不可逆操作要先确认。",
			updatedAt: "2026-06-20 10:26",
		},
		{
			id:        "go-coding",
			summary:   "Go 编码与测试规范，覆盖代码质量、高危暗坑、错误处理、Go 注释与日志、并发安全、性能、生成文件和 Go 测试验证。",
			content:   "先找现有实现；错误带上下文且禁 typed-nil/裸 nolint；防 slice 别名与热循环 time.After；goroutine 必有退出路径；测试用表驱动并按需跑 -race/golangci-lint。",
			updatedAt: "2026-12-09 18:00",
		},
		{
			id:        "coding",
			summary:   "Language-neutral comment and logging principles shared by every project type.",
			content:   "Comment public contracts and non-obvious internal behavior in at most three lines; log with the project logger using clear levels, identifiers, and no secrets.",
			updatedAt: "2026-11-13 12:00",
		},
		{
			id:        "knowledge-retrieval",
			summary:   "在浏览本地 KnowledgeBase 前先使用 Nexus Knowledge Retrieval，并规定失败回退。",
			content:   "开始项目任务前先检索知识库；不可用时记录失败原因，再按本地项目资料继续。",
			updatedAt: "2026-07-15 00:00",
		},
		{
			id:        "test-driven-change",
			summary:   "Defines necessary change scope, test-design classification, and evidence-based verification.",
			content:   "Classify each change first; test behavioral changes before implementation, reproduce defects before fixes, and verify contracts at their boundaries.",
			updatedAt: "2026-11-11 15:08",
		},
		{
			id:        "unity-01-project-model",
			summary:   "Unity project model rule for Runtime/Editor boundaries, Prefab, Scene, .meta, generated files, and serialized references.",
			content:   "Separate Runtime and Editor code; do not hand-edit generated Views; Prefab, Scene, .meta, and asset changes require evidence.",
			updatedAt: "2026-06-23 19:41",
		},
		{
			id:        "unity-id-bugfix-safety",
			summary:   "Unity bugfix safety rule requiring reproduction, root cause, smallest fix, and regression evidence.",
			content:   "Reproduce first, identify root cause, avoid speculative fixes, and verify compile, Console, tests, and reproduction path.",
			updatedAt: "2026-06-23 19:42",
		},
		{
			id:        "unity-id-logic-mod-safety",
			summary:   "Unity logic modification safety rule for scope, compatibility, lifecycle, async, and boundary risks.",
			content:   "Describe current and target behavior before editing; avoid accidental UI, asset, or generated-file changes.",
			updatedAt: "2026-06-23 19:43",
		},
		{
			id:        "unity-id-ui-safety",
			summary:   "Unity UI safety rule for UGUI, TMP, input locks, adaptation, and interaction risks.",
			content:   "Reuse existing UI patterns and verify open, close, repeat open, input-lock release, Safe Area, anchors, overflow, and list bounds.",
			updatedAt: "2026-06-23 19:44",
		},
		{
			id:        "unity-coding",
			summary:   "Unity C# runtime/memory guardrails, XML documentation, and logging rule layered on the shared coding rule.",
			content:   "Keep Unity APIs on main thread; use == null for UnityEngine.Object; avoid hot-path allocations/closures; respect IL2CPP/AOT; single-line XML docs and no per-frame logs above Debug.",
			updatedAt: "2026-12-09 18:00",
		},
		{
			id:        "dotnet-coding",
			summary:   ".NET coding, type safety, async/error, XML documentation, structured logging, and testing rule layered on the shared coding rule.",
			content:   "Sealed by default; disciplined NRT and readonly struct; no blocking async or empty catch; hot-path allocation & EF Core guardrails; TimeProvider tests and zero slop.",
			updatedAt: "2026-12-09 18:00",
		},
		{
			id:        "dotnet-01-project-model",
			summary:   ".NET project model rule for SDK, solution/project files, build properties, package management, analyzers, tests, and CI.",
			content:   "Inspect global.json, solution/project files, Directory.Build.*, Directory.Packages.*, analyzers, tests, and CI before changing conventions.",
			updatedAt: "2026-07-28 12:00",
		},
		{
			id:        "dotnet-02-runtime-safety",
			summary:   ".NET runtime safety rule for cancellation, host lifecycle, disposal, timeout/retry, logging, and configuration.",
			content:   "Preserve cancellation, hosted-service lifecycle, resource disposal, retry/timeout behavior, structured logs, and secret-safe configuration.",
			updatedAt: "2026-07-28 12:00",
		},
		{
			id:        "dotnet-03-library-compatibility",
			summary:   ".NET class-library compatibility rule for public APIs, nullability, exceptions, packages, and versioning.",
			content:   "Identify public API, nullable, exception, package, and versioning impact before making a compatibility-affecting change.",
			updatedAt: "2026-07-28 12:00",
		},
	}

	items := make([]TemplateItem, 0, len(specs))
	for _, spec := range specs {
		path := btdRuleTemplatePath(spec.id)
		items = append(items, TemplateItem{
			ID:              spec.id,
			Kind:            "rule",
			Slug:            spec.id,
			Name:            spec.id,
			Version:         1,
			Summary:         spec.summary,
			Entry:           path,
			Files:           []string{path},
			UpdatedAt:       spec.updatedAt,
			Status:          "active",
			Source:          "Copied rule markdown",
			SourcePaths:     []string{path, ".claude/rules/" + spec.id + ".md"},
			Content:         spec.content,
			CodexProjection: fmt.Sprintf("[rules.%s]\nsource = %q", strings.TrimPrefix(spec.id, "0"), path),
			ClaudeSource:    path,
		})
	}
	return items
}

func btdSkillTemplates() []TemplateItem {
	specs := []struct {
		id               string
		summary          string
		content          string
		applicableAgents []string
		updatedAt        string
	}{
		{
			id:               "review-feedback",
			summary:          "审核反馈动态纳入规范，用于把重复或高风险审核发现沉淀为规则。",
			content:          "只纳入重复出现或高风险模式；规则需具体可执行，并标注负责检查的 reviewer 角色。",
			applicableAgents: []string{},
			updatedAt:        "2026-06-20 10:39",
		},
		{
			id:               "nexus-knowledge-retrieval",
			summary:          "从当前仓库路径自动解析 Nexus Project，并通过 GBrain 加载当前项目组的 Approved KnowledgeBase 上下文。",
			content:          "开发前只提供查询内容；Skill 自动解析项目和项目组，调用既有 knowledge/retrieve 接口并输出 token-budgeted Context Pack。",
			applicableAgents: []string{},
			updatedAt:        "2026-07-20 00:00",
		},
	}

	items := make([]TemplateItem, 0, len(specs))
	for _, spec := range specs {
		path := btdSkillTemplatePath(spec.id)
		items = append(items, TemplateItem{
			ID:               spec.id,
			Kind:             "skill",
			Slug:             spec.id,
			Name:             spec.id,
			Version:          1,
			Summary:          spec.summary,
			Entry:            path,
			Files:            skillTemplateFiles(spec.id, path),
			UpdatedAt:        spec.updatedAt,
			Status:           "ready",
			Source:           "Copied skill markdown",
			ApplicableAgents: append([]string(nil), spec.applicableAgents...),
			SourcePaths:      []string{path},
			Content:          spec.content,
			ClaudeSource:     path,
		})
	}
	return items
}

func skillTemplateFiles(id string, path string) []string {
	if strings.HasPrefix(filepath.ToSlash(path), "templates/.agents/skills/") {
		return codexSkillTemplateFiles(filepath.ToSlash(filepath.Join("templates", ".agents", "skills", id)))
	}
	return []string{path}
}

func codexSkillTemplateFiles(root string) []string {
	resolvedRoot := resolveDataPath(root)
	files := []string{}
	_ = filepath.Walk(resolvedRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(resolvedRoot, path)
		if err != nil || strings.HasPrefix(relative, "..") {
			return nil
		}
		files = append(files, filepath.ToSlash(filepath.Join(root, relative)))
		return nil
	})
	return files
}

func btdRuleTemplatePath(id string) string {
	switch id {
	case "project-agents":
		return "templates/AGENTS.md"
	case "00-routing":
		return "templates/.claude/rules/go-00-routing.md"
	case "02-safety":
		return "templates/.claude/rules/go-02-safety.md"
	case "unity-00-routing", "unity-01-project-model", "unity-id-bugfix-safety", "unity-id-logic-mod-safety", "unity-id-ui-safety":
		return "templates/.claude/rules/" + id + ".md"
	default:
		return "templates/.claude/rules/" + id + ".md"
	}
}

func btdSkillTemplatePath(id string) string {
	switch id {
	case "nexus-knowledge-retrieval":
		return "templates/.agents/skills/" + id + "/SKILL.md"
	default:
		return "templates/.claude/skills/" + id + "/SKILL.md"
	}
}

type btdWorkflowSpec struct {
	id        string
	name      string
	trigger   string
	owner     string
	summary   string
	content   string
	tags      []string
	status    string
	updatedAt string
}

func btdWorkflowSpecs() []btdWorkflowSpec {
	return []btdWorkflowSpec{
		{
			id:        "feature-development",
			name:      "$wf-go-feat Go 业务变更",
			trigger:   "$wf-go-feat",
			owner:     "sisyphus",
			summary:   "统一处理 Go 新功能、既有行为修改和跨文件业务调整；先探索知识与真实代码，再经目标门和质量门交付。",
			content:   "加载规则、知识库路由和真实代码后生成待审核目标契约；必要时等待用户确认；复杂任务使用有边界的 Task Capsule Loop；每轮都通过目标门和质量门，并受证据和重试上限约束。",
			tags:      []string{"routing", "feature", "modification", "quality-gate", "bounded-loop"},
			status:    "ready",
			updatedAt: "2026-07-15 00:00",
		},
		{
			id:        "bugfix",
			name:      "$wf-go-bugfix Bug \u6392\u67e5\u4fee\u590d",
			trigger:   "$wf-go-bugfix",
			owner:     "debugger",
			summary:   "Go \u62a5\u9519\u3001\u5d29\u6e83\u3001\u5931\u8d25\u6d4b\u8bd5\u6216\u884c\u4e3a\u7c7b bug \u6392\u67e5\uff1b\u4ee5\u590d\u73b0\u548c\u8bc1\u636e\u4e3a\u5148\uff0c\u56f4\u7ed5\u6700\u5c0f\u6839\u56e0\u4fee\u590d\u505a\u6709\u754c loop\u3002",
			content:   "Bugfix Owner \u7ef4\u62a4 Loop Capsule \u548c\u9000\u51fa\u6761\u4ef6\uff1b\u5148\u590d\u73b0\u548c\u8bca\u65ad\uff0c\u6ca1\u53ef\u9760\u7ebf\u7d22\u5148\u52a0\u5173\u952e\u65e5\u5fd7\uff1b\u6709\u8bc1\u636e\u540e\u6700\u5c0f\u4fee\u590d\u5e76\u9a8c\u8bc1\uff0c\u5931\u8d25\u5219\u538b\u7f29\u4e0a\u4e0b\u6587\u8fdb\u5165\u4e0b\u4e00\u8f6e\u6216\u9000\u51fa\u63d0\u4ea4\u8bc1\u636e\u3002",
			tags:      []string{"routing", "bugfix", "root-cause"},
			status:    "ready",
			updatedAt: "2026-06-20 11:02",
		},
		{
			id:        "code-review",
			name:      "$wf-go-review 代码审核",
			trigger:   "$wf-go-review",
			owner:     "sisyphus",
			summary:   "当前改动审核，logic、perf、security 三个 reviewer 并行后汇总去重。",
			content:   "并行派发 reviewer-logic、reviewer-perf、reviewer-security，再合并 findings 并按严重度分级。",
			tags:      []string{"routing", "review", "parallel"},
			status:    "ready",
			updatedAt: "2026-06-20 11:03",
		},
		{
			id:        "design",
			name:      "$wf-design 方案设计",
			trigger:   "$wf-design",
			owner:     "prometheus",
			summary:   "只出方案不写代码，适合架构决策、技术选型和复杂实现前置设计。",
			content:   "先问 2-3 个澄清问题；prometheus 读 skill 和 graphify 摸底；提出方案对比、推荐方案并落盘 docs/dev-plans。",
			tags:      []string{"routing", "design", "planning"},
			status:    "ready",
			updatedAt: "2026-06-20 11:04",
		},
		{
			id:        "research",
			name:      "$wf-research 理解/调研",
			trigger:   "$wf-research",
			owner:     "oracle",
			summary:   "只读不改，用于代码理解、调用链追踪和外部文档调研。",
			content:   "代码理解走 oracle + graphify；外部文档走 librarian + context7；输出结论、关键路径和参考代码位置。",
			tags:      []string{"routing", "research", "read-only"},
			status:    "ready",
			updatedAt: "2026-06-20 11:05",
		},
		{
			id:        "commit-gate",
			name:      "$wf-commit 提交检查",
			trigger:   "$wf-commit",
			owner:     "gatekeeper",
			summary:   "提交前门禁，扫描 git diff 并生成风险清单，高风险逐项确认。",
			content:   "gatekeeper 扫描 diff；有高风险项则逐项向用户确认；全部确认后 commit，不自动 push。",
			tags:      []string{"routing", "commit", "gate"},
			status:    "ready",
			updatedAt: "2026-06-20 11:06",
		},
		{
			id:        "lark-integration",
			name:      "$wf-lark 飞书操作",
			trigger:   "$wf-lark",
			owner:     "librarian",
			summary:   "飞书文档、消息、多维表格等操作入口，路由到具体 lark-* skill。",
			content:   "查飞书文档、发消息或操作多维表格时触发 feishu skill；$wf-go-feat 阅读飞书需求文档时也可触发。",
			tags:      []string{"routing", "lark", "integration"},
			status:    "ready",
			updatedAt: "2026-06-20 11:08",
		},
		{
			id:        "subagent-driven-development",
			name:      "$wf-subagents 并行分工开发",
			trigger:   "$wf-subagents",
			owner:     "sisyphus",
			summary:   "用户明确要求 subagent、并行或分工执行时，按独立任务边界派发并由主会话集成验证。",
			content:   "先拆分独立任务和 ownership；只派发非重叠写入范围；主会话检查 diff、集成结果并做最终验证。",
			tags:      []string{"routing", "subagent", "parallel", "delegation"},
			status:    "ready",
			updatedAt: "2026-06-22 15:11",
		},
		{
			id:        "dotnet-feature-development",
			name:      "$wf-dotnet-feature .NET Feature Development",
			trigger:   "$wf-dotnet-feature",
			owner:     "dotnet-developer",
			summary:   "Develop a focused .NET class-library or hosted-service capability while preserving project conventions and runtime safety.",
			content:   "Inspect the SDK/project model and call paths, implement the smallest compatible change, verify build/tests, and submit actual Task Run evidence.",
			tags:      []string{"dotnet", "feature", "library", "hosted-service"},
			status:    "ready",
			updatedAt: "2026-07-28 12:00",
		},
		{
			id:        "dotnet-bugfix",
			name:      "$wf-dotnet-bugfix .NET Bugfix",
			trigger:   "$wf-dotnet-bugfix",
			owner:     "dotnet-debugger",
			summary:   "Reproduce, diagnose, minimally fix, and regress a .NET build, test, runtime, configuration, concurrency, or cancellation defect.",
			content:   "Reproduce first, collect root-cause evidence, make the smallest compatible correction, verify the regression path, and submit actual Task Run evidence.",
			tags:      []string{"dotnet", "bugfix", "root-cause", "runtime-safety"},
			status:    "ready",
			updatedAt: "2026-07-28 12:00",
		},
		{
			id:        "dotnet-code-review",
			name:      "$wf-dotnet-review .NET Code Review",
			trigger:   "$wf-dotnet-review",
			owner:     "dotnet-reviewer",
			summary:   "Review a .NET class-library or hosted-service change for API, runtime, dependency, and verification risk.",
			content:   "Review read-only by default; report API compatibility, runtime safety, dependency, and validation findings with actual evidence.",
			tags:      []string{"dotnet", "review", "compatibility", "runtime-safety"},
			status:    "ready",
			updatedAt: "2026-07-28 12:00",
		},
		{
			id:        "bug-investigation",
			name:      "$wf-unity-bugfix Unity Bug Investigation",
			trigger:   "$wf-unity-bugfix",
			owner:     "unity-debugger",
			summary:   "Investigate and fix Unity compile, Console, runtime, UI, asset, or test failures with reproduction-first discipline.",
			content:   "debugger reproduces and finds root cause; bugfix developer fixes; regression evaluator verifies; bugfix reviewer reviews.",
			tags:      []string{"unity", "bugfix", "root-cause", "evaluation"},
			status:    "ready",
			updatedAt: "2026-06-23 20:00",
		},
		{
			id:        "logic-modification",
			name:      "$wf-unity-logic-mod Unity Logic Modification",
			trigger:   "$wf-unity-logic-mod",
			owner:     "unity-logic-developer",
			summary:   "Modify existing non-UI Unity C# logic after current and target behavior are clear.",
			content:   "logic developer implements; regression evaluator verifies new and old behavior; logic reviewer checks boundaries and compatibility.",
			tags:      []string{"unity", "logic", "verification", "evaluation"},
			status:    "ready",
			updatedAt: "2026-06-23 20:01",
		},
		{
			id:        "ui-feature-development",
			name:      "$wf-unity-ui-feature Unity UI Feature Development",
			trigger:   "$wf-unity-ui-feature",
			owner:     "unity-ui-developer",
			summary:   "Develop Unity UI pages, popups, Presenter, ViewModel, Resolver, Prefab, or interaction features.",
			content:   "ui developer implements; asset safety evaluator checks assets; regression evaluator verifies interactions; evaluator archives evidence.",
			tags:      []string{"unity", "ui", "asset-safety", "evaluation"},
			status:    "ready",
			updatedAt: "2026-06-23 20:02",
		},
		{
			id:        "ui-quick",
			name:      "$wf-unity-ui-quick Unity UI Quick Fix",
			trigger:   "$wf-unity-ui-quick",
			owner:     "quick-developer",
			summary:   "Make a narrow Unity UI View or ViewModel fix without changing protocol, cache, service, prefab, scene, generated files, or cross-feature data flow.",
			content:   "quick planner confirms the bounded scope; quick developer makes the smallest handwritten change or diagnostic; quick verifier checks compile risk, generated-file safety, and available Unity evidence.",
			tags:      []string{"unity", "ui", "quick", "bounded-change"},
			status:    "ready",
			updatedAt: "2026-07-15 17:30",
		},
	}
}

func btdProjectConfigCopies(library TemplateLibrary) []ProjectCopy {
	copies := make([]ProjectCopy, 0, len(library.Agents)+len(library.Rules)+len(library.Skills)+len(library.Workflows))
	for index, item := range library.Agents {
		copies = append(copies, projectCopyFromTemplate(item, index, btdCopyStatus(item.ID), btdCopyDiff(item.ID)))
	}
	for index, item := range library.Rules {
		copies = append(copies, projectCopyFromTemplate(item, index, btdCopyStatus(item.ID), btdCopyDiff(item.ID)))
	}
	for index, item := range library.Skills {
		copies = append(copies, projectCopyFromTemplate(item, index, btdCopyStatus(item.ID), btdCopyDiff(item.ID)))
	}
	for index, item := range library.Workflows {
		copies = append(copies, projectCopyFromTemplate(item, index, btdCopyStatus(item.ID), btdCopyDiff(item.ID)))
	}
	return copies
}

func projectCopyFromTemplate(item TemplateItem, index int, status string, diff string) ProjectCopy {
	path := item.Entry
	if path == "" && len(item.SourcePaths) > 0 {
		path = item.SourcePaths[0]
	}
	copy := ProjectCopy{
		ID:           "proj_" + item.Kind + "_btd_" + strings.ReplaceAll(item.ID, "-", "_"),
		Kind:         item.Kind,
		Name:         item.Name,
		LocalVersion: 1 + index%3,
		SyncMode:     "manual",
		Status:       status,
		Path:         path,
		Diff:         diff,
	}
	if status != "detached" {
		copy.Origin = &Origin{
			TemplateID:  item.ID,
			BaseVersion: item.Version,
			BaseHash:    contentHash(item.ID, item.Version),
		}
	}
	return copy
}

func btdCopyStatus(templateID string) string {
	return "synced"
}

func btdCopyDiff(templateID string) string {
	return "No content changes. Project copy is synced with the Template Library baseline."
}

func mockWorkflows() []WorkflowSummary {
	specs := btdWorkflowSpecs()
	graphs := btdWorkflowGraphs()
	workflows := make([]WorkflowSummary, 0, len(specs))
	for _, spec := range specs {
		graph := graphs[spec.id]
		workflows = append(workflows, WorkflowSummary{
			ID:        spec.id,
			Name:      spec.name,
			Status:    spec.status,
			UpdatedAt: spec.updatedAt,
			Owner:     spec.owner,
			Trigger:   spec.trigger,
			Tags:      append([]string(nil), spec.tags...),
			Summary:   spec.summary,
			NodeCount: len(graph.Nodes),
			EdgeCount: len(graph.Edges),
		})
	}
	return workflows
}

func btdWorkflowGraphs() map[string]WorkflowGraph {
	graphs := make(map[string]WorkflowGraph)
	for _, spec := range btdWorkflowSpecs() {
		graphs[spec.id] = workflowGraphFromRoutingSpec(spec)
	}
	return graphs
}

func workflowGraphFromRoutingSpec(spec btdWorkflowSpec) WorkflowGraph {
	if spec.id == "bugfix" {
		return WorkflowGraph{
			ID:   spec.id,
			Name: spec.name,
			Nodes: []WorkflowNode{
				{ID: "start", Type: "input", Category: "event", Label: "\u5f00\u59cb", Agent: "-", Detail: "\u7528\u6237 bug \u63cf\u8ff0\u6216\u5931\u8d25\u6d4b\u8bd5\u8fdb\u5165 $wf-go-bugfix\u3002", X: 430, Y: 40},
				{ID: "owner", Type: "agent", Category: "action", Label: "Bugfix \u4e3b\u63a7", Agent: "bugfix-owner", Detail: "\u521b\u5efa workflow run\uff0c\u52a0\u8f7d\u89c4\u5219\u4e0e skill\uff0c\u7ef4\u62a4 Loop \u80f6\u56ca\u4e0e\u9000\u51fa\u9884\u7b97\u3002", X: 430, Y: 190},
				{ID: "reproduce", Type: "agent", Category: "action", Label: "\u590d\u73b0\u5931\u8d25", Agent: "reproducer", Detail: "\u8bb0\u5f55\u547d\u4ee4\u3001\u8f93\u5165\u3001\u9519\u8bef\u4e0e\u73af\u5883\uff1b\u4f18\u5148\u6784\u9020\u6700\u5c0f\u5931\u8d25\u56de\u5f52\u6d4b\u8bd5\u3002", X: 430, Y: 340},
				{ID: "evidence_gate", Type: "condition", Category: "condition", Label: "\u7ebf\u7d22\u662f\u5426\u53ef\u9760", Agent: "debugger", Detail: "\u5224\u65ad\u6839\u56e0\u7ebf\u7d22\u662f\u5426\u8db3\u591f\u53ef\u9760\uff1b\u4f4e\u7f6e\u4fe1\u5ea6\u4e0d\u80fd\u76f4\u63a5\u6539\u884c\u4e3a\u3002", X: 430, Y: 520},
				{ID: "probe", Type: "transform", Category: "action", Label: "\u52a0\u5173\u952e\u65e5\u5fd7/\u63a2\u9488", Agent: "debugger", Detail: "\u65e0\u53ef\u9760\u7ebf\u7d22\u65f6\uff0c\u5148\u52a0\u6700\u5c0f\u8bca\u65ad\u65e5\u5fd7\u6216\u63a2\u9488\uff0c\u7b49\u5f85\u65b0\u7684\u8fd0\u884c\u65f6\u8bc1\u636e\u3002", X: 90, Y: 520},
				{ID: "diagnose", Type: "agent", Category: "action", Label: "\u8bca\u65ad\u6839\u56e0", Agent: "debugger", Detail: "\u5f62\u6210\u6839\u56e0\u5047\u8bbe\uff0c\u8bb0\u5f55\u7f6e\u4fe1\u5ea6\u3001\u652f\u6301\u8bc1\u636e\u4e0e\u53cd\u5bf9\u8bc1\u636e\u3002", X: 430, Y: 700},
				{ID: "patch", Type: "agent", Category: "action", Label: "\u6700\u5c0f\u4fee\u590d", Agent: "implementer", Detail: "\u53ea\u4fee\u6839\u56e0\uff0c\u4e0d\u505a\u987a\u624b\u91cd\u6784\uff1b\u8bb0\u5f55 patch \u610f\u56fe\u4e0e\u6539\u52a8\u6587\u4ef6\u3002", X: 430, Y: 850},
				{ID: "verify", Type: "agent", Category: "action", Label: "\u9a8c\u8bc1\u4fee\u590d", Agent: "verifier", Detail: "\u8fd0\u884c\u590d\u73b0\u3001\u56de\u5f52\u3001\u53d7\u5f71\u54cd package \u6216\u6784\u5efa\u9a8c\u8bc1\u3002", X: 430, Y: 1000},
				{ID: "loop_control", Type: "loop", Category: "condition", Label: "Loop \u63a7\u5236", Agent: "bugfix-owner", Detail: "\u9a8c\u8bc1\u540e\u7edf\u4e00\u51b3\u7b56\uff1a\u901a\u8fc7\u5c31\u9000\u51fa\uff1b\u5931\u8d25\u4e14\u4ecd\u6709\u9884\u7b97\u5c31\u8fdb\u5165\u4e0b\u4e00\u8f6e\u3002", X: 430, Y: 1180},
				{ID: "capsule", Type: "transform", Category: "data", Label: "\u538b\u7f29\u4e0a\u4e0b\u6587", Agent: "bugfix-owner", Detail: "\u538b\u7f29\u672c\u8f6e\u5931\u8d25\u4fe1\u606f\uff0c\u4f5c\u4e3a\u4e0b\u4e00\u8f6e\u8bca\u65ad\u8f93\u5165\u3002", X: 430, Y: 1360},
				{ID: "exit_gate", Type: "condition", Category: "condition", Label: "\u9000\u51fa\u68c0\u67e5", Agent: "bugfix-owner", Detail: "\u786e\u8ba4\u9000\u51fa\u539f\u56e0\uff1a\u6210\u529f\u3001\u9884\u7b97\u8017\u5c3d\u3001\u540c\u9519\u91cd\u590d\u3001\u4f4e\u7f6e\u4fe1\u5ea6\u6216\u9a8c\u8bc1\u963b\u585e\u3002", X: 770, Y: 1180},
				{ID: "submit", Type: "output", Category: "data", Label: "\u63d0\u4ea4\u8bc1\u636e", Agent: "learning-curator", Detail: "\u63d0\u4ea4 Task Run Evidence\uff0c\u72b6\u6001\u4e3a success\u3001partial_success\u3001failed\u3001cancelled \u6216 blocked\u3002", X: 770, Y: 1360},
			},
			Edges: []WorkflowEdge{
				{From: "start", To: "owner", Label: "\u542f\u52a8"},
				{From: "owner", To: "reproduce", Label: "\u521d\u59cb\u5316"},
				{From: "reproduce", To: "evidence_gate", Label: "\u5931\u8d25\u8bc1\u636e"},
				{From: "evidence_gate", To: "probe", Label: "\u65e0\u53ef\u9760\u7ebf\u7d22"},
				{From: "evidence_gate", To: "diagnose", Label: "\u7ebf\u7d22\u53ef\u9760"},
				{From: "probe", To: "exit_gate", Label: "\u7b49\u5f85\u8fd0\u884c\u65f6\u590d\u73b0"},
				{From: "diagnose", To: "patch", Label: "\u6839\u56e0\u6210\u7acb"},
				{From: "patch", To: "verify", Label: "\u5019\u9009\u4fee\u590d"},
				{From: "verify", To: "loop_control", Label: "\u9a8c\u8bc1\u7ed3\u679c"},
				{From: "loop_control", To: "capsule", Label: "\u7ee7\u7eed\u4e0b\u4e00\u8f6e"},
				{From: "capsule", To: "diagnose", Label: "\u56de\u5230\u8bca\u65ad"},
				{From: "loop_control", To: "exit_gate", Label: "\u9000\u51fa"},
				{From: "exit_gate", To: "submit", Label: "\u63d0\u4ea4"},
			},
		}
	}

	nodes := []WorkflowNode{
		{ID: "trigger", Type: "input", Category: "event", Label: spec.trigger, Agent: "-", Detail: "Workflow skill " + spec.trigger + " receives the request and forwards the rest as workflow input.", X: 48, Y: 210},
		{ID: "route", Type: "condition", Category: "condition", Label: "workflow skill", Agent: "sisyphus", Detail: "The wf-* skill points to this workflow file as the source of truth.", X: 300, Y: 210},
		{ID: "owner", Type: "agent", Category: "action", Label: spec.owner, Agent: spec.owner, Detail: spec.summary, X: 560, Y: 210},
		{ID: "skills", Type: "transform", Category: "data", Label: "load skills", Agent: "skill resolver", Detail: spec.content, X: 820, Y: 210},
		{ID: "verify", Type: "human_approval", Category: "human", Label: "checkpoint", Agent: "owner", Detail: "Each phase reports progress; risky or ambiguous work waits for confirmation.", X: 1080, Y: 210},
		{ID: "output", Type: "output", Category: "data", Label: "deliver", Agent: spec.owner, Detail: "Return result, evidence, and next action according to the workflow section.", X: 1340, Y: 210},
	}
	edges := []WorkflowEdge{
		{From: "trigger", To: "route", Label: "command"},
		{From: "route", To: "owner", Label: "matched"},
		{From: "owner", To: "skills", Label: "context"},
		{From: "skills", To: "verify", Label: "steps"},
		{From: "verify", To: "output", Label: "approved"},
	}
	if spec.id == "code-review" {
		nodes = append(nodes,
			WorkflowNode{ID: "logic", Type: "agent", Category: "action", Label: "reviewer-logic", Agent: "reviewer-logic", Detail: "Check control flow, state, transaction, nil, and boundary risks.", X: 820, Y: 70},
			WorkflowNode{ID: "perf", Type: "agent", Category: "action", Label: "reviewer-perf", Agent: "reviewer-perf", Detail: "Check hot paths, allocations, loops, locks, and goroutine risks.", X: 820, Y: 350},
			WorkflowNode{ID: "security", Type: "agent", Category: "action", Label: "reviewer-security", Agent: "reviewer-security", Detail: "Check permissions, input validation, leakage, replay, and economy risks.", X: 1080, Y: 350},
			WorkflowNode{ID: "join", Type: "join", Category: "data", Label: "merge findings", Agent: "sisyphus", Detail: "Deduplicate findings and sort by severity.", X: 1080, Y: 70},
		)
		edges = append(edges,
			WorkflowEdge{From: "owner", To: "logic", Label: "diff"},
			WorkflowEdge{From: "owner", To: "perf", Label: "diff"},
			WorkflowEdge{From: "owner", To: "security", Label: "diff"},
			WorkflowEdge{From: "logic", To: "join", Label: "findings"},
			WorkflowEdge{From: "perf", To: "join", Label: "findings"},
			WorkflowEdge{From: "security", To: "join", Label: "findings"},
			WorkflowEdge{From: "join", To: "verify", Label: "report"},
		)
	}
	return WorkflowGraph{
		ID:    spec.id,
		Name:  spec.name,
		Nodes: nodes,
		Edges: edges,
	}
}

func collectionKind(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "agents", "agent":
		return "agents", true
	case "rules", "rule":
		return "rules", true
	case "skills", "skill":
		return "skills", true
	default:
		return "", false
	}
}

func singularKind(kind string) (string, bool) {
	collection, ok := collectionKind(kind)
	if !ok {
		return "", false
	}
	return strings.TrimSuffix(collection, "s"), true
}

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	lastDash := false
	for _, r := range value {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlphaNum {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && builder.Len() > 0 {
			builder.WriteRune('-')
			lastDash = true
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		return "item"
	}
	return slug
}

func uniqueID(base string, existing map[string]bool) string {
	if base == "" {
		base = "item"
	}
	id := base
	for suffix := 2; existing[id]; suffix++ {
		id = fmt.Sprintf("%s-%d", base, suffix)
	}
	return id
}

func uniqueTemplateID(items []TemplateItem, base string) string {
	existing := make(map[string]bool, len(items))
	for _, item := range items {
		existing[item.ID] = true
	}
	return uniqueID(base, existing)
}

func baseName(path string) string {
	trimmed := strings.Trim(strings.TrimSpace(path), `\/`)
	if trimmed == "" {
		return ""
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '\\' || r == '/'
	})
	return parts[len(parts)-1]
}

func defaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func nowStamp() string {
	return time.Now().Format("2006-01-02 15:04")
}

func contentHash(seed string, version int) string {
	return fmt.Sprintf("sha256:%s-v%d", slugify(seed), version)
}

func cloneBootstrap(data BootstrapData) BootstrapData {
	return BootstrapData{
		TemplateLibrary: TemplateLibrary{
			Agents:    cloneTemplateItems(data.TemplateLibrary.Agents),
			Rules:     cloneTemplateItems(data.TemplateLibrary.Rules),
			Skills:    cloneTemplateItems(data.TemplateLibrary.Skills),
			Workflows: cloneTemplateItems(data.TemplateLibrary.Workflows),
		},
		Projects:          cloneProjects(data.Projects),
		ProjectGroups:     cloneProjectGroups(data.ProjectGroups),
		ProjectConfigSets: cloneProjectConfigSets(data.ProjectConfigSets),
	}
}

func publicBootstrap(data BootstrapData) BootstrapData {
	data.TemplateLibrary.Skills = publicSkillTemplates(data.TemplateLibrary.Skills)
	for projectID, copies := range data.ProjectConfigSets {
		data.ProjectConfigSets[projectID] = publicProjectCopies(copies)
	}
	for index := range data.Projects {
		if copies, ok := data.ProjectConfigSets[data.Projects[index].ID]; ok {
			data.Projects[index].ConfigSummary = summarizeProjectCopies(copies)
		}
	}
	return data
}

func publicSkillTemplates(items []TemplateItem) []TemplateItem {
	filtered := make([]TemplateItem, 0, len(items))
	for _, item := range items {
		if isWorkflowSkillTemplate(item) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func publicProjectCopies(copies []ProjectCopy) []ProjectCopy {
	filtered := make([]ProjectCopy, 0, len(copies))
	for _, copy := range copies {
		if copy.Kind == "workflow" {
			continue
		}
		if copy.Kind == "skill" && strings.HasPrefix(copy.Name, "wf-") {
			continue
		}
		if copy.Kind == "skill" && copy.Origin != nil && strings.HasPrefix(copy.Origin.TemplateID, "wf-") {
			continue
		}
		filtered = append(filtered, copy)
	}
	return filtered
}

func cloneProjects(projects []Project) []Project {
	cloned := make([]Project, len(projects))
	copy(cloned, projects)
	return cloned
}

func cloneProjectGroups(groups []ProjectGroup) []ProjectGroup {
	cloned := make([]ProjectGroup, len(groups))
	for index, group := range groups {
		cloned[index] = group
		cloned[index].ProjectIDs = append([]string(nil), group.ProjectIDs...)
	}
	return cloned
}

func cloneProjectConfigSets(configSets map[string][]ProjectCopy) map[string][]ProjectCopy {
	cloned := make(map[string][]ProjectCopy, len(configSets))
	for projectID, copies := range configSets {
		cloned[projectID] = cloneProjectCopies(copies)
	}
	return cloned
}

func cloneProjectCopies(copies []ProjectCopy) []ProjectCopy {
	cloned := make([]ProjectCopy, len(copies))
	for index, copy := range copies {
		cloned[index] = cloneProjectCopy(copy)
	}
	return cloned
}

func cloneProjectCopy(copy ProjectCopy) ProjectCopy {
	if copy.Origin != nil {
		origin := *copy.Origin
		copy.Origin = &origin
	}
	copy.SourcePaths = append([]string(nil), copy.SourcePaths...)
	copy.Projections = append([]ProjectCopyProjection(nil), copy.Projections...)
	copy.Issues = append([]ProjectCopyIssue(nil), copy.Issues...)
	return copy
}

func cloneTemplateItems(items []TemplateItem) []TemplateItem {
	cloned := make([]TemplateItem, len(items))
	for index, item := range items {
		cloned[index] = cloneTemplateItem(item)
	}
	return cloned
}

func cloneTemplateItem(item TemplateItem) TemplateItem {
	item.Files = append([]string(nil), item.Files...)
	item.ApplicableAgents = append([]string(nil), item.ApplicableAgents...)
	item.RelatedRules = append([]string(nil), item.RelatedRules...)
	item.RelatedSkills = append([]string(nil), item.RelatedSkills...)
	item.Tools = append([]string(nil), item.Tools...)
	item.MCP = append([]string(nil), item.MCP...)
	item.SourcePaths = append([]string(nil), item.SourcePaths...)
	return item
}

func cloneWorkflowSummaries(workflows []WorkflowSummary) []WorkflowSummary {
	cloned := make([]WorkflowSummary, len(workflows))
	for index, workflow := range workflows {
		cloned[index] = workflow
		cloned[index].Tags = append([]string(nil), workflow.Tags...)
	}
	return cloned
}

func cloneWorkflowGraph(graph WorkflowGraph) WorkflowGraph {
	graph.Nodes = append([]WorkflowNode(nil), graph.Nodes...)
	graph.Edges = append([]WorkflowEdge(nil), graph.Edges...)
	return graph
}

func cloneWorkflowGraphMap(graphs map[string]WorkflowGraph) map[string]WorkflowGraph {
	cloned := make(map[string]WorkflowGraph, len(graphs))
	for id, graph := range graphs {
		cloned[id] = cloneWorkflowGraph(graph)
	}
	return cloned
}
