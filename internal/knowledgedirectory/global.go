package knowledgedirectory

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

const maxRelationFileBytes = 512 * 1024

var stableID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

type StoredRelation struct {
	Owner string `json:"ownerProject"`
	Relation
}

// ReadGlobal loads the one relation file owned by a registered project.
func ReadGlobal(project Project) ([]StoredRelation, error) {
	full, err := RepositoryPath(project.Root, GlobalPath)
	if err != nil {
		return nil, err
	}
	data, err := readPrefix(full, maxRelationFileBytes+1)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > maxRelationFileBytes {
		return nil, fmt.Errorf("%s is too large in %s", GlobalPath, project.ID)
	}
	var relations []Relation
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&relations); err != nil {
		return nil, fmt.Errorf("%s in %s: %w", GlobalPath, project.ID, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%s in %s must contain one JSON array", GlobalPath, project.ID)
	}
	records := make([]StoredRelation, 0, len(relations))
	seen := map[string]bool{}
	for _, relation := range relations {
		if err := ValidateRelation(relation, project.ID); err != nil {
			return nil, fmt.Errorf("%s in %s: %w", GlobalPath, project.ID, err)
		}
		if seen[relation.ID] {
			return nil, fmt.Errorf("duplicate relation id %q", relation.ID)
		}
		seen[relation.ID] = true
		records = append(records, StoredRelation{Owner: project.ID, Relation: relation})
	}
	return records, nil
}

func SetRelationID(relation *Relation) {
	if relation.ID == "" {
		hash := sha256.Sum256([]byte(relation.Key()))
		relation.ID = fmt.Sprintf("rel-%x", hash[:12])
	}
}

func ValidateRelation(relation Relation, owner string) error {
	if !stableID.MatchString(relation.ID) || !stableID.MatchString(relation.Feature) || !shortText(relation.Interface, 200) {
		return fmt.Errorf("relation needs a stable id, a feature slug and an interface identifier")
	}
	if relation.From == "" || relation.To == "" || relation.From == relation.To || (owner != relation.From && owner != relation.To) {
		return fmt.Errorf("relation must join two projects and be maintained by one participant")
	}
	if err := ValidateEntry(relation.Entry); err != nil {
		return err
	}
	if len(relation.Evidence) < 2 || len(relation.Evidence) > 6 {
		return fmt.Errorf("relation needs 2–6 verifiable evidence references")
	}
	participants := map[string]bool{}
	for _, evidence := range relation.Evidence {
		if err := ValidateTarget(evidence); err != nil {
			return err
		}
		if evidence.Project != relation.From && evidence.Project != relation.To {
			return fmt.Errorf("evidence project %q is outside the relation", evidence.Project)
		}
		participants[evidence.Project] = true
	}
	if len(participants) != 2 {
		return fmt.Errorf("evidence is required from both projects")
	}
	for _, target := range relation.Targets {
		if !participants[target.Project] {
			return fmt.Errorf("target project %q is outside the relation", target.Project)
		}
	}
	targetSides := map[string]bool{}
	for _, target := range relation.Targets {
		targetSides[target.Project] = true
	}
	if len(targetSides) != 2 {
		return fmt.Errorf("navigation is required on both sides of the relation")
	}
	return nil
}

func CheckRelationFiles(relation Relation, roots map[string]string) error {
	for _, target := range append(append([]Target{}, relation.Targets...), relation.Evidence...) {
		if root := roots[target.Project]; root == "" || !FileExists(root, target.Path) {
			return fmt.Errorf("relation reference not found: %s / %s", target.Project, target.Path)
		}
	}
	return nil
}

// ActiveRelations applies workspace limits even to hand-edited files. Conflicts
// are excluded until the owning repositories agree on one record.
func ActiveRelations(records []StoredRelation, roots map[string]string) []Relation {
	sort.Slice(records, func(i, j int) bool {
		return records[i].Key() < records[j].Key()
	})
	keys, ids := map[string]int{}, map[string]int{}
	for _, record := range records {
		keys[record.Key()]++
		ids[record.ID]++
	}
	features := map[string]int{}
	active := make([]Relation, 0, min(len(records), MaxGlobalRelations))
	for _, record := range records {
		key := record.FeatureKey()
		if keys[record.Key()] != 1 || ids[record.ID] != 1 || features[key] >= MaxRelationsPerFeature || CheckRelationFiles(record.Relation, roots) != nil {
			continue
		}
		active = append(active, record.Relation)
		if len(active) == MaxGlobalRelations {
			break
		}
		features[key]++
	}
	return active
}

func NormalizeRelation(relation *Relation) {
	relation.Feature = strings.TrimSpace(relation.Feature)
	relation.Interface = strings.TrimSpace(relation.Interface)
	relation.Title = strings.TrimSpace(relation.Title)
}
