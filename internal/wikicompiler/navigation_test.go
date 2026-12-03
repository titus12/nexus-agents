package wikicompiler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNavigationInstructionsAskForSearchTextInProjectLanguage(t *testing.T) {
	prompt := navigationInstructions(CompileInput{Language: "zh-CN", ScanManifest: []string{"src/a.go"}})
	for _, want := range []string{
		"common queries and searchText in zh-CN",
		"Keep code identifiers, symbols and paths in their original form",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("navigation prompt missing %q", want)
		}
	}
}

func TestRenderedNavigationTitleIsDistinctAndRelocatable(t *testing.T) {
	entries := []Entry{{
		Title:   "Sign in",
		Queries: []string{"client login"},
		Targets: []Target{{Kind: "source", Path: "auth.go", Symbol: "Authenticate"}},
	}}
	page, err := renderNavigationPage("KnowledgeBase/project/domains/client-session-auth/index.md", "Client Session Authentication", "Routes client login", entries, true)
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, ok := ParseFrontmatter(string(page))
	if !ok || metadata.Title != "Client Session Authentication — Source Navigation" {
		t.Fatalf("navigation title = %q, parsed = %v", metadata.Title, ok)
	}

	relocated, err := RelocateNavigationPage(page, "KnowledgeBase/project/domains/client-session-auth-source-navigation/index.md")
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, ok = ParseFrontmatter(string(relocated))
	if !ok || metadata.Title != "Client Session Authentication — Source Navigation" || metadata.Resource != "KnowledgeBase/project/domains/client-session-auth-source-navigation/index.md" {
		t.Fatalf("relocated navigation metadata = %+v, parsed = %v", metadata, ok)
	}
}

func TestOpenWikiNavigationDoesNotRequireLegacyProseAndRepairsExactRename(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "events.go", "package events\nfunc Report() {}\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	page := `---
type: Domain
title: 事件上报
navigation:
  - title: 事件上报
    queries: [事件投递]
    targets:
      - kind: source
        path: events.go
        symbol: Report
        purpose: 查看上报入口
---
Legacy-style prose that must not appear in the rendered directory.
`
	repairSeen := false
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		model := slices.Index(args, "--modelId")
		if model < 0 || model+1 >= len(args) || args[model+1] != "gpt-6-luna" {
			return CommandResult{}, fmt.Errorf("requested model missing from %v", args)
		}
		instructions, err := os.ReadFile(filepath.Join(directory, "openwiki", "INSTRUCTIONS.md"))
		if err != nil {
			return CommandResult{}, err
		}
		switch prompt := args[len(args)-1]; {
		case strings.Contains(prompt, "Plan navigation"):
			if !strings.Contains(string(instructions), "Step 1") || strings.Contains(string(instructions), "Step 2") {
				return CommandResult{}, fmt.Errorf("planner received the writer contract")
			}
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"events","title":"事件上报","summary":"Find the report entrypoint","paths":["events.go"]}]}`)
		case strings.Contains(prompt, "Write only the navigation frontmatter"):
			if !strings.Contains(string(instructions), "Step 2") || strings.Contains(string(instructions), "PLAN.json") {
				return CommandResult{}, fmt.Errorf("writer received the planner contract")
			}
			writeFile(t, directory, "openwiki/domains/events/domain.md", strings.Replace(page, "symbol: Report", "symbol: Invented", 1))
		case strings.Contains(prompt, "symbol \"Invented\" was not found"):
			repairSeen = true
			writeFile(t, directory, "openwiki/domains/events/domain.md", page)
		default:
			return CommandResult{}, fmt.Errorf("unexpected prompt: %s", prompt)
		}
		return CommandResult{}, nil
	})
	provider := NewOpenWiki()
	provider.Runner = runner
	provider.DomainConcurrency = 1
	bundle, err := provider.Initialize(context.Background(), CompileInput{
		Navigation: true, Model: "gpt-6-luna", ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"events.go"}, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	destination := ProjectDirectory + "/events/index.md"
	content := bundle.Files[destination]
	entries, err := ParsePage(content)
	if !repairSeen || !bundle.Navigation || strings.Contains(string(content), "Legacy-style prose") || len(entries) != 1 || entries[0].Targets[0].Symbol != "Report" {
		t.Fatalf("unexpected generated page %s", content)
	}
	repaired, present, err := RepairNavigationRenames(bundle.Files, "KnowledgeBase/project", map[string]string{"events.go": "reports.go"})
	if err != nil || !present {
		t.Fatalf("repair = %v, %v", present, err)
	}
	entries, err = ParsePage(repaired[destination])
	if err != nil || entries[0].Targets[0].Path != "reports.go" || entries[0].Targets[0].Symbol != "Report" {
		t.Fatalf("renamed navigation = %+v, %v", entries, err)
	}
}

func TestNavigationPlanRejectsUnlistedPathsAndUnknownFields(t *testing.T) {
	for _, data := range []string{
		`{"domains":[{"slug":"events","title":"Events","summary":"Find source","paths":["Events.go"]}]}`,
		`{"domains":[{"slug":"events","title":"Events","summary":"Find source","paths":["events.go"],"kind":"invented"}]}`,
	} {
		if _, err := parseNavigationPlan([]byte(data), []string{"events.go"}); err == nil {
			t.Fatalf("invalid plan accepted: %s", data)
		}
	}
}

func TestNavigationPlanDropsInventedPathButKeepsDomain(t *testing.T) {
	data := `{"domains":[{"slug":"events","title":"Events","summary":"Find source","paths":["events.go","events_login.go"]}]}`
	plan, err := parseNavigationPlan([]byte(data), []string{"events.go"})
	if err != nil {
		t.Fatalf("one invented path should not fail the plan: %v", err)
	}
	if len(plan.Domains) != 1 || len(plan.Domains[0].Paths) != 1 || plan.Domains[0].Paths[0] != "events.go" {
		t.Fatalf("plan = %#v", plan)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "events_login.go") {
		t.Fatalf("warnings = %#v", plan.Warnings)
	}
}

func TestNavigationPlanDropsDomainWithoutManifestPaths(t *testing.T) {
	data := `{"domains":[{"slug":"events","title":"Events","summary":"Find source","paths":["events.go"]},{"slug":"ghost","title":"Ghost","summary":"Invented","paths":["ghost.go"]}]}`
	plan, err := parseNavigationPlan([]byte(data), []string{"events.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Domains) != 1 || plan.Domains[0].Slug != "events" {
		t.Fatalf("plan = %#v", plan)
	}
	if len(plan.Warnings) != 2 || !strings.Contains(plan.Warnings[1], "ghost") {
		t.Fatalf("warnings = %#v", plan.Warnings)
	}
}

// The map used to stop at 12 Domains. A large project can legitimately have
// more distinct capabilities, so every verified capability must survive parsing.
func TestNavigationPlanAcceptsEveryVerifiedCapability(t *testing.T) {
	const count = 30
	planned := make([]string, 0, count)
	manifest := make([]string, 0, count)
	for index := 0; index < count; index++ {
		planned = append(planned, fmt.Sprintf(`{"slug":"capability-%d","title":"Capability %d","summary":"Find source","paths":["file-%d.go"]}`, index, index, index))
		manifest = append(manifest, fmt.Sprintf("file-%d.go", index))
	}
	plan, err := parseNavigationPlan([]byte(`{"domains":[`+strings.Join(planned, ",")+`]}`), manifest)
	if err != nil {
		t.Fatalf("parseNavigationPlan() error = %v, want an open-ended plan", err)
	}
	if len(plan.Domains) != count {
		t.Fatalf("plan kept %d of %d Domains", len(plan.Domains), count)
	}
}

func TestNavigationPlanInstructionsDoNotCapDomainCount(t *testing.T) {
	prompt := navigationPlanInstructions(CompileInput{ScanManifest: []string{"events.go"}})
	if strings.Contains(prompt, "Choose 1–") || strings.Contains(prompt, "between 3 and") {
		t.Fatalf("prompt still caps the number of Domains:\n%s", prompt)
	}
	if !strings.Contains(prompt, "no fixed count") {
		t.Fatalf("prompt does not say the Domain count is open:\n%s", prompt)
	}
}

func TestNavigationPlanKeepsExistingDomainSlug(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "events.go", "package events\nfunc Report() {}\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	var plannerInstructions string
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		prompt := args[len(args)-1]
		switch {
		case strings.Contains(prompt, "Plan navigation"):
			data, err := os.ReadFile(filepath.Join(directory, "openwiki", "INSTRUCTIONS.md"))
			if err != nil {
				return CommandResult{}, err
			}
			plannerInstructions = string(data)
			// The planner ignores the reuse instruction and rewords the slug.
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"event-reporting","title":"事件上报","summary":"Find the report entrypoint","paths":["events.go"]}]}`)
		case strings.Contains(prompt, "Write only the navigation frontmatter"):
			if !strings.Contains(prompt, "/domains/events/domain.md") {
				return CommandResult{}, fmt.Errorf("planner dropped the existing slug: %s", prompt)
			}
			writeFile(t, directory, "openwiki/domains/events/domain.md", string(existingNavigationPage("事件上报", "events.go")))
		default:
			return CommandResult{}, fmt.Errorf("unexpected prompt: %s", prompt)
		}
		return CommandResult{}, nil
	})
	provider := NewOpenWiki()
	provider.Runner = runner
	provider.DomainConcurrency = 1
	bundle, err := provider.Initialize(context.Background(), CompileInput{
		Navigation: true, ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"events.go"}, Timeout: time.Minute,
		ExistingKnowledge: map[string][]byte{
			"KnowledgeBase/project/domains/events/index.md": existingNavigationPage("事件上报", "events.go"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plannerInstructions, "`events`") {
		t.Fatalf("plan instructions do not list the existing slug:\n%s", plannerInstructions)
	}
	if _, ok := bundle.Files[ProjectDirectory+"/events/index.md"]; !ok {
		t.Fatalf("the existing Domain slug did not survive regeneration: %v", bundle.Paths)
	}
	if len(bundle.Warnings) == 0 || !strings.Contains(strings.Join(bundle.Warnings, "\n"), "event-reporting") {
		t.Fatalf("the reused slug should be reported, warnings = %#v", bundle.Warnings)
	}
}

func TestOpenWikiCompactsOversizedNavigationWithoutModelRepair(t *testing.T) {
	project := initRepository(t)
	const sourcePath = "events.go"
	var source, draft strings.Builder
	source.WriteString("package events\n")
	draft.WriteString("---\ntype: Domain\ntitle: Events\nnavigation:\n")
	for entry := range 6 {
		fmt.Fprintf(&draft, "  - title: Question %d\n    queries: [phrase %d]\n    targets:\n", entry, entry)
		for rank := range 7 {
			symbol := fmt.Sprintf("Report%d%d", entry, rank)
			fmt.Fprintf(&source, "func %s() {}\n", symbol)
			fmt.Fprintf(&draft, "      - kind: source\n        path: %s\n        symbol: %s\n        purpose: %s\n", sourcePath, symbol, strings.Repeat("事件上报", 20))
		}
	}
	draft.WriteString("---\n")
	if _, err := ParsePage([]byte(draft.String())); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("fixture should exceed the published size limit: %v", err)
	}
	writeFile(t, project, sourcePath, source.String())
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	provider := NewOpenWiki()
	provider.Runner = funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		switch prompt := args[len(args)-1]; {
		case strings.Contains(prompt, "Plan navigation"):
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"events","title":"Events","summary":"Find report entrypoints","paths":["events.go"]}]}`)
		case strings.Contains(prompt, "Write only the navigation frontmatter"):
			writeFile(t, directory, "openwiki/domains/events/domain.md", draft.String())
		default:
			return CommandResult{}, fmt.Errorf("oversized draft unexpectedly required another model call: %s", prompt)
		}
		return CommandResult{}, nil
	})
	bundle, err := provider.Initialize(context.Background(), CompileInput{
		Navigation: true, ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{sourcePath}, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	AnnotateProvenance(bundle.Files, strings.Repeat("a", 40), "0.3.3")
	entries, err := ParsePage(bundle.Files[ProjectDirectory+"/events/index.md"])
	if err != nil || len(entries) != 6 {
		t.Fatalf("expected six compacted entries after adding provenance, got %d, %v", len(entries), err)
	}
	for i, entry := range entries {
		if want := fmt.Sprintf("Report%d0", i); entry.Targets[0].Symbol != want {
			t.Fatalf("question %d first target = %s, want %s", i, entry.Targets[0].Symbol, want)
		}
	}
}
