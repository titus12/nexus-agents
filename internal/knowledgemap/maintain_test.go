package knowledgemap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nexus-agents/internal/projectjobs"
)

func newMaintainProject(t *testing.T) string {
	t.Helper()
	root := initMapRepo(t)
	writeMapRepoFile(t, root, "src/f1.go", "package src\n\nfunc F1() {}\n")
	writeMapRepoFile(t, root, "src/f2.go", "package src\n\nfunc F2() {}\n")
	return root
}

func maintainValidator(root, head string) Validator {
	return Validator{Root: root, Head: head, Changes: gitChangesFor(root), RecentRenames: gitRecentRenamesFor(root)}
}

type pageNavigator struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	release chan struct{}
	once    sync.Once
	cancel  bool
	page    func(domain Domain) []byte
	err     error
}

func (n *pageNavigator) Generate(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
	return n.Rewrite(ctx, request, Domain{ID: "demo"}, nil)
}

func (n *pageNavigator) Rewrite(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error) {
	n.mu.Lock()
	n.calls++
	call := n.calls
	n.mu.Unlock()
	if call == 1 && n.started != nil {
		n.once.Do(func() { close(n.started) })
		if n.cancel {
			<-ctx.Done()
			return NavigationBundle{}, ctx.Err()
		}
		select {
		case <-n.release:
		case <-ctx.Done():
			return NavigationBundle{}, ctx.Err()
		}
	}
	if n.err != nil {
		return NavigationBundle{}, n.err
	}
	slug := domain.ID
	if slug == "" {
		slug = "demo"
	}
	return navBundle(slug, n.page(domain)), nil
}

func TestMaintainAfterCommit(t *testing.T) {
	root := newMaintainProject(t)
	f1Hash := hashOf(t, root, "src/f1.go")
	f2Hash := hashOf(t, root, "src/f2.go")
	base := commitMapRepo(t, root, "base")
	domain := Domain{ID: "demo", Description: "Demo", Entries: []Entry{
		{ID: "e1", Title: "Feature E1", Status: StatusFresh, Basis: base, Queries: []string{"e1marker"}, Targets: []Target{{Path: "src/f1.go", Symbol: "F1", Hash: f1Hash}}},
		{ID: "e2", Title: "Feature E2", Status: StatusFresh, Basis: base, Queries: []string{"e2marker"}, Targets: []Target{{Path: "src/f2.go", Symbol: "F2", Hash: f2Hash}}},
	}}
	if err := SaveDomain(root, domain, ""); err != nil {
		t.Fatal(err)
	}
	commitMapRepo(t, root, "map")

	if err := os.Remove(filepath.Join(root, "src", "f1.go")); err != nil {
		t.Fatal(err)
	}
	writeMapRepoFile(t, root, "src/f2.go", "package src\n\nfunc F2() { println(1) }\n")
	head := commitMapRepo(t, root, "change")

	navigator := &pageNavigator{page: func(Domain) []byte {
		return navigationPage("Demo", "Demo", navigationEntry("Feature E2", "src/f2.go", "F2", "entry point"))
	}}
	history := projectjobs.NewHistory(t.TempDir())
	var mu sync.Mutex
	var statuses []MaintainStatus
	deps := MaintainDeps{
		Validator: maintainValidator,
		Generator: func(root, head string, existing []Domain) (*Generator, error) {
			return &Generator{Root: root, Navigator: navigator, Head: head, Existing: existing}, nil
		},
		History: history,
		Status: func(projectID string, status MaintainStatus) {
			mu.Lock()
			statuses = append(statuses, status)
			mu.Unlock()
		},
	}
	job := MaintainMapJob(deps)
	if err := job(context.Background(), projectjobs.ProjectRef{ID: "p1", Root: root}, head); err != nil {
		t.Fatalf("maintain: %v", err)
	}
	domains, err := Load(root)
	if err != nil || len(domains) != 1 {
		t.Fatalf("domains = %#v err=%v", domains, err)
	}
	entries := domains[0].Entries
	if len(entries) != 1 || entries[0].ID != "e2" || entries[0].Status != StatusFresh || entries[0].Basis != head {
		t.Fatalf("entries after maintenance = %#v", entries)
	}
	entriesJSON, _ := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "domains", "demo", "index.md"))
	if strings.Contains(string(entriesJSON), "src/f1.go") {
		t.Fatalf("removed target still present in map:\n%s", entriesJSON)
	}
	mapHistory := history.List("p1")["map"]
	if len(mapHistory) != 1 || !mapHistory[0].OK || !strings.Contains(mapHistory[0].Summary, "repaired=") {
		t.Fatalf("map history = %#v", mapHistory)
	}
	mu.Lock()
	if len(statuses) != 1 || statuses[0].LastError != "" {
		t.Fatalf("maintenance status = %#v", statuses)
	}
	mu.Unlock()

	// A missing OpenWiki navigator must keep validating and marking entries stale.
	writeMapRepoFile(t, root, "src/f2.go", "package src\n\nfunc F2() { println(2) }\n")
	nextHead := commitMapRepo(t, root, "change-again")
	noGenerator := MaintainDeps{
		Validator: maintainValidator,
		Generator: func(root, head string, existing []Domain) (*Generator, error) {
			return nil, fmt.Errorf("%w: openwiki is not installed", ErrNavigatorNotConfigured)
		},
		History: projectjobs.NewHistory(t.TempDir()),
	}
	if err := MaintainMapJob(noGenerator)(context.Background(), projectjobs.ProjectRef{ID: "p1", Root: root}, nextHead); err != nil {
		t.Fatalf("maintenance without OpenWiki must not fail: %v", err)
	}
	domains, err = Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if domains[0].Entries[0].Status != StatusStale {
		t.Fatalf("entry not marked stale without a navigator: %#v", domains[0].Entries)
	}

	// At most 20 stale entries are rewritten per task; the rest stay stale.
	manyRoot := initMapRepo(t)
	writeMapRepoFile(t, manyRoot, "src/shared.go", "package src\n\nfunc Shared() {}\n")
	var manyEntries []Entry
	var responseEntries []string
	for index := 0; index < 25; index++ {
		id := fmt.Sprintf("e%02d", index)
		manyEntries = append(manyEntries, Entry{ID: id, Title: "Entry " + id, Status: StatusFresh, Basis: "old", Targets: []Target{{Path: "src/shared.go", Symbol: "Shared", Hash: "stale-hash"}}})
		if index < DefaultMaintainRewrites {
			responseEntries = append(responseEntries, navigationEntry("Entry "+id, "src/shared.go", "Shared", "entry point"))
		}
	}
	if err := SaveDomain(manyRoot, Domain{ID: "many", Description: "Many", Entries: manyEntries}, ""); err != nil {
		t.Fatal(err)
	}
	manyHead := commitMapRepo(t, manyRoot, "many")
	manyNavigator := &pageNavigator{page: func(Domain) []byte {
		return navigationPage("Many", "Many", responseEntries...)
	}}
	manyHistory := projectjobs.NewHistory(t.TempDir())
	manyDeps := MaintainDeps{
		Validator: func(root, head string) Validator { return Validator{Root: root, Head: head} },
		Generator: func(root, head string, existing []Domain) (*Generator, error) {
			return &Generator{Root: root, Navigator: manyNavigator, Head: head, Existing: existing}, nil
		},
		History: manyHistory,
	}
	if err := MaintainMapJob(manyDeps)(context.Background(), projectjobs.ProjectRef{ID: "p2", Root: manyRoot}, manyHead); err != nil {
		t.Fatal(err)
	}
	manyDomains, err := Load(manyRoot)
	if err != nil {
		t.Fatal(err)
	}
	fresh, stale := 0, 0
	for _, entry := range manyDomains[0].Entries {
		if entry.Status == StatusFresh {
			fresh++
		} else {
			stale++
		}
	}
	if fresh != DefaultMaintainRewrites || stale != 5 {
		t.Fatalf("fresh=%d stale=%d history=%#v", fresh, stale, manyHistory.List("p2")["map"])
	}
	manyMapHistory := manyHistory.List("p2")["map"]
	if len(manyMapHistory) != 1 || !strings.Contains(manyMapHistory[0].Reason, "deferred 5") {
		t.Fatalf("deferred rewrites not reported: %#v", manyMapHistory)
	}
}

func TestMaintainLatestCommit(t *testing.T) {
	root := newMaintainProject(t)
	f2Hash := hashOf(t, root, "src/f2.go")
	base := commitMapRepo(t, root, "base")
	domain := Domain{ID: "demo", Description: "Demo", Entries: []Entry{
		{ID: "e2", Title: "Feature E2", Status: StatusFresh, Basis: base, Queries: []string{"e2marker"}, Targets: []Target{{Path: "src/f2.go", Symbol: "F2", Hash: "wrong-" + f2Hash}}},
	}}
	if err := SaveDomain(root, domain, ""); err != nil {
		t.Fatal(err)
	}
	commitMapRepo(t, root, "map")

	navigator := &pageNavigator{
		started: make(chan struct{}),
		cancel:  true,
		page: func(Domain) []byte {
			return navigationPage("Demo", "Demo", navigationEntry("Feature E2", "src/f2.go", "F2", "entry point"))
		},
	}
	watcher := projectjobs.NewWatcher(projectjobs.WatcherOptions{
		Interval: 20 * time.Millisecond,
		StateDir: t.TempDir(),
	})
	job := MaintainMapJob(MaintainDeps{
		Validator: maintainValidator,
		Generator: func(root, head string, existing []Domain) (*Generator, error) {
			return &Generator{Root: root, Navigator: navigator, Head: head, Existing: existing}, nil
		},
	})
	watcher.Register(projectjobs.ProjectRef{ID: "p1", Root: root}, job)
	watcher.Start(context.Background())
	defer watcher.Stop()
	time.Sleep(50 * time.Millisecond)

	writeMapRepoFile(t, root, "src/f2.go", "package src\n\nfunc F2() { println(1) }\n")
	commitMapRepo(t, root, "c1")
	select {
	case <-navigator.started:
	case <-time.After(5 * time.Second):
		t.Fatal("maintenance did not start")
	}
	writeMapRepoFile(t, root, "src/f2.go", "package src\n\nfunc F2() { println(2) }\n")
	latest := commitMapRepo(t, root, "c2")

	deadline := time.Now().Add(15 * time.Second)
	for {
		domains, err := Load(root)
		if err == nil && len(domains) == 1 && len(domains[0].Entries) == 1 &&
			domains[0].Entries[0].Status == StatusFresh && domains[0].Entries[0].Basis == latest {
			break
		}
		if time.Now().After(deadline) {
			domains, _ := Load(root)
			t.Fatalf("final map did not follow the latest commit: %#v", domains)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMaintainSkipsLocallyEditedDomain(t *testing.T) {
	root := newMaintainProject(t)
	f2Hash := hashOf(t, root, "src/f2.go")
	base := commitMapRepo(t, root, "base")
	domain := Domain{ID: "demo", Description: "Demo", Entries: []Entry{
		{ID: "e2", Title: "Feature E2", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "src/f2.go", Symbol: "F2", Hash: "wrong-" + f2Hash}}},
	}}
	if err := SaveDomain(root, domain, ""); err != nil {
		t.Fatal(err)
	}
	commitMapRepo(t, root, "map")

	navigator := &pageNavigator{
		started: make(chan struct{}),
		release: make(chan struct{}),
		page: func(Domain) []byte {
			return navigationPage("Demo", "Demo", navigationEntry("Feature E2", "src/f2.go", "F2", "entry point"))
		},
	}
	history := projectjobs.NewHistory(t.TempDir())
	deps := MaintainDeps{
		Validator: maintainValidator,
		Generator: func(root, head string, existing []Domain) (*Generator, error) {
			return &Generator{Root: root, Navigator: navigator, Head: head, Existing: existing}, nil
		},
		History: history,
	}
	done := make(chan error, 1)
	go func() {
		done <- MaintainMapJob(deps)(context.Background(), projectjobs.ProjectRef{ID: "p1", Root: root}, base)
	}()
	select {
	case <-navigator.started:
	case <-time.After(5 * time.Second):
		t.Fatal("maintenance did not reach the rewrite phase")
	}
	mapPath := filepath.Join(root, "KnowledgeBase", "project", "domains", "demo", "index.md")
	currentData, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	userEdit := []byte(strings.Replace(string(currentData), "Demo", "User edited", 1))
	if err := os.WriteFile(mapPath, userEdit, 0o644); err != nil {
		t.Fatal(err)
	}
	close(navigator.release)
	if err := <-done; err != nil {
		t.Fatalf("maintenance with a local edit: %v", err)
	}
	after, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(userEdit) {
		t.Fatalf("locally edited domain was overwritten:\n%s", after)
	}
	entries := history.List("p1")["map"]
	if len(entries) != 1 || !strings.Contains(entries[0].Reason, "changed locally") {
		t.Fatalf("history = %#v", entries)
	}

	// The next run retries the skipped domain.
	retryNavigator := &pageNavigator{page: func(Domain) []byte {
		return navigationPage("Demo", "Demo", navigationEntry("Feature E2", "src/f2.go", "F2", "entry point"))
	}}
	retryDeps := deps
	retryDeps.Generator = func(root, head string, existing []Domain) (*Generator, error) {
		return &Generator{Root: root, Navigator: retryNavigator, Head: head, Existing: existing}, nil
	}
	if err := MaintainMapJob(retryDeps)(context.Background(), projectjobs.ProjectRef{ID: "p1", Root: root}, base); err != nil {
		t.Fatal(err)
	}
	domains, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || len(domains[0].Entries) != 1 || domains[0].Entries[0].Status != StatusFresh {
		t.Fatalf("retry did not rewrite the domain: %#v", domains)
	}
}
