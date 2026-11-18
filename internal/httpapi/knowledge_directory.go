package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/knowledgedirectory"
)

func directoryProjects(projects []catalog.Project) []knowledgedirectory.Project {
	result := make([]knowledgedirectory.Project, 0, len(projects))
	for _, project := range projects {
		root := strings.TrimSpace(project.LocalPath)
		if root == "" {
			root = strings.TrimSpace(project.Path)
		}
		if root != "" {
			result = append(result, knowledgedirectory.Project{ID: project.ID, Root: root})
		}
	}
	return result
}

func (s *Server) handleKnowledgeDirectory(w http.ResponseWriter, r *http.Request, projectID string) {
	if !allowMethods(w, r, http.MethodGet) {
		return
	}
	projects, _, _, err := s.shadowSearchProjects(projectID, "", "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	result, err := s.knowledgeSync.FindDirectory(projectID, directoryProjects(projects), directoryProjects(s.store.Projects()), r.URL.Query().Get("q"), limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleGlobalKnowledgeRelations(w http.ResponseWriter, r *http.Request, projectID string) {
	projects := directoryProjects(s.store.Projects())
	switch r.Method {
	case http.MethodGet:
		relations, err := s.knowledgeSync.GlobalRelations(projectID, projects)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, relations)
	case http.MethodPut:
		var relation knowledgedirectory.Relation
		if !decodeLimitedRequest(w, r, &relation, 16*1024) {
			return
		}
		record, err := s.knowledgeSync.SaveGlobalRelation(projectID, projects, relation)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, record)
	case http.MethodDelete:
		if err := s.knowledgeSync.DeleteGlobalRelation(projectID, r.URL.Query().Get("id"), projects); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w, http.MethodGet, http.MethodPut, http.MethodDelete)
	}
}
