package knowledgesync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"nexus-agents/internal/knowledgedirectory"
)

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

func atomicWriteJSON(target string, value any) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
