package wikicompiler

import (
	"strings"
	"testing"
)

func existingNavigationPage(title, source string) []byte {
	return []byte("---\ntype: Domain\ntitle: " + title + "\ndescription: " + title +
		"\nnavigation:\n  - title: " + title + "\n    targets:\n      - kind: source\n        path: " + source + "\n---\n")
}

func TestExistingDomainsReadSlugsTitlesAndSources(t *testing.T) {
	domains := existingDomains(CompileInput{
		KnowledgeRoot: "KnowledgeBase/project",
		ExistingKnowledge: map[string][]byte{
			"KnowledgeBase/project/domains/events/index.md":  existingNavigationPage("事件上报", "events.go"),
			"KnowledgeBase/project/domains/billing/index.md": existingNavigationPage("计费", "billing.go"),
			"KnowledgeBase/project/domains/events/notes.md":  []byte("not a domain index"),
		},
	})
	if len(domains) != 2 || domains[0].Slug != "billing" || domains[1].Slug != "events" {
		t.Fatalf("domains = %#v", domains)
	}
	if domains[1].Title != "事件上报" || len(domains[1].Sources) != 1 || domains[1].Sources[0] != "events.go" {
		t.Fatalf("events = %#v", domains[1])
	}
}

func TestExistingDomainsPreferDeclaredSourcePaths(t *testing.T) {
	data := []byte("---\ntype: Domain\ntitle: 事件上报\nsourcePaths: [events.go, events_test.go]\n---\n")
	domains := existingDomains(CompileInput{
		KnowledgeRoot:     "KnowledgeBase/project",
		ExistingKnowledge: map[string][]byte{"KnowledgeBase/project/domains/events/index.md": data},
	})
	if len(domains) != 1 {
		t.Fatalf("domains = %#v", domains)
	}
	if got := strings.Join(domains[0].Sources, ","); got != "events.go,events_test.go" {
		t.Fatalf("sources = %q", got)
	}
}

func TestStabilizePlanSlugsReusesExistingIdentity(t *testing.T) {
	existing := []existingDomain{
		{Slug: "billing", Title: "计费", Sources: []string{"billing.go"}},
		{Slug: "events", Title: "事件上报", Sources: []string{"events.go", "events_store.go", "events_test.go"}},
	}
	cases := []struct {
		name  string
		slug  string
		paths []string
		want  string
	}{
		{name: "reworded capability keeps the existing slug", slug: "event-reporting", paths: []string{"events.go", "events_test.go"}, want: "events"},
		{name: "existing slug is untouched", slug: "billing", paths: []string{"billing.go"}, want: "billing"},
		{name: "new capability keeps its planned slug", slug: "reporting", paths: []string{"reports.go"}, want: "reporting"},
		{name: "weak overlap keeps the planned slug", slug: "event-reporting", paths: []string{"events.go", "reports.go", "routes.go"}, want: "event-reporting"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			plan := stabilizePlanSlugs(domainPlan{Domains: []plannedDomain{{Slug: test.slug, Paths: test.paths}}}, existing, nil)
			if len(plan.Domains) != 1 || plan.Domains[0].Slug != test.want {
				t.Fatalf("plan = %#v", plan)
			}
			if test.want != test.slug && len(plan.Warnings) != 1 {
				t.Fatalf("a reused slug should be reported, warnings = %#v", plan.Warnings)
			}
		})
	}
}

func TestStabilizePlanSlugsFollowsRenamedSources(t *testing.T) {
	existing := []existingDomain{{Slug: "events", Sources: []string{"old_events.go", "events_test.go"}}}
	plan := stabilizePlanSlugs(
		domainPlan{Domains: []plannedDomain{{Slug: "event-reporting", Paths: []string{"events.go", "events_test.go"}}}},
		existing,
		[]SourcePathChange{{From: "old_events.go", To: "events.go"}},
	)
	if plan.Domains[0].Slug != "events" {
		t.Fatalf("a renamed source must still match its Domain, plan = %#v", plan)
	}
}

func TestStabilizePlanSlugsNeverStealsAClaimedSlug(t *testing.T) {
	existing := []existingDomain{
		{Slug: "billing", Sources: []string{"billing.go"}},
		{Slug: "events", Sources: []string{"events.go", "events_test.go"}},
	}
	plan := stabilizePlanSlugs(domainPlan{Domains: []plannedDomain{
		{Slug: "event-reporting", Paths: []string{"events.go", "events_test.go"}},
		{Slug: "events", Paths: []string{"events.go", "events_test.go"}},
	}}, existing, nil)
	slugs := []string{plan.Domains[0].Slug, plan.Domains[1].Slug}
	if len(plan.Domains) != 2 || slugs[0] == slugs[1] || slugs[1] != "events" {
		t.Fatalf("a planned Domain must keep its own slug, plan = %#v", plan)
	}
	if plan.Domains[0].Slug != "event-reporting" {
		t.Fatalf("the claimed slug was reused twice, plan = %#v", plan)
	}
}

func TestPlanPromptsListExistingDomainSlugs(t *testing.T) {
	existing := []existingDomain{{Slug: "events", Title: "事件上报", Sources: []string{"events.go", "events_store.go"}}}
	prompt := planPrompt(existing)
	if !strings.Contains(prompt, "`events`") || !strings.Contains(prompt, "事件上报") || !strings.Contains(prompt, "events.go") {
		t.Fatalf("plan prompt does not list the existing Domain:\n%s", prompt)
	}
	if strings.Contains(planPrompt(nil), "Existing Domains") {
		t.Fatal("a project without Domains must not get an empty Existing Domains section")
	}
	instructions := navigationPlanInstructions(CompileInput{
		Navigation: true, KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"events.go"},
		ExistingKnowledge: map[string][]byte{"KnowledgeBase/project/domains/events/index.md": existingNavigationPage("事件上报", "events.go")},
	})
	if !strings.Contains(instructions, "`events`") {
		t.Fatalf("navigation plan instructions do not list the existing Domain:\n%s", instructions)
	}
}
