package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/codexrouter"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/migration"
	"nexus-agents/internal/projectjobs"
	"nexus-agents/internal/retrieval"
	webui "nexus-agents/web"
)

type healthResponse struct {
	Service string `json:"service"`
	Status  string `json:"status"`
}

type localDirectoryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type localDirectoriesResponse struct {
	Path      string                `json:"path"`
	Parent    string                `json:"parent,omitempty"`
	Roots     []localDirectoryEntry `json:"roots"`
	Shortcuts []localDirectoryEntry `json:"shortcuts"`
	Entries   []localDirectoryEntry `json:"entries"`
}

type localDirectoryPickerResponse struct {
	Path     string `json:"path"`
	Selected bool   `json:"selected"`
}

type LocalDirectoryPicker interface {
	PickDirectory() (path string, selected bool, err error)
}

type LocalDirectoryPickerFunc func() (path string, selected bool, err error)

func (f LocalDirectoryPickerFunc) PickDirectory() (string, bool, error) {
	return f()
}

type templateInitializationApplyInput struct {
	PlanID string `json:"planId"`
}

type templateInitializationPlan struct {
	Input     catalog.TemplateInitializationInput
	ExpiresAt time.Time
}

type projectTemplateSyncPlan struct {
	Plan      catalog.ProjectTemplateSyncPlan
	ExpiresAt time.Time
}

type projectTemplateSyncApplyInput struct {
	PlanID string   `json:"planId"`
	Paths  []string `json:"paths,omitempty"`
}

type projectTemplateReverseSyncPlan struct {
	Plan      catalog.ProjectTemplateReverseSyncPlan
	ExpiresAt time.Time
}

type projectTemplateReverseSyncApplyInput struct {
	PlanID string `json:"planId"`
}

type Server struct {
	store                           *catalog.Store
	infrastructure                  *catalog.InfrastructureService
	infraAgent                      infrastructureAgentAPI
	userSkills                      *catalog.UserSkillService
	codexRouter                     *codexrouter.Service
	localDirectoryPicker            LocalDirectoryPicker
	knowledgeSync                   *knowledgesync.Service
	migrator                        *migration.Migrator
	mux                             *http.ServeMux
	webFS                           fs.FS
	webFileServer                   http.Handler
	templatePlansMu                 sync.Mutex
	templatePlans                   map[string]templateInitializationPlan
	projectTemplateSyncPlans        map[string]projectTemplateSyncPlan
	projectTemplateReverseSyncPlans map[string]projectTemplateReverseSyncPlan
}

func NewServer() http.Handler {
	return NewServerWithStore(catalog.NewStore())
}

func NewServerWithStore(store *catalog.Store) http.Handler {
	return newServer(store, catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}), codexrouter.NewService(codexrouter.DefaultConfig()))
}

func NewServerWithInfrastructureService(infrastructure *catalog.InfrastructureService) http.Handler {
	return newServer(catalog.NewStore(), infrastructure, codexrouter.NewService(codexrouter.DefaultConfig()))
}

func NewServerWithCodexRouter(router *codexrouter.Service) http.Handler {
	return newServer(catalog.NewStore(), catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}), router)
}

func NewServerWithLocalDirectoryPicker(picker LocalDirectoryPicker) http.Handler {
	return newServerWithOptions(catalog.NewStore(), catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}), codexrouter.NewService(codexrouter.DefaultConfig()), picker)
}

func newServer(store *catalog.Store, infrastructure *catalog.InfrastructureService, router *codexrouter.Service) http.Handler {
	return newServerWithOptions(store, infrastructure, router, defaultLocalDirectoryPicker{})
}

func newServerWithOptions(store *catalog.Store, infrastructure *catalog.InfrastructureService, router *codexrouter.Service, picker LocalDirectoryPicker) http.Handler {
	return newServerWithKnowledgeSyncOptions(store, infrastructure, router, picker, nil)
}

func newServerWithKnowledgeSyncOptions(store *catalog.Store, infrastructure *catalog.InfrastructureService, router *codexrouter.Service, picker LocalDirectoryPicker, knowledgeSync *knowledgesync.Service) http.Handler {
	return newServerWithStack(store, infrastructure, router, picker, knowledgeSync, nil)
}

func NewServerWithUserSkillService(userSkills *catalog.UserSkillService) http.Handler {
	return newServerWithStack(catalog.NewStore(), nil, nil, nil, nil, userSkills)
}

func newServerWithStack(store *catalog.Store, infrastructure *catalog.InfrastructureService, router *codexrouter.Service, picker LocalDirectoryPicker, knowledgeSync *knowledgesync.Service, userSkills *catalog.UserSkillService) http.Handler {
	if infrastructure == nil {
		infrastructure = catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{})
	}
	if userSkills == nil {
		userSkills = catalog.NewUserSkillService(catalog.UserSkillServiceOptions{})
	}
	if router == nil {
		router = codexrouter.NewService(codexrouter.DefaultConfig())
	}
	if picker == nil {
		picker = defaultLocalDirectoryPicker{}
	}
	if knowledgeSync == nil {
		knowledgeSync = knowledgesync.NewService(knowledgesync.ServiceOptions{})
	}
	webFS := webui.Dist()
	server := &Server{
		store:                           store,
		infrastructure:                  infrastructure,
		infraAgent:                      newInfrastructureAgentManager(infrastructure),
		userSkills:                      userSkills,
		codexRouter:                     router,
		localDirectoryPicker:            picker,
		knowledgeSync:                   knowledgeSync,
		mux:                             http.NewServeMux(),
		webFS:                           webFS,
		webFileServer:                   http.FileServer(http.FS(webFS)),
		templatePlans:                   map[string]templateInitializationPlan{},
		projectTemplateSyncPlans:        map[string]projectTemplateSyncPlan{},
		projectTemplateReverseSyncPlans: map[string]projectTemplateReverseSyncPlan{},
	}
	server.routes()
	return server
}

func NewServerWithStoreAndKnowledgeSync(store *catalog.Store, knowledgeSync *knowledgesync.Service) http.Handler {
	return NewServerWithStoreKnowledgeSyncAndCodexRouter(store, knowledgeSync, nil)
}

func NewServerWithStoreKnowledgeSyncAndCodexRouter(store *catalog.Store, knowledgeSync *knowledgesync.Service, router *codexrouter.Service) http.Handler {
	if router == nil {
		router = codexrouter.NewService(codexrouter.DefaultConfig())
	}
	return newServerWithKnowledgeSyncOptions(
		store,
		catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{}),
		router,
		defaultLocalDirectoryPicker{},
		knowledgeSync,
	)
}

type ProjectJobHooks struct {
	RegisterJobs func(projectID, root string)
	StartMapJob  func(ctx context.Context, projectID, root string) (string, error)
	History      *projectjobs.History
}

func NewServerWithProjectJobs(store *catalog.Store, knowledgeSync *knowledgesync.Service, router *codexrouter.Service, hooks ProjectJobHooks) http.Handler {
	handler := NewServerWithStoreKnowledgeSyncAndCodexRouter(store, knowledgeSync, router)
	server, ok := handler.(*Server)
	if !ok {
		return handler
	}
	server.migrator = migration.NewMigrator(migration.MigratorOptions{
		Runner:       migration.ExecRunner{},
		StateDir:     migrationStateDir(),
		RegisterJobs: hooks.RegisterJobs,
		StartMapJob:  hooks.StartMapJob,
		History:      hooks.History,
	})
	return server
}

func migrationStateDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(".nexus", "migration")
	}
	return filepath.Join(home, ".nexus", "migration")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/bootstrap", s.handleBootstrap)
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("/api/infrastructure/catalog", s.handleInfrastructureCatalog)
	s.mux.HandleFunc("/api/infrastructure", s.handleInfrastructure)
	s.mux.HandleFunc("/api/infrastructure/", s.handleInfrastructurePath)
	s.mux.HandleFunc("/api/user-skills", s.handleUserSkills)
	s.mux.HandleFunc("/api/user-skills/", s.handleUserSkillPath)
	s.mux.HandleFunc("/api/local-directories", s.handleLocalDirectories)
	s.mux.HandleFunc("/api/local-directory-picker", s.handleLocalDirectoryPicker)
	s.mux.HandleFunc("/api/debug/codex-model-probe", s.handleCodexModelProbe)
	s.mux.HandleFunc("/api/model-routes/resolve", s.handleModelRouteResolve)
	s.mux.HandleFunc("/api/model-routes", s.handleModelRoutes)
	s.mux.HandleFunc("/api/project-groups", s.handleProjectGroups)
	s.mux.HandleFunc("/api/project-groups/", s.handleProjectGroupPath)
	s.mux.HandleFunc("/api/projects", s.handleProjects)
	s.mux.HandleFunc("/api/projects/", s.handleProjectPath)
	s.mux.HandleFunc("/api/templates/", s.handleTemplates)
	s.mux.Handle("/proxy/codex/", s.codexRouter)
	s.mux.Handle("/proxy/codex", s.codexRouter)
	s.mux.HandleFunc("/api", s.handleAPINotFound)
	s.mux.HandleFunc("/api/", s.handleAPINotFound)
	s.mux.HandleFunc("/", s.handleWebUI)
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet, http.MethodHead) {
		return
	}

	filePath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if filePath == "" || filePath == "." {
		filePath = "index.html"
	}
	if webFileExists(s.webFS, filePath) {
		s.webFileServer.ServeHTTP(w, r)
		return
	}

	index, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.Error(w, "web ui is not available", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.store.Bootstrap())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{
		Service: "nexus-agents",
		Status:  "ok",
	})
}

func (s *Server) handleInfrastructure(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.infrastructure.Items())
}

func (s *Server) handleInfrastructureCatalog(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.infrastructure.Catalog())
}

func (s *Server) handleInfrastructurePath(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/infrastructure/"), "/"), "/")
	if s.handleInfrastructureExtension(w, r, parts) {
		return
	}
	if len(parts) != 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if !allowMethods(w, r, http.MethodPost) {
		return
	}

	var (
		item catalog.InfrastructureItem
		ok   bool
		err  error
	)
	switch parts[1] {
	case "check":
		item, ok, err = s.infrastructure.Check(parts[0])
	case "install":
		item, ok, err = s.infrastructure.Install(parts[0])
	case "update":
		item, ok, err = s.infrastructure.Update(parts[0])
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUserSkills(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	items, err := s.userSkills.Items()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUserSkillPath(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/user-skills/"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if !allowMethods(w, r, http.MethodPost) {
		return
	}

	var (
		item catalog.UserSkillItem
		ok   bool
		err  error
	)
	switch parts[1] {
	case "install":
		item, ok, err = s.userSkills.Install(parts[0])
	case "uninstall":
		item, ok, err = s.userSkills.Uninstall(parts[0])
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleLocalDirectories(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}

	dirPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if dirPath == "" {
		roots := directoryChooserRoots()
		writeJSON(w, http.StatusOK, localDirectoriesResponse{
			Path:      "",
			Parent:    "",
			Roots:     roots,
			Shortcuts: directoryChooserShortcuts(),
			Entries:   roots,
		})
		return
	}
	absPath, err := filepath.Abs(dirPath)
	if err != nil {
		http.Error(w, "invalid directory path", http.StatusBadRequest)
		return
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		http.Error(w, "directory path is not accessible", http.StatusBadRequest)
		return
	}
	if !stat.IsDir() {
		http.Error(w, "path is not a directory", http.StatusBadRequest)
		return
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		http.Error(w, "directory path is not readable", http.StatusBadRequest)
		return
	}

	directories := make([]localDirectoryEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		entryPath := filepath.Join(absPath, entry.Name())
		if stat, err := os.Stat(entryPath); err != nil || !stat.IsDir() {
			continue
		}
		directories = append(directories, localDirectoryEntry{
			Name: entry.Name(),
			Path: entryPath,
		})
	}
	sort.Slice(directories, func(left, right int) bool {
		return strings.ToLower(directories[left].Name) < strings.ToLower(directories[right].Name)
	})

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}
	writeJSON(w, http.StatusOK, localDirectoriesResponse{
		Path:      absPath,
		Parent:    parent,
		Roots:     directoryChooserRoots(),
		Shortcuts: directoryChooserShortcuts(),
		Entries:   directories,
	})
}

func directoryChooserRoots() []localDirectoryEntry {
	roots := make([]localDirectoryEntry, 0, 26)
	for drive := 'A'; drive <= 'Z'; drive++ {
		path := fmt.Sprintf("%c:\\", drive)
		if stat, err := os.Stat(path); err == nil && stat.IsDir() {
			roots = append(roots, localDirectoryEntry{
				Name: fmt.Sprintf("%c:", drive),
				Path: path,
			})
		}
	}
	if len(roots) == 0 {
		roots = append(roots, localDirectoryEntry{Name: "/", Path: string(os.PathSeparator)})
	}
	return roots
}

func directoryChooserShortcuts() []localDirectoryEntry {
	seen := map[string]bool{}
	shortcuts := []localDirectoryEntry{}
	add := func(name string, path string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			return
		}
		stat, err := os.Stat(absPath)
		if err != nil || !stat.IsDir() {
			return
		}
		key := strings.ToLower(absPath)
		if seen[key] {
			return
		}
		seen[key] = true
		shortcuts = append(shortcuts, localDirectoryEntry{Name: name, Path: absPath})
	}

	if home, err := os.UserHomeDir(); err == nil {
		add("Home", home)
		add("Desktop", filepath.Join(home, "Desktop"))
		add("Documents", filepath.Join(home, "Documents"))
		add("Downloads", filepath.Join(home, "Downloads"))
	}
	if wd, err := os.Getwd(); err == nil {
		add("Current workspace", wd)
	}
	return shortcuts
}

func (s *Server) handleLocalDirectoryPicker(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	selectedPath, selected, err := s.localDirectoryPicker.PickDirectory()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if !selected {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	absPath, err := filepath.Abs(selectedPath)
	if err != nil {
		http.Error(w, "invalid selected directory path", http.StatusBadRequest)
		return
	}
	stat, err := os.Stat(absPath)
	if err != nil || !stat.IsDir() {
		http.Error(w, "selected path is not an accessible directory", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, localDirectoryPickerResponse{Path: absPath, Selected: true})
}

type defaultLocalDirectoryPicker struct{}

const defaultLocalDirectoryPickerTimeout = 3 * time.Second

func (defaultLocalDirectoryPicker) PickDirectory() (string, bool, error) {
	if runtime.GOOS != "windows" {
		return "", false, fmt.Errorf("native folder picker is only available on Windows")
	}
	script := `
Add-Type -AssemblyName System.Windows.Forms
$dialog = New-Object System.Windows.Forms.FolderBrowserDialog
$dialog.Description = '选择项目目录'
$dialog.ShowNewFolderButton = $false
$result = $dialog.ShowDialog()
if ($result -eq [System.Windows.Forms.DialogResult]::OK) {
  [Console]::Out.Write($dialog.SelectedPath)
  exit 0
}
exit 2
`
	ctx, cancel := context.WithTimeout(context.Background(), defaultLocalDirectoryPickerTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-Command", script)
	output, err := command.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", false, fmt.Errorf("native folder picker timed out")
		}
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
			return "", false, nil
		}
		return "", false, fmt.Errorf("open native folder picker: %w", err)
	}
	path := strings.TrimSpace(string(output))
	if path == "" {
		return "", false, nil
	}
	return path, true, nil
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.store.Projects())
}

func (s *Server) handleProjectGroups(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.ProjectGroups())
	case http.MethodPost:
		var input catalog.ProjectGroupInput
		if !decodeLimitedRequest(w, r, &input, 64*1024) {
			return
		}
		group, err := s.store.CreateProjectGroup(input)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusCreated, group)
	default:
		methodNotAllowed(w, http.MethodGet, http.MethodPost)
	}
}

func (s *Server) handleProjectGroupPath(w http.ResponseWriter, r *http.Request) {
	groupID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/project-groups/"), "/")
	if groupID == "" || strings.Contains(groupID, "/") {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		group, ok := s.store.ProjectGroupByID(groupID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, group)
	case http.MethodPut:
		var input catalog.ProjectGroupInput
		if !decodeLimitedRequest(w, r, &input, 64*1024) {
			return
		}
		group, ok, err := s.store.UpdateProjectGroup(groupID, input)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, group)
	case http.MethodDelete:
		ok, err := s.store.DeleteProjectGroup(groupID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w, http.MethodGet, http.MethodPut, http.MethodDelete)
	}
}

func (s *Server) handleProjectPath(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/projects/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}

	if len(parts) == 1 && parts[0] == "import" {
		s.handleProjectImport(w, r)
		return
	}

	projectID := parts[0]
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			project, ok := s.store.ProjectByID(projectID)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, project)
		case http.MethodDelete:
			ok, err := s.store.DeleteProject(projectID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w, http.MethodGet, http.MethodDelete)
		}
		return
	}

	if len(parts) == 2 && parts[1] == "sync-preview" {
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		preview, ok := s.store.SyncPreview(projectID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, preview)
		return
	}

	if len(parts) == 2 && parts[1] == "groups" {
		switch r.Method {
		case http.MethodGet:
			groups, ok := s.store.ProjectGroupsForProject(projectID)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, groups)
		case http.MethodPut:
			var input catalog.ProjectGroupMembershipInput
			if !decodeLimitedRequest(w, r, &input, 64*1024) {
				return
			}
			groups, ok, err := s.store.SetProjectGroups(projectID, input.GroupIDs)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, groups)
		default:
			methodNotAllowed(w, http.MethodGet, http.MethodPut)
		}
		return
	}

	if len(parts) == 3 && parts[1] == "template-sync" && parts[2] == "preview" {
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		plan, ok, err := s.store.PreviewProjectTemplateSync(projectID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		planID, err := newTemplateInitializationPlanID()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		plan.PlanID = planID
		s.templatePlansMu.Lock()
		s.cleanupProjectTemplateSyncPlansLocked(time.Now())
		s.projectTemplateSyncPlans[planID] = projectTemplateSyncPlan{
			Plan:      plan,
			ExpiresAt: time.Now().Add(15 * time.Minute),
		}
		s.templatePlansMu.Unlock()
		writeJSON(w, http.StatusOK, plan.ProjectTemplateSyncPreview)
		return
	}
	if len(parts) == 3 && parts[1] == "template-sync" && parts[2] == "apply" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		var input projectTemplateSyncApplyInput
		if !decodeRequest(w, r, &input) {
			return
		}
		planID := strings.TrimSpace(input.PlanID)
		if planID == "" {
			http.Error(w, "template sync plan id is empty", http.StatusBadRequest)
			return
		}
		s.templatePlansMu.Lock()
		s.cleanupProjectTemplateSyncPlansLocked(time.Now())
		stored, ok := s.projectTemplateSyncPlans[planID]
		if ok && stored.Plan.ProjectID == projectID {
			delete(s.projectTemplateSyncPlans, planID)
		}
		s.templatePlansMu.Unlock()
		if !ok || stored.Plan.ProjectID != projectID {
			http.Error(w, "template sync plan is missing, expired, or belongs to another project", http.StatusBadRequest)
			return
		}
		result, ok, err := s.store.ApplyProjectTemplateSyncSelected(stored.Plan, input.Paths)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	if len(parts) == 3 && parts[1] == "template-sync" && parts[2] == "reverse-preview" {
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		plan, ok, err := s.store.PreviewProjectTemplateReverseSync(projectID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		planID, err := newProjectTemplateReverseSyncPlanID()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		plan.PlanID = planID
		s.templatePlansMu.Lock()
		s.cleanupProjectTemplateReverseSyncPlansLocked(time.Now())
		s.projectTemplateReverseSyncPlans[planID] = projectTemplateReverseSyncPlan{
			Plan:      plan,
			ExpiresAt: time.Now().Add(15 * time.Minute),
		}
		s.templatePlansMu.Unlock()
		writeJSON(w, http.StatusOK, plan.ProjectTemplateReverseSyncPreview)
		return
	}
	if len(parts) == 3 && parts[1] == "template-sync" && parts[2] == "reverse-apply" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		var input projectTemplateReverseSyncApplyInput
		if !decodeRequest(w, r, &input) {
			return
		}
		planID := strings.TrimSpace(input.PlanID)
		if planID == "" {
			http.Error(w, "reverse template sync plan id is empty", http.StatusBadRequest)
			return
		}
		s.templatePlansMu.Lock()
		s.cleanupProjectTemplateReverseSyncPlansLocked(time.Now())
		stored, ok := s.projectTemplateReverseSyncPlans[planID]
		if ok && stored.Plan.ProjectID == projectID {
			delete(s.projectTemplateReverseSyncPlans, planID)
		}
		s.templatePlansMu.Unlock()
		if !ok || stored.Plan.ProjectID != projectID {
			http.Error(w, "reverse template sync plan is missing, expired, or belongs to another project", http.StatusBadRequest)
			return
		}
		result, ok, err := s.store.ApplyProjectTemplateReverseSync(stored.Plan)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}

	if len(parts) == 2 && parts[1] == "template-sync" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		result, ok, err := s.store.SyncProjectTemplates(projectID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}

	if len(parts) == 2 && parts[1] == "rescan" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		project, copies, ok, err := s.store.RescanProject(projectID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, catalog.ProjectRescanResult{Project: project, Copies: copies})
		return
	}

	if len(parts) >= 2 && parts[1] == "migrate" {
		projectRoot, ok := s.projectLocalPath(projectID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if s.migrator == nil {
			http.Error(w, "migration is not configured", http.StatusServiceUnavailable)
			return
		}
		project, _ := s.store.ProjectByID(projectID)
		projectRef := migration.ProjectRef{ID: projectID, Root: projectRoot, ProjectType: project.ProjectType}
		if len(parts) == 3 && parts[2] == "preflight" {
			if !allowMethods(w, r, http.MethodGet) {
				return
			}
			report := s.migrator.Preflight(r.Context(), projectRef)
			writeJSON(w, http.StatusOK, report)
			return
		}
		if len(parts) == 2 {
			if !allowMethods(w, r, http.MethodPost) {
				return
			}
			result, err := s.migrator.Migrate(r.Context(), projectRef)
			if err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, migration.ErrMigrationRunning) || errors.Is(err, migration.ErrPreflightFailed) {
					status = http.StatusConflict
				}
				http.Error(w, err.Error(), status)
				return
			}
			writeJSON(w, http.StatusOK, result)
			return
		}
		http.NotFound(w, r)
		return
	}
	if len(parts) == 3 && parts[1] == "graphify" && parts[2] == "integration" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		projectRoot, ok := s.projectLocalPath(projectID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if s.migrator == nil {
			http.Error(w, "migration is not configured", http.StatusServiceUnavailable)
			return
		}
		steps, err := s.migrator.InstallIntegrationWithRollback(r.Context(), migration.ProjectRef{ID: projectID, Root: projectRoot})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, migration.MigrateResult{Steps: steps})
		return
	}

	if len(parts) >= 2 && parts[1] == "knowledge" {
		s.handleProjectKnowledgePath(w, r, projectID, parts[2:])
		return
	}

	if parts[1] != "config" {
		http.NotFound(w, r)
		return
	}

	if len(parts) == 2 {
		switch r.Method {
		case http.MethodGet:
			copies, ok := s.store.ProjectConfigSet(projectID, r.URL.Query().Get("kind"))
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, copies)
		case http.MethodPost:
			var input catalog.ProjectCopyCreateInput
			if !decodeLimitedRequest(w, r, &input, 1024*1024) {
				return
			}
			result, ok, err := s.store.CreateProjectCopy(projectID, input)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusCreated, result)
		default:
			methodNotAllowed(w, http.MethodGet, http.MethodPost)
		}
		return
	}

	if len(parts) == 3 && parts[2] == "from-template" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		var input catalog.ProjectTemplateInput
		if !decodeRequest(w, r, &input) {
			return
		}
		copy, ok, err := s.store.AddProjectCopyFromTemplate(projectID, input.Kind, input.TemplateID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusCreated, copy)
		return
	}

	if len(parts) == 3 && parts[2] == "batch-delete" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		var input catalog.ProjectCopyBatchDeleteInput
		if !decodeLimitedRequest(w, r, &input, 256*1024) {
			return
		}
		result, ok, err := s.store.BatchDeleteProjectCopies(projectID, input.CopyIDs)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}

	if len(parts) == 3 {
		copyID := parts[2]
		switch r.Method {
		case http.MethodPut:
			var input catalog.ProjectCopyUpdateInput
			if !decodeLimitedRequest(w, r, &input, 2*1024*1024) {
				return
			}
			result, ok, err := s.store.UpdateProjectCopy(projectID, copyID, input)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, result)
		case http.MethodDelete:
			result, ok, err := s.store.DeleteProjectCopy(projectID, copyID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, result)
		default:
			methodNotAllowed(w, http.MethodPut, http.MethodDelete)
		}
		return
	}

	if len(parts) == 4 {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		copyID := parts[2]
		action := parts[3]
		switch action {
		case "sync":
			copy, ok, err := s.store.SyncProjectCopy(projectID, copyID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, copy)
		case "detach":
			copy, ok := s.store.DetachProjectCopy(projectID, copyID)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, copy)
		case "adopt":
			result, ok, err := s.store.AdoptProjectCopy(projectID, copyID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, result)
		case "align-projections":
			result, ok, err := s.store.AlignProjectCopyProjections(projectID, copyID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, result)
		case "promote":
			var input catalog.ProjectCopyPromoteInput
			if !decodeOptionalLimitedRequest(w, r, &input, 256*1024) {
				return
			}
			result, ok, err := s.store.PromoteProjectCopyToTemplate(projectID, copyID, input)
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusCreated, result)
		default:
			http.NotFound(w, r)
		}
		return
	}

	http.NotFound(w, r)
}

func (s *Server) handleProjectKnowledgePath(w http.ResponseWriter, r *http.Request, projectID string, parts []string) {
	projectRoot, ok := s.projectLocalPath(projectID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if len(parts) >= 2 && parts[0] == "map" {
		switch parts[1] {
		case "replace-preview":
			if !allowMethods(w, r, http.MethodGet) {
				return
			}
			preview, err := s.knowledgeSync.ReplacePreview(r.Context(), knowledgesync.ProjectRequest{ProjectID: projectID, ProjectRoot: projectRoot})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, preview)
		case "regenerate":
			if !allowMethods(w, r, http.MethodPost) {
				return
			}
			ref, err := s.knowledgeSync.RegenerateMap(r.Context(), knowledgesync.ProjectRequest{ProjectID: projectID, ProjectRoot: projectRoot})
			if err != nil {
				if errors.Is(err, knowledgesync.ErrRegenerateConflict) || errors.Is(err, knowledgesync.ErrRegenerateRunning) {
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusAccepted, ref)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if len(parts) != 1 {
		http.NotFound(w, r)
		return
	}
	switch parts[0] {
	case "global-relations":
		s.handleGlobalKnowledgeRelations(w, r, projectID)
	case "status":
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		writeJSON(w, http.StatusOK, s.knowledgeSync.KnowledgeStatus(r.Context(), knowledgesync.ProjectRequest{ProjectID: projectID, ProjectRoot: projectRoot}))
	case "retrieve":
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		maxTokens, _ := strconv.Atoi(r.URL.Query().Get("maxTokens"))
		result, err := s.findProjectKnowledge(
			r.Context(),
			projectID,
			r.URL.Query().Get("q"),
			r.URL.Query().Get("mode"),
			limit,
			maxTokens,
		)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		http.NotFound(w, r)
	}
}
func (s *Server) findProjectKnowledge(
	ctx context.Context,
	projectID string,
	query string,
	mode string,
	limit int,
	maxTokens int,
) (retrieval.RetrievalResult, error) {
	project, ok := s.store.ProjectByID(projectID)
	if !ok {
		return retrieval.RetrievalResult{}, fmt.Errorf("project %s not found", projectID)
	}
	requests := projectKnowledgeRequests([]catalog.Project{project})
	if len(requests) == 0 {
		return retrieval.RetrievalResult{}, fmt.Errorf("project %s has no searchable local path", projectID)
	}
	if maxTokens <= 0 {
		maxTokens = retrieval.DefaultRetrieveMaxTokens
	}
	first, err := s.knowledgeSync.FindKnowledge(
		ctx,
		requests[0],
		requests,
		query,
		knowledgesync.FindOptions{
			Mode: mode, Limit: limit, MaxTokens: maxTokens,
			Scope: "project", Reason: "current",
		},
	)
	if err != nil {
		return retrieval.RetrievalResult{}, err
	}

	peers, groupExists := s.projectGroupPeers(projectID)
	expansion, reason := knowledgeExpansion(first, query, peers, groupExists)
	if len(expansion) == 0 {
		if first.Diagnostics.ZeroHit {
			reason := "未配置项目组，无法扩展"
			if groupExists {
				reason = "项目组内没有其他成员，无法扩展"
			}
			first.Diagnostics.NotSearched = append(first.Diagnostics.NotSearched, retrieval.NotSearchedProject{Reason: reason})
		}
		return first, nil
	}

	scoped := append([]catalog.Project{project}, expansion...)
	perProjectTokens := maxTokens / len(scoped)
	if perProjectTokens < 1 {
		perProjectTokens = 1
	}
	results := make([]retrieval.RetrievalResult, 0, len(scoped))
	notSearched := make([]retrieval.NotSearchedProject, 0)
	for index, project := range scoped {
		if index == 0 {
			// The current project was already searched above; reuse that result instead of querying again.
			results = append(results, first)
			continue
		}
		request, ok := projectKnowledgeRequest(project)
		if !ok {
			notSearched = append(notSearched, retrieval.NotSearchedProject{ProjectID: project.ID, Reason: "project has no searchable local path"})
			continue
		}
		projectContext, cancel := context.WithTimeout(ctx, 10*time.Second)
		result, findErr := s.knowledgeSync.FindKnowledge(
			projectContext,
			request,
			nil,
			query,
			knowledgesync.FindOptions{
				Mode: mode, Limit: limit, MaxTokens: perProjectTokens,
				Scope: "project", Reason: reason,
			},
		)
		cancel()
		if findErr != nil {
			notSearched = append(notSearched, retrieval.NotSearchedProject{ProjectID: project.ID, Reason: findErr.Error()})
			continue
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		return first, nil
	}
	return mergeScopedKnowledgeResults(results, notSearched, maxTokens), nil
}

func projectKnowledgeRequests(projects []catalog.Project) []knowledgesync.ProjectRequest {
	requests := make([]knowledgesync.ProjectRequest, 0, len(projects))
	for _, project := range projects {
		if request, ok := projectKnowledgeRequest(project); ok {
			requests = append(requests, request)
		}
	}
	return requests
}

func projectKnowledgeRequest(project catalog.Project) (knowledgesync.ProjectRequest, bool) {
	root := strings.TrimSpace(project.LocalPath)
	if root == "" {
		root = strings.TrimSpace(project.Path)
	}
	if root == "" {
		return knowledgesync.ProjectRequest{}, false
	}
	return knowledgesync.ProjectRequest{ProjectID: project.ID, ProjectRoot: root}, true
}

func (s *Server) projectGroupPeers(projectID string) ([]catalog.Project, bool) {
	groups, exists := s.store.ProjectGroupsForProject(projectID)
	if !exists || len(groups) == 0 {
		return nil, false
	}
	seen := map[string]bool{projectID: true}
	peers := make([]catalog.Project, 0)
	for _, group := range groups {
		members, found := s.store.ProjectsForGroup(group.ID)
		if !found {
			continue
		}
		for _, member := range members {
			if seen[member.ID] {
				continue
			}
			seen[member.ID] = true
			peers = append(peers, member)
		}
	}
	return peers, true
}

func knowledgeExpansion(first retrieval.RetrievalResult, query string, peers []catalog.Project, groupExists bool) ([]catalog.Project, string) {
	if len(peers) == 0 {
		return nil, ""
	}
	var named []catalog.Project
	for _, peer := range peers {
		if queryReferencesProject(query, peer) {
			named = append(named, peer)
		}
	}
	if len(named) > 0 {
		return named, "named"
	}
	if groupExists && first.Diagnostics.ZeroHit {
		return peers, "group-expanded"
	}
	return nil, ""
}

func queryReferencesProject(query string, project catalog.Project) bool {
	lowerQuery := strings.ToLower(query)
	if id := strings.ToLower(strings.TrimSpace(project.ID)); id != "" && containsWordToken(lowerQuery, id) {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(project.Name))
	if len([]rune(name)) < 2 {
		return false
	}
	if isASCII(name) {
		return containsWordToken(lowerQuery, name)
	}
	// Names with non-ASCII characters (for example Chinese) have no word boundaries; match as substring.
	return strings.Contains(lowerQuery, name)
}

func isASCII(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] >= 0x80 {
			return false
		}
	}
	return true
}

func containsWordToken(text, token string) bool {
	for offset := 0; offset <= len(text)-len(token); {
		index := strings.Index(text[offset:], token)
		if index < 0 {
			return false
		}
		index += offset
		end := index + len(token)
		beforeOK := index == 0 || !isTokenByte(text[index-1])
		afterOK := end >= len(text) || !isTokenByte(text[end])
		if beforeOK && afterOK {
			return true
		}
		offset = index + 1
	}
	return false
}

func isTokenByte(value byte) bool {
	return value == '_' || (value >= '0' && value <= '9') || (value >= 'a' && value <= 'z')
}

func mergeScopedKnowledgeResults(results []retrieval.RetrievalResult, notSearched []retrieval.NotSearchedProject, maxTokens int) retrieval.RetrievalResult {
	merged := results[0]
	merged.Scope = "group"
	merged.Engine = "source-index"
	merged.Degraded = false
	merged.FallbackReason = ""
	merged.ProjectIDs = nil
	merged.Sources = nil
	merged.Required = nil
	merged.Optional = nil
	merged.Related = nil
	merged.Omitted = nil
	merged.MissingFiles = nil
	merged.RoutingDocuments = nil

	diagnostics := retrieval.RetrievalDiagnostics{
		Searched:    make([]retrieval.DiagnosedProject, 0),
		NotSearched: append([]retrieval.NotSearchedProject{}, notSearched...),
		Complete:    true,
	}
	var blocks []string
	usedTokens := 0
	rawHits, knowledgeHits := 0, 0
	for _, result := range results {
		projectID := ""
		if len(result.ProjectIDs) > 0 {
			projectID = result.ProjectIDs[0]
		}
		blocks = append(blocks, "## 项目 `"+projectID+"`\n\n"+strings.TrimSpace(result.LoadedKnowledgeMarkdown))
		merged.ProjectIDs = append(merged.ProjectIDs, projectID)
		merged.Sources = append(merged.Sources, result.Sources...)
		merged.Required = append(merged.Required, result.Required...)
		merged.Optional = append(merged.Optional, result.Optional...)
		merged.Related = append(merged.Related, result.Related...)
		merged.Omitted = append(merged.Omitted, result.Omitted...)
		merged.MissingFiles = append(merged.MissingFiles, result.MissingFiles...)
		merged.RoutingDocuments = append(merged.RoutingDocuments, result.RoutingDocuments...)
		usedTokens += result.TokenBudget.UsedTokens
		if result.Engine == "source-index" {
			merged.Engine = "source-index"
		}
		if result.Degraded {
			merged.Degraded = true
		}
		if result.FallbackReason != "" && merged.FallbackReason == "" {
			merged.FallbackReason = result.FallbackReason
		}
		for _, searched := range result.Diagnostics.Searched {
			diagnostics.Searched = append(diagnostics.Searched, searched)
			rawHits += searched.Hits.Raw
			knowledgeHits += searched.Hits.Knowledge
			if searched.KnowledgeBase.Degraded {
				diagnostics.Degraded = true
			}
			if searched.RawIndex.State != "ready" {
				diagnostics.Complete = false
			}
		}
		diagnostics.NotSearched = append(diagnostics.NotSearched, result.Diagnostics.NotSearched...)
	}
	diagnostics.ZeroHit = diagnostics.Complete && rawHits == 0 && knowledgeHits == 0
	merged.Diagnostics = diagnostics
	merged.LoadedKnowledgeMarkdown = strings.Join(blocks, "\n\n")
	merged.TokenBudget = retrieval.TokenBudget{MaxTokens: maxTokens, UsedTokens: usedTokens}
	if merged.TokenBudget.UsedTokens > maxTokens {
		merged.TokenBudget.UsedTokens = maxTokens
	}
	if merged.Reason == "" {
		merged.Reason = "Project group retrieval was expanded from the current project."
	}
	return merged
}

func (s *Server) projectLocalPath(projectID string) (string, bool) {
	project, ok := s.store.ProjectByID(projectID)
	if !ok {
		return "", false
	}
	localPath := strings.TrimSpace(project.LocalPath)
	if localPath == "" {
		localPath = strings.TrimSpace(project.Path)
	}
	return localPath, localPath != ""
}

func (s *Server) handleProjectImport(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	var input catalog.ProjectInput
	if !decodeRequest(w, r, &input) {
		return
	}
	project, err := s.store.ImportProject(input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusCreated, project)
}

func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/templates/"), "/")
	if path == "initialize/preview" {
		s.handleTemplateInitializationPreview(w, r)
		return
	}
	if path == "initialize/apply" {
		s.handleTemplateInitializationApply(w, r)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	kind := parts[0]

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			items, ok := s.store.Templates(kind)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, items)
		case http.MethodPost:
			var input catalog.TemplateInput
			if !decodeRequest(w, r, &input) {
				return
			}
			item, ok := s.store.CreateTemplate(kind, input)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusCreated, item)
		default:
			methodNotAllowed(w, http.MethodGet, http.MethodPost)
		}
		return
	}

	if len(parts) == 2 {
		templateID := parts[1]
		switch r.Method {
		case http.MethodPut:
			var input catalog.TemplateInput
			if !decodeRequest(w, r, &input) {
				return
			}
			item, ok := s.store.UpdateTemplate(kind, templateID, input)
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, item)
		case http.MethodDelete:
			if !s.store.DeleteTemplate(kind, templateID) {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w, http.MethodPut, http.MethodDelete)
		}
		return
	}

	if len(parts) == 3 && parts[2] == "push" {
		if !allowMethods(w, r, http.MethodPost) {
			return
		}
		var input catalog.TemplateFleetPushInput
		if !decodeLimitedRequest(w, r, &input, 256*1024) {
			return
		}
		result, ok, err := s.store.PushTemplateToProjects(kind, parts[1], input.ProjectIDs)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}

	http.NotFound(w, r)
}

func (s *Server) handleTemplateInitializationPreview(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	var input catalog.TemplateInitializationInput
	if !decodeRequest(w, r, &input) {
		return
	}
	preview, err := catalog.PreviewTemplateInitialization(input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	planID, err := newTemplateInitializationPlanID()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	preview.PlanID = planID
	s.templatePlansMu.Lock()
	s.cleanupTemplateInitializationPlansLocked(time.Now())
	s.templatePlans[planID] = templateInitializationPlan{
		Input:     catalog.TemplateInitializationInput{TargetPath: preview.TargetPath, ProjectType: preview.ProjectType},
		ExpiresAt: time.Now().Add(15 * time.Minute),
	}
	s.templatePlansMu.Unlock()
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleTemplateInitializationApply(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	var input templateInitializationApplyInput
	if !decodeRequest(w, r, &input) {
		return
	}
	planID := strings.TrimSpace(input.PlanID)
	if planID == "" {
		http.Error(w, "initialization plan id is empty", http.StatusBadRequest)
		return
	}
	s.templatePlansMu.Lock()
	s.cleanupTemplateInitializationPlansLocked(time.Now())
	plan, ok := s.templatePlans[planID]
	if ok {
		delete(s.templatePlans, planID)
	}
	s.templatePlansMu.Unlock()
	if !ok {
		http.Error(w, "initialization plan is missing or expired; generate a new preview", http.StatusBadRequest)
		return
	}
	result, err := catalog.ApplyTemplateInitialization(plan.Input)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) cleanupTemplateInitializationPlansLocked(now time.Time) {
	for id, plan := range s.templatePlans {
		if !plan.ExpiresAt.After(now) {
			delete(s.templatePlans, id)
		}
	}
}

func (s *Server) cleanupProjectTemplateSyncPlansLocked(now time.Time) {
	for id, plan := range s.projectTemplateSyncPlans {
		if !plan.ExpiresAt.After(now) {
			delete(s.projectTemplateSyncPlans, id)
		}
	}
}

func (s *Server) cleanupProjectTemplateReverseSyncPlansLocked(now time.Time) {
	for id, plan := range s.projectTemplateReverseSyncPlans {
		if !plan.ExpiresAt.After(now) {
			delete(s.projectTemplateReverseSyncPlans, id)
		}
	}
}

func newProjectTemplateReverseSyncPlanID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("generate reverse template sync plan id: %w", err)
	}
	return "template-reverse-" + hex.EncodeToString(data), nil
}

func newTemplateInitializationPlanID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("generate initialization plan id: %w", err)
	}
	return "init-" + hex.EncodeToString(data), nil
}

func (s *Server) handleModelRoutes(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, catalog.ModelRoutes())
}

func (s *Server) handleModelRouteResolve(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}

	resolution, ok := catalog.ResolveModelRoute(r.URL.Query().Get("client"), r.URL.Query().Get("model"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, resolution)
}

func (s *Server) handleCodexModelProbe(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	if !isLocalRequest(r) {
		http.Error(w, "codex model probe is only available from localhost", http.StatusForbidden)
		return
	}
	var input codexrouter.ModelProbeRequest
	if !decodeRequest(w, r, &input) {
		return
	}
	if len(input.Models) == 0 {
		http.Error(w, "models is required", http.StatusBadRequest)
		return
	}
	results := s.codexRouter.ProbeModels(r.Context(), input, strings.TrimSpace(r.Header.Get("Authorization")), r.Header)
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func isLocalRequest(r *http.Request) bool {
	host := r.RemoteAddr
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	if strings.Contains(host, ":") {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		}
	}
	parsed := net.ParseIP(strings.Trim(host, "[]"))
	return parsed != nil && parsed.IsLoopback()
}

func allowMethods(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	methodNotAllowed(w, methods...)
	return false
}

func methodNotAllowed(w http.ResponseWriter, methods ...string) {
	w.Header().Set("Allow", strings.Join(methods, ", "))
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func decodeRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	if r.Body == nil {
		return true
	}
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return false
	}
	return true
}

func decodeLimitedRequest(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) bool {
	if r.Body == nil {
		return true
	}
	if maxBytes > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	return decodeRequest(w, r, target)
}

func decodeOptionalLimitedRequest(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	return decodeLimitedRequest(w, r, target, maxBytes)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func webFileExists(webFS fs.FS, filePath string) bool {
	stat, err := fs.Stat(webFS, filePath)
	return err == nil && !stat.IsDir()
}
