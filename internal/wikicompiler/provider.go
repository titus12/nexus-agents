package wikicompiler

import (
	"context"
	"time"
)

type Provider interface {
	Initialize(ctx context.Context, input CompileInput) (GeneratedBundle, error)
	Update(ctx context.Context, input CompileInput) (GeneratedBundle, error)
}

type CompileInput struct {
	ProjectID              string
	RunID                  string
	ProjectRoot            string
	Revision               string
	DataRoot               string
	KnowledgeRoot          string
	Language               string
	RequiredTopics         []string
	AdditionalInstructions string
	ScanManifest           []string
	ExistingKnowledge      map[string][]byte
	ExternalSources        []ExternalSource
	Environment            map[string]string
	Timeout                time.Duration
	// ModuleTimeout bounds each per-Domain OpenWiki invocation in modular runs.
	ModuleTimeout time.Duration
	// Progress reports modular run progress; total is 0 during planning.
	Progress func(done, total int, message string)

	// singleDomain narrows the contract to one planned Domain in modular runs.
	singleDomain *plannedDomain
}

type ExternalSource struct {
	Title     string
	SourceURL string
	LocalPath string
	Revision  string
}

type GeneratedBundle struct {
	Files         map[string][]byte `json:"-"`
	Paths         []string          `json:"paths"`
	Compiler      string            `json:"compiler"`
	Version       string            `json:"version"`
	WorkspaceRoot string            `json:"workspaceRoot"`
	Output        string            `json:"output,omitempty"`
	Warnings      []string          `json:"warnings"`
}
