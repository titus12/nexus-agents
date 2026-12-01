package knowledgemap

import "errors"

const (
	StatusFresh = "fresh"
	StatusStale = "stale"

	KindSource = "source"
	KindTest   = "test"

	managedByNexusMap = "nexus-map"
	projectRelative   = "KnowledgeBase/project"
	domainsRelative   = "domains"
	domainFileName    = "index.md"
)

var ErrConflict = errors.New("knowledge map revision conflict")

type Target struct {
	Path    string `json:"path"`
	Symbol  string `json:"symbol,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Purpose string `json:"purpose,omitempty"`
	Hash    string `json:"hash,omitempty"`
}

type Entry struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Basis      string   `json:"basis,omitempty"`
	Queries    []string `json:"queries,omitempty"`
	SearchText []string `json:"searchText,omitempty"`
	Targets    []Target `json:"targets"`
}

type Domain struct {
	ID          string  `json:"id"`
	Description string  `json:"description,omitempty"`
	Revision    string  `json:"revision,omitempty"`
	Entries     []Entry `json:"entries"`
}
