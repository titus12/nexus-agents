package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nexus-agents/internal/catalog"
)

func TestHarnessWorkbenchHTTPEndpoints(t *testing.T) {
	templatesRoot := t.TempDir()
	projectRoot := t.TempDir()
	peerRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("NEXUS_TEMPLATES_ROOT", templatesRoot)

	// Seed a retired legacy skill in projectRoot.
	legacyDir := filepath.Join(projectRoot, ".agents", "skills", "kb-maintenance")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("mkdir legacy: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "SKILL.md"), []byte("---\nname: kb-maintenance\ndescription: Old.\n---\n"), 0o644); err != nil {
		t.Fatalf("write legacy: %v", err)
	}

	store := catalog.NewStoreFromData(catalog.BootstrapData{
		ProjectConfigSets: map[string][]catalog.ProjectCopy{},
	}, nil, nil)
	proj, err := store.ImportProject(catalog.ProjectInput{Name: "alpha", Path: projectRoot})
	if err != nil {
		t.Fatalf("import alpha: %v", err)
	}
	peer, err := store.ImportProject(catalog.ProjectInput{Name: "beta", Path: peerRoot})
	if err != nil {
		t.Fatalf("import beta: %v", err)
	}

	handler := NewServerWithStore(store)

	// 1. POST /api/projects/{id}/config -> create project-owned rule
	createBody := `{"kind":"rule","name":"alpha-boundary","summary":"Alpha only.","content":"# Alpha Boundary\n\nRule text.\n"}`
	req := httptest.NewRequest(http.MethodPost, "/api/projects/"+proj.ID+"/config", bytes.NewBufferString(createBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating project copy, got %d: %s", rec.Code, rec.Body.String())
	}
	var created catalog.ProjectCopyMutationResult
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.Copy.Ownership != catalog.OwnershipProjectOwned {
		t.Fatalf("expected project_owned, got %#v", created.Copy)
	}

	// 2. PUT /api/projects/{id}/config/{copyId} -> edit content
	updateBody := `{"content":"# Alpha Boundary\n\nUpdated rule text.\n"}`
	req = httptest.NewRequest(http.MethodPut, "/api/projects/"+proj.ID+"/config/"+created.Copy.ID, bytes.NewBufferString(updateBody))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating project copy, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. POST /api/projects/{id}/config/{copyId}/promote -> promote to template
	promoteBody := `{"name":"alpha-boundary","slug":"alpha-boundary"}`
	req = httptest.NewRequest(http.MethodPost, "/api/projects/"+proj.ID+"/config/"+created.Copy.ID+"/promote", bytes.NewBufferString(promoteBody))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 promoting copy, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/templates/rules/{id}/push -> push to peer project
	pushBody, _ := json.Marshal(map[string]any{"projectIds": []string{peer.ID}})
	req = httptest.NewRequest(http.MethodPost, "/api/templates/rules/alpha-boundary/push", bytes.NewReader(pushBody))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 pushing template, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(peerRoot, ".claude", "rules", "alpha-boundary.md")); err != nil {
		t.Fatalf("expected pushed template in peer project, err=%v", err)
	}

	// 5. POST /api/projects/{id}/config/batch-delete -> clean up retired kb-maintenance
	copies, _ := store.ProjectConfigSet(proj.ID, "skill")
	if len(copies) != 1 || copies[0].Ownership != catalog.OwnershipRetiredTemplate {
		t.Fatalf("expected 1 retired skill before batch delete, got %#v", copies)
	}
	batchBody, _ := json.Marshal(map[string]any{"copyIds": []string{copies[0].ID}})
	req = httptest.NewRequest(http.MethodPost, "/api/projects/"+proj.ID+"/config/batch-delete", bytes.NewReader(batchBody))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on batch-delete, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(legacyDir, "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("expected retired skill file deleted, err=%v", err)
	}
}
