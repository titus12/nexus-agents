package knowledgemap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type fakeNavigator struct {
	mu       sync.Mutex
	generate func(ctx context.Context, request NavigationRequest) (NavigationBundle, error)
	rewrite  func(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error)
	requests []NavigationRequest
}

func (f *fakeNavigator) Generate(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
	f.mu.Lock()
	f.requests = append(f.requests, request)
	generate := f.generate
	f.mu.Unlock()
	return generate(ctx, request)
}

func (f *fakeNavigator) Rewrite(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error) {
	f.mu.Lock()
	f.requests = append(f.requests, request)
	rewrite := f.rewrite
	f.mu.Unlock()
	if rewrite != nil {
		return rewrite(ctx, request, domain, staleIDs)
	}
	return f.Generate(ctx, request)
}

func navigationPage(title, description string, entries ...string) []byte {
	return []byte("---\ntype: Domain\ntitle: " + title + "\ndescription: " + description + "\nnavigation:\n" + strings.Join(entries, "\n") + "\n---\n")
}

func navigationEntry(title, path, symbol, purpose string) string {
	block := "  - title: " + title + "\n" +
		"    queries: [" + title + "]\n" +
		"    searchText: [" + title + " search]\n" +
		"    targets:\n" +
		"      - kind: source\n" +
		"        path: " + path + "\n"
	if symbol != "" {
		block += "        symbol: " + symbol + "\n"
	}
	block += "        purpose: " + purpose
	return block
}

func navBundle(slug string, page []byte) NavigationBundle {
	return NavigationBundle{Files: map[string][]byte{"KnowledgeBase/project/domains/" + slug + "/index.md": page}}
}

func hashOf(t *testing.T, root, relative string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeGeneratorProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"src/app.go":            "package src\n\nfunc Apply() {}\n",
		"src/other.go":          "package src\n\nfunc Other() {}\n",
		"src/a.go":              "package src\n\nfunc A() {}\n",
		"src/b.go":              "package src\n\nfunc B() {}\n",
		"src/c.go":              "package src\n\nfunc C() {}\n",
		"src/d.go":              "package src\n\nfunc D() {}\n",
		"src/e.go":              "package src\n\nfunc E() {}\n",
		"Packages/com/Lib.cs":   "public class Lib { public void Run() {} }\n",
		"KnowledgeBase/x.md":    "# excluded\n",
		"graphify-out/graph.md": "# excluded\n",
	} {
		writeMapRepoFile(t, root, name, content)
	}
	return root
}

func TestGate(t *testing.T) {
	root := writeGeneratorProject(t)
	writeMapRepoFile(t, root, ".claude/rules/knowledge-retrieval.md", "# Knowledge Retrieval\n\nRule text.\n")
	appHash := hashOf(t, root, "src/app.go")
	original := Domain{ID: "rewrite", Revision: "rev", Entries: []Entry{{
		ID: "e1", Title: "Old entry", Status: StatusStale, Basis: "c1",
		Targets: []Target{{Path: "src/app.go", Symbol: "Apply", Hash: appHash}},
	}}}
	snapshot := original

	pages := []struct {
		name    string
		page    []byte
		wantErr bool
	}{
		{name: "legal", page: navigationPage("Rewrite", "Example", navigationEntry("Apply flow", "src/app.go", "Apply", "Start here"))},
		{name: "missing-path", page: navigationPage("Rewrite", "Example", navigationEntry("Missing", "src/missing.go", "Apply", "x")), wantErr: true},
		{name: "missing-symbol", page: navigationPage("Rewrite", "Example", navigationEntry("Missing symbol", "src/app.go", "MissingSymbol", "x")), wantErr: true},
		{name: "outside", page: navigationPage("Rewrite", "Example", navigationEntry("Outside", "../outside.go", "Apply", "x")), wantErr: true},
		{name: "excluded", page: navigationPage("Rewrite", "Example", navigationEntry("Package", "Packages/com/Lib.cs", "Run", "x")), wantErr: true},
		{name: "title-as-symbol", page: navigationPage("Rewrite", "Example", navigationEntry("Document", "src/app.go", "Knowledge Retrieval", "rule"))},
	}
	generator := &Generator{Root: root, Head: "head-1", Existing: []Domain{original}, Navigator: &fakeNavigator{}}
	for _, testCase := range pages {
		t.Run(testCase.name, func(t *testing.T) {
			generator.Navigator = &fakeNavigator{rewrite: func(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error) {
				return navBundle("rewrite", testCase.page), nil
			}}
			rewritten, err := generator.RewriteEntries(context.Background(), original, []string{"e1"})
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("invalid output was accepted: %#v", rewritten)
				}
				if !reflect.DeepEqual(original, snapshot) {
					t.Fatalf("rejected rewrite mutated the original domain")
				}
				return
			}
			if err != nil {
				t.Fatalf("legal rewrite: %v", err)
			}
			if len(rewritten.Entries) != 1 || rewritten.Entries[0].Status != StatusFresh ||
				rewritten.Entries[0].Basis != "head-1" || rewritten.Entries[0].Targets[0].Hash != appHash {
				t.Fatalf("rewritten entry = %#v", rewritten.Entries)
			}
			if testCase.name == "title-as-symbol" && rewritten.Entries[0].Targets[0].Symbol != "" {
				t.Fatalf("title phrase was kept as a symbol: %#v", rewritten.Entries[0])
			}
			if err := Gate(root, rewritten, nil, DefaultEntryCap); err != nil {
				t.Fatalf("legal output was rejected: %v", err)
			}
		})
	}
}

func TestGenerateNoSynonymDomain(t *testing.T) {
	root := writeGeneratorProject(t)
	existing := Domain{ID: "client-authentication", Description: "Client auth", Entries: []Entry{{
		ID: "login", Title: "Login flow", Status: StatusFresh, Basis: "c1",
		Targets: []Target{{Path: "src/a.go", Symbol: "A"}, {Path: "src/b.go", Symbol: "B"}, {Path: "src/c.go", Symbol: "C"}},
	}}}
	if err := SaveDomain(root, existing, ""); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil || len(loaded) != 1 {
		t.Fatalf("load existing = %#v err=%v", loaded, err)
	}
	existing = loaded[0]

	mergedPage := navigationPage("Client session auth", "Session auth",
		navigationEntry("Session flow", "src/a.go", "A", "a"),
		navigationEntry("Session flow 2", "src/b.go", "B", "b"),
		navigationEntry("Session flow 3", "src/d.go", "D", "d"),
	)
	freshPage := navigationPage("Metrics", "Metrics", navigationEntry("Metrics flow", "src/e.go", "E", "e"))
	model := &fakeNavigator{}
	generator := &Generator{Root: root, Head: "h", Navigator: model, Existing: loaded}

	model.generate = func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
		return navBundle("client-session-auth", mergedPage), nil
	}
	generated, err := generator.GenerateDomains(context.Background(), []DomainRef{{ID: existing.ID, Description: existing.Description}})
	if err != nil {
		t.Fatal(err)
	}
	if len(generated) != 1 || generated[0].ID != "client-authentication" {
		t.Fatalf("overlapping domain was not merged: %#v", generated)
	}
	if err := SaveDomain(root, generated[0], existing.Revision); err != nil {
		t.Fatal(err)
	}
	domains, err := Load(root)
	if err != nil || len(domains) != 1 {
		t.Fatalf("domain count after merge = %d err=%v", len(domains), err)
	}

	generator.Existing = domains
	model.generate = func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
		return navBundle("metrics", freshPage), nil
	}
	fresh, err := generator.GenerateDomains(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh) != 1 || fresh[0].ID != "metrics" {
		t.Fatalf("non-overlapping domain = %#v", fresh)
	}
	if err := SaveDomain(root, fresh[0], ""); err != nil {
		t.Fatal(err)
	}
	domains, err = Load(root)
	if err != nil || len(domains) != 2 {
		t.Fatalf("domain count after new domain = %d err=%v", len(domains), err)
	}
}

func TestGateEntryCap(t *testing.T) {
	root := writeGeneratorProject(t)
	entries := make([]string, 0, 12)
	for index := 0; index < 12; index++ {
		entries = append(entries, navigationEntry(fmt.Sprintf("Entry %d", index), "src/app.go", "Apply", "x"))
	}
	navigator := &fakeNavigator{generate: func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
		return navBundle("capped", navigationPage("Capped", "Capped", entries...)), nil
	}}
	generator := &Generator{Root: root, Head: "h", Navigator: navigator}
	domains, err := generator.GenerateDomains(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || len(domains[0].Entries) != DefaultEntryCap {
		t.Fatalf("entries = %#v", domains)
	}
	if domains[0].Entries[0].ID != "entry-0" || domains[0].Entries[DefaultEntryCap-1].ID != "entry-7" {
		t.Fatalf("kept entries = %#v", domains[0].Entries)
	}
	if !strings.Contains(strings.Join(generator.Warnings, "\n"), "dropped 4") {
		t.Fatalf("warnings = %#v", generator.Warnings)
	}
}

func TestGenerateDropsInvalidModelTargets(t *testing.T) {
	root := writeGeneratorProject(t)
	writeMapRepoFile(t, root, ".claude/rules/knowledge-retrieval.md", "# Knowledge Retrieval\n\nRule text.\n")
	page := navigationPage("Demo", "Demo",
		navigationEntry("Doc entry", ".claude/rules/knowledge-retrieval.md", "Knowledge Retrieval", "rule"),
		navigationEntry("Bad entry", "src/app.go", "MissingSymbol", "bad"),
		navigationEntry("Good entry", "src/app.go", "Apply", "good"),
	)
	navigator := &fakeNavigator{generate: func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
		return navBundle("demo", page), nil
	}}
	generator := &Generator{Root: root, Head: "h", Navigator: navigator}
	domains, err := generator.GenerateDomains(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || len(domains[0].Entries) != 2 {
		t.Fatalf("entries = %#v", domains)
	}
	if domains[0].Entries[0].Targets[0].Symbol != "" || domains[0].Entries[1].ID != "good-entry" {
		t.Fatalf("entries = %#v", domains[0].Entries)
	}
	if len(generator.Warnings) == 0 {
		t.Fatalf("invalid model targets were not reported")
	}
}

func TestGeneratorSendsConfiguredLanguage(t *testing.T) {
	root := writeGeneratorProject(t)
	page := navigationPage("Demo", "Demo", navigationEntry("Good entry", "src/app.go", "Apply", "good"))
	cases := []struct {
		name     string
		language string
		want     string
	}{
		{name: "default", language: "", want: DefaultLanguage},
		{name: "configured", language: "en-US", want: "en-US"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			navigator := &fakeNavigator{generate: func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
				return navBundle("demo", page), nil
			}}
			generator := &Generator{Root: root, Head: "h", Navigator: navigator, Language: tc.language}
			if _, err := generator.GenerateDomains(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			if len(navigator.requests) != 1 || navigator.requests[0].Language != tc.want {
				t.Fatalf("request language = %#v, want %q", navigator.requests, tc.want)
			}
		})
	}
}

func TestGeneratorLanguageFallsBackToChinese(t *testing.T) {
	if got := (&Generator{}).language(); got != DefaultLanguage {
		t.Fatalf("empty language = %q", got)
	}
	if got := (&Generator{Language: "  en-US  "}).language(); got != "en-US" {
		t.Fatalf("configured language = %q", got)
	}
}

func TestGenerateReportsProgress(t *testing.T) {
	root := writeGeneratorProject(t)
	page := navigationPage("Demo", "Demo", navigationEntry("Good entry", "src/app.go", "Apply", "good"))
	navigator := &fakeNavigator{generate: func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
		if request.Progress != nil {
			request.Progress(ProgressEvent{Phase: PhaseGenerate, Message: "half done", Done: 1, Total: 2})
		}
		return navBundle("demo", page), nil
	}}
	var events []ProgressEvent
	generator := &Generator{
		Root:      root,
		Head:      "h",
		Navigator: navigator,
		Progress:  func(event ProgressEvent) { events = append(events, event) },
	}
	if _, err := generator.GenerateDomains(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	phases := make([]string, 0, len(events))
	for _, event := range events {
		phases = append(phases, event.Phase)
	}
	for _, want := range []string{PhaseScan, PhaseGenerate, PhaseConvert} {
		found := false
		for _, phase := range phases {
			if phase == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("phase %q missing from %v", want, phases)
		}
	}
	last := events[len(events)-1]
	if last.Phase != PhaseConvert || last.Done != 1 || last.Total != 1 {
		t.Fatalf("final progress event = %#v", last)
	}
	if len(navigator.requests) != 1 || navigator.requests[0].Progress == nil {
		t.Fatalf("navigator did not receive a progress callback")
	}
}

func TestNavigatorNotConfigured(t *testing.T) {
	root := writeGeneratorProject(t)
	writeMapRepoFile(t, root, "KnowledgeBase/project/domains/x/index.md", "---\nmanagedBy: nexus-map\nid: x\nnavigation: []\n---\n")
	before, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "domains", "x", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	generator := &Generator{Root: root, Head: "h", Navigator: &fakeNavigator{
		generate: func(ctx context.Context, request NavigationRequest) (NavigationBundle, error) {
			return NavigationBundle{}, ErrNavigatorNotConfigured
		},
	}}
	if _, err := generator.GenerateDomains(context.Background(), nil); !errors.Is(err, ErrNavigatorNotConfigured) {
		t.Fatalf("error = %v", err)
	}
	after, err := os.ReadFile(filepath.Join(root, "KnowledgeBase", "project", "domains", "x", "index.md"))
	if err != nil || string(before) != string(after) {
		t.Fatalf("map bytes changed")
	}
}
