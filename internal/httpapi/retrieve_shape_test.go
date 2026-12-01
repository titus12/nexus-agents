package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestRetrieveResponseShape(t *testing.T) {
	baselineData, err := os.ReadFile(filepath.Join("testdata", "retrieve_shape.json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline any
	if err := json.Unmarshal(baselineData, &baseline); err != nil {
		t.Fatal(err)
	}

	server := newScopeKnowledgeServer(t, true)
	response := requestJSON(t, server, http.MethodGet,
		"/api/projects/proj-a/knowledge/retrieve?q="+url.QueryEscape("alphaword")+"&mode=context&maxTokens=6000", "")
	if response.Code != http.StatusOK {
		t.Fatalf("retrieve status=%d body=%s", response.Code, response.Body.String())
	}
	var payload any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	shape := jsonShape(payload)
	assertShapeFields(t, "response", baseline, shape)

	topLevel, _ := shape.(map[string]any)
	for _, required := range []string{
		"query", "mode", "engine", "scope", "projectIds", "terms", "required", "optional", "related",
		"missingFiles", "omitted", "routingDocuments", "loadedKnowledgeMarkdown", "tokenBudget", "diagnostics", "reason",
	} {
		if _, ok := topLevel[required]; !ok {
			t.Fatalf("top-level field %q missing from response: %#v", required, topLevel)
		}
	}
	diagnostics, _ := topLevel["diagnostics"].(map[string]any)
	for _, required := range []string{"searched", "notSearched", "degraded", "zeroHit", "complete"} {
		if _, ok := diagnostics[required]; !ok {
			t.Fatalf("diagnostics field %q missing: %#v", required, diagnostics)
		}
	}
	searched, _ := diagnostics["searched"].([]any)
	if len(searched) == 0 {
		t.Fatalf("diagnostics.searched is empty")
	}
	firstSearched, _ := searched[0].(map[string]any)
	for _, required := range []string{"projectId", "reason", "rawIndex", "knowledgeBase", "hits"} {
		if _, ok := firstSearched[required]; !ok {
			t.Fatalf("diagnostics.searched[] field %q missing: %#v", required, firstSearched)
		}
	}
	tokenBudget, _ := topLevel["tokenBudget"].(map[string]any)
	for _, required := range []string{"maxTokens", "usedTokens"} {
		if _, ok := tokenBudget[required]; !ok {
			t.Fatalf("tokenBudget field %q missing: %#v", required, tokenBudget)
		}
	}
}

func assertShapeFields(t *testing.T, path string, baseline, actual any) {
	t.Helper()
	if baselineMap, ok := baseline.(map[string]any); ok {
		actualMap, ok := actual.(map[string]any)
		if !ok {
			t.Fatalf("%s: expected object, got %#v", path, actual)
		}
		for key, value := range actualMap {
			baseValue, exists := baselineMap[key]
			if !exists {
				t.Fatalf("%s: unexpected new field %q", path, key)
			}
			assertShapeFields(t, path+"."+key, baseValue, value)
		}
		return
	}
	if baselineList, ok := baseline.([]any); ok {
		actualList, ok := actual.([]any)
		if !ok || len(baselineList) == 0 || len(actualList) == 0 {
			return
		}
		assertShapeFields(t, path+"[]", baselineList[0], actualList[0])
	}
}
func jsonShape(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		shape := map[string]any{}
		for key, child := range typed {
			shape[key] = jsonShape(child)
		}
		return shape
	case []any:
		if len(typed) == 0 {
			return []any{}
		}
		return []any{jsonShape(typed[0])}
	default:
		return nil
	}
}
