package knowledgesync

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/projectjobs"
)

const regenNavigationPage = `---
type: Domain
title: Demo
description: Demo domain
navigation:
  - title: Entry A
    queries: [entryamarker]
    searchText: [entry a]
    targets:
      - kind: source
        path: src/a.go
        symbol: A
        purpose: start
---
`

func regenBundle(page string) knowledgemap.NavigationBundle {
	return knowledgemap.NavigationBundle{Files: map[string][]byte{
		"KnowledgeBase/project/domains/demo/index.md": []byte(page),
	}}
}

type regenNavigator struct {
	mu               sync.Mutex
	pages            []string
	errors           []error
	calls            int
	blockAt          int
	blockUntilCancel bool
	started          chan struct{}
	release          chan struct{}
	startedOnce      sync.Once
}

func (m *regenNavigator) Generate(ctx context.Context, request knowledgemap.NavigationRequest) (knowledgemap.NavigationBundle, error) {
	return m.run(ctx)
}

func (m *regenNavigator) Rewrite(ctx context.Context, request knowledgemap.NavigationRequest, domain knowledgemap.Domain, staleIDs []string) (knowledgemap.NavigationBundle, error) {
	return m.run(ctx)
}

func (m *regenNavigator) run(ctx context.Context) (knowledgemap.NavigationBundle, error) {
	m.mu.Lock()
	call := m.calls + 1
	m.calls++
	page := regenNavigationPage
	if len(m.pages) > 0 {
		index := call - 1
		if index >= len(m.pages) {
			index = len(m.pages) - 1
		}
		page = m.pages[index]
	}
	var bundleErr error
	if len(m.errors) > 0 {
		index := call - 1
		if index >= len(m.errors) {
			index = len(m.errors) - 1
		}
		bundleErr = m.errors[index]
	}
	block := call == m.blockAt
	m.mu.Unlock()
	if block {
		if m.started != nil {
			m.startedOnce.Do(func() { close(m.started) })
		}
		if m.blockUntilCancel {
			<-ctx.Done()
			return knowledgemap.NavigationBundle{}, ctx.Err()
		}
		select {
		case <-m.release:
		case <-ctx.Done():
			return knowledgemap.NavigationBundle{}, ctx.Err()
		}
	}
	if bundleErr != nil {
		return knowledgemap.NavigationBundle{}, bundleErr
	}
	return regenBundle(page), nil
}
func newRegenerateProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGitForRegenerate(t, root, "init")
	runGitForRegenerate(t, root, "config", "user.email", "test@example.com")
	runGitForRegenerate(t, root, "config", "user.name", "Test")
	writeRepoFile(t, root, "src/a.go", "package src\n\nfunc A() {}\n")
	writeRepoFile(t, root, "KnowledgeBase/project/legacy.md", "# Legacy\n\nOld narrative document.\n")
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	runGitForRegenerate(t, root, "add", "-A")
	runGitForRegenerate(t, root, "commit", "-m", "base")
	return root
}

func runGitForRegenerate(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func newRegenerateService(t *testing.T, navigator knowledgemap.Navigator, history *projectjobs.History) *Service {
	t.Helper()
	return NewService(ServiceOptions{
		SourceIndexDir: t.TempDir(),
		History:        history,
		MapGenerator: func(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error) {
			return &knowledgemap.Generator{Root: root, Navigator: navigator, Head: head, Existing: existing}, nil
		},
	})
}

func waitRegenerateState(t *testing.T, service *Service, projectID, want string) RegenerateStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := service.RegenerateStatus(projectID)
		if status.State == want && status.FinishedAt != "" {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("regenerate status = %#v, want %s", status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func snapshotProjectDocs(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	projectDir := filepath.Join(root, "KnowledgeBase", "project")
	_ = filepath.Walk(projectDir, func(current string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(current)
		if readErr == nil {
			relative, _ := filepath.Rel(projectDir, current)
			snapshot[filepath.ToSlash(relative)] = string(data)
		}
		return nil
	})
	return snapshot
}

func assertNoStaging(t *testing.T, root string) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(root, "KnowledgeBase", ".map-staging-*"))
	if len(matches) > 0 {
		t.Fatalf("staging directories were not cleaned: %v", matches)
	}
}

type progressNavigator struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (n *progressNavigator) Generate(ctx context.Context, request knowledgemap.NavigationRequest) (knowledgemap.NavigationBundle, error) {
	if request.Progress != nil {
		request.Progress(knowledgemap.ProgressEvent{Phase: knowledgemap.PhaseGenerate, Message: "half done", Done: 1, Total: 2})
	}
	n.once.Do(func() { close(n.started) })
	select {
	case <-n.release:
	case <-ctx.Done():
		return knowledgemap.NavigationBundle{}, ctx.Err()
	}
	return regenBundle(regenNavigationPage), nil
}

func (n *progressNavigator) Rewrite(ctx context.Context, request knowledgemap.NavigationRequest, domain knowledgemap.Domain, staleIDs []string) (knowledgemap.NavigationBundle, error) {
	return n.Generate(ctx, request)
}

func TestRegenerateExposesProgress(t *testing.T) {
	root := newRegenerateProject(t)
	navigator := &progressNavigator{started: make(chan struct{}), release: make(chan struct{})}
	service := newRegenerateService(t, navigator, nil)
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p-progress", ProjectRoot: root}

	if _, err := service.RegenerateMap(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	select {
	case <-navigator.started:
	case <-time.After(10 * time.Second):
		t.Fatal("navigator never reported progress")
	}
	status := service.RegenerateStatus("p-progress")
	if status.State != "running" || status.Phase != knowledgemap.PhaseGenerate || status.Done != 1 || status.Total != 2 {
		t.Fatalf("running status = %#v", status)
	}
	close(navigator.release)
	done := waitRegenerateState(t, service, "p-progress", "done")
	if done.Phase != knowledgemap.PhaseDone || done.Total != 1 || done.Done != 1 {
		t.Fatalf("done status = %#v", done)
	}
}

func TestRegenerateKeepsMapWhenOutputShrinks(t *testing.T) {
	root := newRegenerateProject(t)
	for _, id := range []string{"alpha", "beta", "gamma"} {
		writeRepoFile(t, root, "KnowledgeBase/project/domains/"+id+"/index.md",
			"---\nmanagedBy: nexus-map\nid: "+id+"\ndescription: "+id+" domain\nnavigation:\n  - id: entry\n    title: Entry\n    status: fresh\n    basis: abc\n    targets:\n      - kind: source\n        path: src/a.go\n        symbol: A\n        hash: deadbeef\n---\n")
	}
	runGitForRegenerate(t, root, "add", "-A")
	runGitForRegenerate(t, root, "commit", "-m", "domains")

	model := &regenNavigator{}
	service := newRegenerateService(t, model, projectjobs.NewHistory(t.TempDir()))
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p-shrink", ProjectRoot: root}

	if _, err := service.RegenerateMap(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	status := waitRegenerateState(t, service, "p-shrink", "failed")
	if !strings.Contains(status.Message, "old map kept") {
		t.Fatalf("status = %#v", status)
	}
	for _, id := range []string{"alpha", "beta", "gamma"} {
		if _, err := os.Stat(filepath.Join(root, "KnowledgeBase", "project", "domains", id, "index.md")); err != nil {
			t.Fatalf("existing domain %s was removed: %v", id, err)
		}
	}
}

func TestRegenerateReplacesOldDocs(t *testing.T) {
	root := newRegenerateProject(t)
	model := &regenNavigator{}
	history := projectjobs.NewHistory(t.TempDir())
	service := newRegenerateService(t, model, history)
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p1", ProjectRoot: root}

	preview, err := service.ReplacePreview(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 1 || len(preview.Files) != 1 || preview.Files[0].Path != "KnowledgeBase/project/legacy.md" {
		t.Fatalf("replace preview = %#v", preview)
	}
	settingBefore, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "Setting.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	ref, err := service.RegenerateMap(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if ref.JobID == "" {
		t.Fatal("missing job id")
	}
	status := waitRegenerateState(t, service, "p1", "done")
	if !strings.Contains(status.Message, "replaced") {
		t.Fatalf("status = %#v", status)
	}

	projectDir := filepath.Join(root, "KnowledgeBase", "project")
	if _, err := os.Stat(filepath.Join(projectDir, "legacy.md")); !os.IsNotExist(err) {
		t.Fatalf("old narrative document was kept: %v", err)
	}
	domainData, err := os.ReadFile(filepath.Join(projectDir, "domains", "demo", "index.md"))
	if err != nil || !strings.Contains(string(domainData), "src/a.go") {
		t.Fatalf("new map missing: %v\n%s", err, domainData)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".gitkeep")); err != nil {
		t.Fatalf(".gitkeep missing: %v", err)
	}
	settingAfter, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "Setting.yaml"))
	if err != nil || string(settingBefore) != string(settingAfter) {
		t.Fatalf("Setting.yaml changed")
	}
	assertNoStaging(t, root)
	entries := history.List("p1")["regenerate"]
	if len(entries) != 1 || !entries[0].OK {
		t.Fatalf("regenerate history = %#v", entries)
	}
}

func TestRegenerateFailureKeepsOldDocs(t *testing.T) {
	cases := []struct {
		name      string
		navigator *regenNavigator
	}{
		{name: "openwiki-failure", navigator: &regenNavigator{errors: []error{errors.New("openwiki failure")}}},
		{name: "gate-rejects", navigator: &regenNavigator{pages: []string{`---
type: Domain
title: Demo
description: Demo
navigation:
  - title: Bad
    targets:
      - kind: source
        path: src/missing.go
        symbol: Missing
---
`}}},
		{name: "cancelled", navigator: &regenNavigator{blockAt: 1, blockUntilCancel: true, started: make(chan struct{})}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newRegenerateProject(t)
			before := snapshotProjectDocs(t, root)
			history := projectjobs.NewHistory(t.TempDir())
			service := newRegenerateService(t, testCase.navigator, history)
			t.Cleanup(func() { _ = service.Close() })
			if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); err != nil {
				t.Fatal(err)
			}
			if testCase.name == "cancelled" {
				select {
				case <-testCase.navigator.started:
				case <-time.After(5 * time.Second):
					t.Fatal("model was not called")
				}
				service.cancelRegenerate("p1")
			}
			status := waitRegenerateState(t, service, "p1", "failed")
			if status.Message == "" {
				t.Fatalf("failed status lacks a reason: %#v", status)
			}
			if after := snapshotProjectDocs(t, root); !sameSnapshot(before, after) {
				t.Fatalf("old documents changed on failure:\nbefore=%#v\nafter=%#v", before, after)
			}
			assertNoStaging(t, root)
			entries := history.List("p1")["regenerate"]
			if len(entries) != 1 || entries[0].OK || entries[0].Reason == "" {
				t.Fatalf("regenerate history = %#v", entries)
			}
		})
	}

	t.Run("replace-failure", func(t *testing.T) {
		root := newRegenerateProject(t)
		before := snapshotProjectDocs(t, root)
		model := &regenNavigator{}
		service := newRegenerateService(t, model, projectjobs.NewHistory(t.TempDir()))
		t.Cleanup(func() { _ = service.Close() })
		originalRename := regenerateRename
		regenerateRename = func(oldPath, newPath string) error {
			if strings.Contains(oldPath, ".map-staging-") {
				return errors.New("injected rename failure")
			}
			return originalRename(oldPath, newPath)
		}
		t.Cleanup(func() { regenerateRename = originalRename })
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
		waitRegenerateState(t, service, "p1", "failed")
		if after := snapshotProjectDocs(t, root); !sameSnapshot(before, after) {
			t.Fatalf("old documents changed after replace failure")
		}
		assertNoStaging(t, root)
	})
}

func sameSnapshot(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func TestRegenerateRefusals(t *testing.T) {
	t.Run("dirty-old-document", func(t *testing.T) {
		root := newRegenerateProject(t)
		writeRepoFile(t, root, "KnowledgeBase/project/legacy.md", "# Legacy\n\nUser edit.\n")
		service := newRegenerateService(t, &regenNavigator{}, nil)
		t.Cleanup(func() { _ = service.Close() })
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); !errors.Is(err, ErrRegenerateConflict) {
			t.Fatalf("dirty old document error = %v", err)
		}
	})

	t.Run("already-running", func(t *testing.T) {
		root := newRegenerateProject(t)
		model := &regenNavigator{blockAt: 1, blockUntilCancel: true, started: make(chan struct{})}
		service := newRegenerateService(t, model, nil)
		t.Cleanup(func() { _ = service.Close() })
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); !errors.Is(err, ErrRegenerateRunning) {
			t.Fatalf("second regenerate error = %v", err)
		}
		select {
		case <-model.started:
		case <-time.After(5 * time.Second):
			t.Fatal("model was not called")
		}
		service.cancelRegenerate("p1")
		waitRegenerateState(t, service, "p1", "failed")
	})

	t.Run("nexus-map-dirty-is-allowed", func(t *testing.T) {
		root := newRegenerateProject(t)
		writeRepoFile(t, root, "KnowledgeBase/project/domains/existing/index.md", "---\nmanagedBy: nexus-map\nid: existing\nnavigation: []\n---\n")
		service := newRegenerateService(t, &regenNavigator{}, nil)
		t.Cleanup(func() { _ = service.Close() })
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); err != nil {
			t.Fatalf("dirty nexus-map file must not block regeneration: %v", err)
		}
		waitRegenerateState(t, service, "p1", "done")
	})

	t.Run("user-edits-during-generation", func(t *testing.T) {
		root := newRegenerateProject(t)
		model := &regenNavigator{blockAt: 1, started: make(chan struct{}), release: make(chan struct{})}
		service := newRegenerateService(t, model, nil)
		t.Cleanup(func() { _ = service.Close() })
		if _, err := service.RegenerateMap(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-model.started:
		case <-time.After(5 * time.Second):
			t.Fatal("generation did not start")
		}
		writeRepoFile(t, root, "KnowledgeBase/project/legacy.md", "# Legacy\n\nEdited while generating.\n")
		close(model.release)
		status := waitRegenerateState(t, service, "p1", "failed")
		if !strings.Contains(status.Message, "uncommitted changes") {
			t.Fatalf("status message = %q", status.Message)
		}
		data, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "legacy.md"))
		if err != nil || !strings.Contains(string(data), "Edited while generating") {
			t.Fatalf("user edit was lost: %v\n%s", err, data)
		}
	})
}
