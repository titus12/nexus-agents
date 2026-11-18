package knowledgesync

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"nexus-agents/internal/knowledgedirectory"
	"nexus-agents/internal/wikicompiler"
)

type DirectoryResult struct {
	Query   string                      `json:"query"`
	Entries []knowledgedirectory.Result `json:"entries"`
}

func (s *Service) FindDirectory(primary string, scoped, registered []knowledgedirectory.Project, query string, limit int) (DirectoryResult, error) {
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 500 {
		return DirectoryResult{}, fmt.Errorf("knowledge query must contain 1–500 characters")
	}
	s.globalKnowledgeMu.Lock()
	records, _ := readGlobalDirectory(registered)
	s.globalKnowledgeMu.Unlock()
	roots := directoryRoots(registered)
	relations := knowledgedirectory.ActiveRelations(records, roots)
	return DirectoryResult{Query: query, Entries: knowledgedirectory.Search(primary, scoped, roots, relations, query, limit)}, nil
}

func (s *Service) GlobalRelations(projectID string, registered []knowledgedirectory.Project) ([]knowledgedirectory.StoredRelation, error) {
	s.globalKnowledgeMu.Lock()
	defer s.globalKnowledgeMu.Unlock()
	records, err := readGlobalDirectory(registered)
	result := []knowledgedirectory.StoredRelation{}
	for _, record := range records {
		if record.From == projectID || record.To == projectID {
			result = append(result, record)
		}
	}
	return result, err
}

func (s *Service) SaveGlobalRelation(owner string, registered []knowledgedirectory.Project, relation knowledgedirectory.Relation) (knowledgedirectory.StoredRelation, error) {
	s.globalKnowledgeMu.Lock()
	defer s.globalKnowledgeMu.Unlock()
	knowledgedirectory.NormalizeRelation(&relation)
	knowledgedirectory.SetRelationID(&relation)
	if err := knowledgedirectory.ValidateRelation(relation, owner); err != nil {
		return knowledgedirectory.StoredRelation{}, err
	}
	roots := directoryRoots(registered)
	if err := knowledgedirectory.CheckRelationFiles(relation, roots); err != nil {
		return knowledgedirectory.StoredRelation{}, err
	}
	records, err := readGlobalDirectory(registered)
	if err != nil {
		return knowledgedirectory.StoredRelation{}, err
	}
	values := []knowledgedirectory.Relation{}
	var existing *knowledgedirectory.StoredRelation
	total, featureCount := 0, 0
	for _, record := range records {
		if record.ID == relation.ID || record.Key() == relation.Key() {
			if record.Owner != owner {
				return knowledgedirectory.StoredRelation{}, fmt.Errorf("relation is already maintained by %s", record.Owner)
			}
			if existing != nil || record.From != relation.From || record.To != relation.To || record.Feature != relation.Feature {
				return knowledgedirectory.StoredRelation{}, fmt.Errorf("relation id or endpoints conflict with an existing record")
			}
			matched := record
			existing = &matched
			continue
		}
		total++
		if record.FeatureKey() == relation.FeatureKey() {
			featureCount++
		}
		if record.Owner == owner {
			values = append(values, record.Relation)
		}
	}
	if total >= knowledgedirectory.MaxGlobalRelations || featureCount >= knowledgedirectory.MaxRelationsPerFeature {
		return knowledgedirectory.StoredRelation{}, fmt.Errorf("global relation limit reached (%d per feature, %d per workspace)", knowledgedirectory.MaxRelationsPerFeature, knowledgedirectory.MaxGlobalRelations)
	}
	if existing != nil {
		relation.ID = existing.ID
	}
	values = append(values, relation)
	if err := writeGlobalDirectory(roots[owner], values); err != nil {
		return knowledgedirectory.StoredRelation{}, err
	}
	return knowledgedirectory.StoredRelation{Owner: owner, Relation: relation}, nil
}

func (s *Service) DeleteGlobalRelation(owner, id string, registered []knowledgedirectory.Project) error {
	s.globalKnowledgeMu.Lock()
	defer s.globalKnowledgeMu.Unlock()
	roots := directoryRoots(registered)
	records, err := knowledgedirectory.ReadGlobal(knowledgedirectory.Project{ID: owner, Root: roots[owner]})
	if err != nil {
		return err
	}
	values := []knowledgedirectory.Relation{}
	for _, record := range records {
		if record.ID != id {
			values = append(values, record.Relation)
		}
	}
	if len(values) == len(records) {
		return fmt.Errorf("relation %q is not owned by %s", id, owner)
	}
	return writeGlobalDirectory(roots[owner], values)
}

func directoryRoots(projects []knowledgedirectory.Project) map[string]string {
	roots := make(map[string]string, len(projects))
	for _, project := range projects {
		roots[project.ID] = project.Root
	}
	return roots
}

func readGlobalDirectory(projects []knowledgedirectory.Project) ([]knowledgedirectory.StoredRelation, error) {
	var records []knowledgedirectory.StoredRelation
	var firstErr error
	for _, project := range projects {
		entries, err := knowledgedirectory.ReadGlobal(project)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		records = append(records, entries...)
	}
	return records, firstErr
}

func writeGlobalDirectory(root string, values []knowledgedirectory.Relation) error {
	if root == "" {
		return fmt.Errorf("relation owner is not a registered project")
	}
	target, err := knowledgedirectory.RepositoryPath(root, knowledgedirectory.GlobalPath)
	if err != nil {
		return err
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return atomicWriteJSON(target, values)
}

func exactNavigationRenames(changes []GitChange, included map[string]bool) map[string]string {
	renames := make(map[string]string, len(changes))
	for _, change := range changes {
		if change.Status != "R100" || !included[change.Path] {
			return nil
		}
		renames[change.OldPath] = change.Path
	}
	return renames
}

func affectedNavigationReferences(existing map[string][]byte, changed []string, included map[string]bool) []string {
	affected := pathSet(changed)
	var references []string
	for _, data := range existing {
		entries, err := knowledgedirectory.ParsePage(data)
		if err != nil {
			continue
		}
		touched := false
		var sourcePaths []string
		for _, entry := range entries {
			for _, target := range entry.Targets {
				touched = touched || affected[target.Path]
				if included[target.Path] {
					sourcePaths = append(sourcePaths, target.Path)
				}
			}
		}
		if touched {
			references = append(references, sourcePaths...)
		}
	}
	return uniquePathList(references)
}

func mergeNavigationIndex(generated, existing map[string][]byte, knowledgeRoot string) {
	indexed := make(map[string][]byte, len(generated)+len(existing))
	for relative, data := range existing {
		oldEntries, err := knowledgedirectory.ParsePage(data)
		if err != nil {
			continue
		}
		if fresh, ok := generated[relative]; ok {
			newEntries, err := knowledgedirectory.ParsePage(fresh)
			if err == nil && reflect.DeepEqual(oldEntries, newEntries) {
				delete(generated, relative)
			}
		}
		indexed[relative] = data
	}
	for relative, data := range generated {
		indexed[relative] = data
	}
	wikicompiler.RefreshNavigationIndex(indexed, knowledgeRoot)
	indexPath := knowledgeRoot + "/index.md"
	generated[indexPath] = indexed[indexPath]
}

func validateNavigationBundle(root string, files map[string][]byte) ProposalValidation {
	errors := knowledgedirectory.ValidationErrors(files, true)
	for relative, data := range files {
		entries, err := knowledgedirectory.ParsePage(data)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			for _, target := range entry.Targets {
				if err := knowledgedirectory.VerifyTarget(root, target); err != nil {
					errors = append(errors, relative+": "+err.Error())
				}
			}
		}
	}
	sort.Strings(errors)
	return ProposalValidation{Valid: len(errors) == 0, Errors: errors, Warnings: []string{}}
}
