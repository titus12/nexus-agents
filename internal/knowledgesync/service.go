package knowledgesync

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/projectjobs"
	"nexus-agents/internal/sourceindex"
)

type ServiceOptions struct {
	Git            GitRunner
	CodeGraph      CodeGraphClient
	Graphify       StructureGraphClient
	SourceIndexDir string
	MapGenerator   func(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error)
	History        *projectjobs.History
	Exclusive      func(ctx context.Context, projectID string, fn func(ctx context.Context) error) error
	MCPCheck       func(ctx context.Context) (bool, string)
}

type Service struct {
	git       GitRunner
	codeGraph CodeGraphClient
	graphify  StructureGraphClient

	sourceIndexDir string
	sourceIndexMu  sync.Mutex
	sourceIndexes  map[string]*sourceindex.Index

	graphRefreshMu sync.Mutex
	graphRefresh   map[string]*graphRefreshCall

	mapGenerator func(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error)
	history      *projectjobs.History
	exclusive    func(ctx context.Context, projectID string, fn func(ctx context.Context) error) error
	mcpCheck     func(ctx context.Context) (bool, string)

	globalKnowledgeMu sync.Mutex

	regenerateMu   sync.Mutex
	regenerateJobs map[string]*regenerateJob

	maintenanceMu sync.Mutex
	maintenance   map[string]knowledgemap.MaintainStatus
}

type ProjectRequest struct {
	ProjectID   string `json:"projectId"`
	ProjectRoot string `json:"projectRoot"`
}

func NewService(options ServiceOptions) *Service {
	if options.Git == nil {
		options.Git = ExecGitRunner{}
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
		git:            options.Git,
		codeGraph:      options.CodeGraph,
		graphify:       options.Graphify,
		sourceIndexDir: options.SourceIndexDir,
		sourceIndexes:  map[string]*sourceindex.Index{},
		graphRefresh:   map[string]*graphRefreshCall{},
		mapGenerator:   options.MapGenerator,
		history:        options.History,
		exclusive:      options.Exclusive,
		mcpCheck:       options.MCPCheck,
		regenerateJobs: map[string]*regenerateJob{},
		maintenance:    map[string]knowledgemap.MaintainStatus{},
	}
}

func (s *Service) Profile(projectRoot string) (Profile, error) {
	return LoadProfile(projectRoot)
}

func (s *Service) SaveProfile(projectRoot string, profile Profile) error {
	return SaveProfile(projectRoot, profile)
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

func boundedText(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "..."
}
