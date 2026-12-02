package knowledgemap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// regressionCase is one Chinese user question and the Domain it must land in.
// It deliberately asserts on the Domain, not on an entry ID or a file path:
// regenerating the map is allowed to rewrite titles, split entries and move
// files, and those changes must not show up as retrieval regressions.
type regressionCase struct {
	Query   string `json:"query"`
	Domain  string `json:"domain"`
	MaxRank int    `json:"maxRank"`
	Note    string `json:"note"`
}

type regressionSet struct {
	Description string           `json:"description"`
	Questions   []regressionCase `json:"questions"`
}

const regressionQuestionsPath = "testdata/regression/questions.json"

// minimumRegressionQuestions is a floor, not the target: the set starts at 20 and
// should grow. It stops a failing build from being "fixed" by deleting questions.
const minimumRegressionQuestions = 15

func loadRegressionSet(t *testing.T) regressionSet {
	t.Helper()
	data, err := os.ReadFile(regressionQuestionsPath)
	if err != nil {
		t.Fatalf("read %s: %v", regressionQuestionsPath, err)
	}
	var set regressionSet
	if err := json.Unmarshal(data, &set); err != nil {
		t.Fatalf("parse %s: %v", regressionQuestionsPath, err)
	}
	if len(set.Questions) < minimumRegressionQuestions {
		t.Fatalf("%s holds %d questions, want at least %d", regressionQuestionsPath, len(set.Questions), minimumRegressionQuestions)
	}
	seen := make(map[string]bool, len(set.Questions))
	for index, question := range set.Questions {
		if strings.TrimSpace(question.Query) == "" || strings.TrimSpace(question.Domain) == "" {
			t.Fatalf("question %d needs both a query and a domain: %#v", index, question)
		}
		if question.MaxRank < 0 {
			t.Fatalf("question %q has a negative maxRank", question.Query)
		}
		if seen[question.Query] {
			t.Fatalf("question %q is listed twice", question.Query)
		}
		seen[question.Query] = true
	}
	return set
}

// runRegressionQuestions answers each fixed question against the map at root.
// A question passes when the expected Domain appears within its allowed rank,
// so a map that puts the right Domain second still passes unless the question
// asks for the top hit.
func runRegressionQuestions(t *testing.T, root string) {
	t.Helper()
	questions := loadRegressionSet(t)
	domains, err := Load(root)
	if err != nil {
		t.Fatalf("load map at %s: %v", root, err)
	}
	if len(domains) == 0 {
		t.Fatalf("map at %s has no Domains; it must be nexus-map format (managedBy: nexus-map with navigation), so regenerate it before using this check", root)
	}
	known := make(map[string]bool, len(domains))
	for _, domain := range domains {
		known[domain.ID] = true
	}
	for _, question := range questions.Questions {
		maxRank := question.MaxRank
		if maxRank == 0 {
			maxRank = 1
		}
		if !known[question.Domain] {
			t.Errorf("%q expects Domain %q, which the map at %s does not contain", question.Query, question.Domain, root)
			continue
		}
		hits := Search(domains, question.Query, 10)
		rank := 0
		for index, hit := range hits {
			if hit.Domain == question.Domain {
				rank = index + 1
				break
			}
		}
		if rank == 0 {
			t.Errorf("%q matched no hit in Domain %q; got %s", question.Query, question.Domain, regressionHitSummary(hits))
			continue
		}
		if rank > maxRank {
			t.Errorf("%q ranked Domain %q at %d, want within %d; got %s",
				question.Query, question.Domain, rank, maxRank, regressionHitSummary(hits))
			continue
		}
		// Log the passing baseline too: "go test -v" then shows the rank of every
		// question, which is what makes a later drop in rank visible.
		t.Logf("rank %d/%d %-20s %q", rank, maxRank, question.Domain, question.Query)
	}
}

// regressionHitSummary keeps failures readable without dumping whole entries.
func regressionHitSummary(hits []Hit) string {
	if len(hits) == 0 {
		return "no hits"
	}
	parts := make([]string, 0, len(hits))
	for _, hit := range hits {
		parts = append(parts, hit.Domain+"/"+hit.Entry.ID)
	}
	return strings.Join(parts, ", ")
}

// TestMapRegressionQuestions runs the fixed question set against the checked-in
// fixture map. The fixture is a hand-written reference for what a good map looks
// like, so a failure here means the retrieval scoring (not the generator) changed.
func TestMapRegressionQuestions(t *testing.T) {
	runRegressionQuestions(t, filepath.Join("testdata", "regression", "project"))
}

// TestMapRegressionQuestionsOnGeneratedMap runs the same questions against a real
// generated map, for release checks:
//
//	NEXUS_MAP_REGRESSION_ROOT=<project root> go test ./internal/knowledgemap -run TestMapRegressionQuestionsOnGeneratedMap -v
//
// The directory must hold KnowledgeBase/project with nexus-map pages; a missing
// or legacy map fails instead of silently passing.
func TestMapRegressionQuestionsOnGeneratedMap(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NEXUS_MAP_REGRESSION_ROOT"))
	if root == "" {
		t.Skip("set NEXUS_MAP_REGRESSION_ROOT to a project root to check a real generated map")
	}
	runRegressionQuestions(t, root)
}
