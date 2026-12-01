package knowledgesync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/sourceindex"
)

type MCPStatus struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

type KnowledgeGraphStatus struct {
	Installed   bool      `json:"installed"`
	Version     string    `json:"version,omitempty"`
	RefreshedAt string    `json:"refreshedAt,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	MCP         MCPStatus `json:"mcp"`
}

type KnowledgeCodeGraphStatus struct {
	Installed   bool `json:"installed"`
	Initialized bool `json:"initialized"`
}

type KnowledgeSourceIndexStatus struct {
	State       string `json:"state"`
	Files       int    `json:"files"`
	Truncated   bool   `json:"truncated"`
	RefreshedAt string `json:"refreshedAt,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type KnowledgeMapJobStatus struct {
	State     string `json:"state"`
	Phase     string `json:"phase,omitempty"`
	Message   string `json:"message,omitempty"`
	Done      int    `json:"done,omitempty"`
	Total     int    `json:"total,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
}

type KnowledgeMapMaintenance struct {
	LastHead  string `json:"lastHead,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

type KnowledgeMapStatus struct {
	Domains             int                     `json:"domains"`
	Entries             int                     `json:"entries"`
	Stale               int                     `json:"stale"`
	GeneratorConfigured bool                    `json:"generatorConfigured"`
	Job                 KnowledgeMapJobStatus   `json:"job"`
	Maintenance         KnowledgeMapMaintenance `json:"maintenance"`
}

type KnowledgeHistoryEntry struct {
	At      time.Time `json:"at"`
	Commit  string    `json:"commit,omitempty"`
	OK      bool      `json:"ok"`
	Summary string    `json:"summary,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

type KnowledgeStatus struct {
	Migrated    bool                               `json:"migrated"`
	Graph       KnowledgeGraphStatus               `json:"graph"`
	CodeGraph   KnowledgeCodeGraphStatus           `json:"codegraph"`
	SourceIndex KnowledgeSourceIndexStatus         `json:"sourceIndex"`
	Map         KnowledgeMapStatus                 `json:"map"`
	History     map[string][]KnowledgeHistoryEntry `json:"history"`
}

func (s *Service) RecordMaintenanceStatus(projectID string, status knowledgemap.MaintainStatus) {
	if s == nil || projectID == "" {
		return
	}
	s.maintenanceMu.Lock()
	if s.maintenance == nil {
		s.maintenance = map[string]knowledgemap.MaintainStatus{}
	}
	s.maintenance[projectID] = status
	s.maintenanceMu.Unlock()
}

func (s *Service) MaintenanceStatus(projectID string) knowledgemap.MaintainStatus {
	if s == nil {
		return knowledgemap.MaintainStatus{}
	}
	s.maintenanceMu.Lock()
	defer s.maintenanceMu.Unlock()
	return s.maintenance[projectID]
}

func (s *Service) KnowledgeStatus(ctx context.Context, request ProjectRequest) KnowledgeStatus {
	status := KnowledgeStatus{
		Graph:       KnowledgeGraphStatus{MCP: MCPStatus{OK: false, Reason: "graphify status unavailable"}},
		SourceIndex: KnowledgeSourceIndexStatus{State: "absent"},
		Map:         KnowledgeMapStatus{Job: KnowledgeMapJobStatus{State: "unknown"}},
		History:     emptyKnowledgeHistory(),
	}
	profile, profileErr := LoadProfile(request.ProjectRoot)
	if profileErr == nil {
		status.Migrated = profile.Migration.Version >= 1 && fileExists(filepath.Join(request.ProjectRoot, "graphify-out", "graph.json"))
	}
	if s.graphify != nil {
		graph := s.graphify.Status(request.ProjectRoot)
		status.Graph.Installed = graph.Installed
		status.Graph.Version = graph.Version
		status.Graph.RefreshedAt = graph.RefreshedAt
		status.Graph.Reason = graph.Reason
	}
	mcpCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	status.Graph.MCP.OK, status.Graph.MCP.Reason = s.mcpStatus(mcpCtx, request.ProjectRoot)
	cancel()

	status.CodeGraph = KnowledgeCodeGraphStatus{
		Installed:   s.codeGraph != nil,
		Initialized: directoryExists(filepath.Join(request.ProjectRoot, ".codegraph")),
	}

	if index, err := s.openSourceIndex(request.ProjectID); err != nil {
		status.SourceIndex = KnowledgeSourceIndexStatus{State: sourceindex.StateFailed, Reason: err.Error()}
	} else {
		state := index.Status()
		status.SourceIndex = KnowledgeSourceIndexStatus{
			State:       state.Status,
			Files:       state.Files,
			Truncated:   state.Truncated,
			RefreshedAt: state.RefreshedAt,
		}
	}

	domains, mapErr := knowledgemap.Load(request.ProjectRoot)
	if mapErr != nil {
		status.Map.Job.Message = mapErr.Error()
	}
	status.Map.Domains = len(domains)
	for _, domain := range domains {
		status.Map.Entries += len(domain.Entries)
		for _, entry := range domain.Entries {
			if entry.Status != knowledgemap.StatusFresh {
				status.Map.Stale++
			}
		}
	}
	status.Map.GeneratorConfigured = s.mapGenerator != nil || OpenWikiConfigured()
	regenerate := s.RegenerateStatus(request.ProjectID)
	status.Map.Job.State = regenerate.State
	status.Map.Job.Phase = regenerate.Phase
	status.Map.Job.Message = regenerate.Message
	status.Map.Job.Done = regenerate.Done
	status.Map.Job.Total = regenerate.Total
	status.Map.Job.StartedAt = regenerate.StartedAt
	maintenance := s.MaintenanceStatus(request.ProjectID)
	status.Map.Maintenance = KnowledgeMapMaintenance{LastHead: maintenance.Head, LastError: maintenance.LastError}

	if s.history != nil {
		stored := s.history.List(request.ProjectID)
		for kind, entries := range stored {
			converted := make([]KnowledgeHistoryEntry, 0, len(entries))
			for _, entry := range entries {
				converted = append(converted, KnowledgeHistoryEntry{
					At: entry.At, Commit: entry.Commit, OK: entry.OK, Summary: entry.Summary, Reason: entry.Reason,
				})
			}
			status.History[kind] = converted
		}
	}
	return status
}

func emptyKnowledgeHistory() map[string][]KnowledgeHistoryEntry {
	history := map[string][]KnowledgeHistoryEntry{}
	for _, kind := range []string{"graph", "map", "regenerate", "migrate"} {
		history[kind] = []KnowledgeHistoryEntry{}
	}
	return history
}

func (s *Service) mcpStatus(ctx context.Context, projectRoot string) (bool, string) {
	if s.mcpCheck != nil {
		return s.mcpCheck(ctx)
	}
	command := exec.CommandContext(ctx, "graphify-mcp", "--graph", filepath.Join(projectRoot, ".nexus-mcp-check.json"))
	output, err := command.CombinedOutput()
	text := strings.ToLower(string(output))
	if strings.Contains(text, "mcp not installed") {
		return false, "graphify-mcp 缺少 mcp 依赖"
	}
	if err != nil && strings.TrimSpace(string(output)) == "" {
		return false, "graphify-mcp 不可用：" + boundedText(err.Error(), 200)
	}
	return true, ""
}

func fileExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && !stat.IsDir()
}

func directoryExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && stat.IsDir()
}
