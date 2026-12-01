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
	Navigation             bool
	Model                  string
	AffectedPaths          []string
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
	SourceChanges          []SourcePathChange
	RestrictToManifest     bool
	ExistingKnowledge      map[string][]byte
	ExternalSources        []ExternalSource
	Environment            map[string]string
	Timeout                time.Duration
	// ModuleTimeout bounds each per-Domain OpenWiki invocation in modular runs.
	ModuleTimeout time.Duration
	// Progress reports modular run progress; total is 0 during planning.
	Progress func(done, total int, message string)
	// IgnorePlanCache forces a fresh planning pass even when a plan for the
	// same revision and scan scope is cached. Finished Domains are still
	// reused when their slug appears in the new plan.
	IgnorePlanCache bool

	// singleDomain narrows the contract to one planned Domain in modular runs.
	singleDomain *plannedDomain
}

// SourcePathChange describes an included path removed from the target
// revision. To is empty for a deletion and set for a Git-detected rename.
type SourcePathChange struct {
	From string
	To   string
}

type ExternalSource struct {
	Title     string
	SourceURL string
	LocalPath string
	Revision  string
}

type GeneratedBundle struct {
	Navigation    bool              `json:"-"`
	Files         map[string][]byte `json:"-"`
	Paths         []string          `json:"paths"`
	Compiler      string            `json:"compiler"`
	Version       string            `json:"version"`
	WorkspaceRoot string            `json:"workspaceRoot"`
	Output        string            `json:"output,omitempty"`
	Warnings      []string          `json:"warnings"`
}
