package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanSkillCopiesDeduplicatesAcrossClientsAndDetectsDrift(t *testing.T) {
	root := t.TempDir()
	templateRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	reviewSkill := "---\nname: review-feedback\ndescription: Handle code review comments.\n---\n\n# Review Feedback\n"
	writeTestFile(t, templateRoot, ".claude/skills/review-feedback/SKILL.md", reviewSkill)
	writeTestFile(t, root, ".claude/skills/review-feedback/SKILL.md", reviewSkill)
	writeTestFile(t, root, ".agents/skills/review-feedback/SKILL.md", reviewSkill)

	writeTestFile(t, root, ".claude/skills/custom-skill/SKILL.md", "---\nname: custom-skill\ndescription: Custom v2.\n---\n\n# V2\n")
	writeTestFile(t, root, ".agents/skills/custom-skill/SKILL.md", "---\nname: custom-skill\ndescription: Custom v1.\n---\n\n# V1\n")

	library := TemplateLibrary{
		Skills: []TemplateItem{{
			ID:      "review-feedback",
			Kind:    "skill",
			Name:    "review-feedback",
			Version: 1,
			Entry:   filepath.Join(templateRoot, ".claude/skills/review-feedback/SKILL.md"),
			Files:   []string{filepath.Join(templateRoot, ".claude/skills/review-feedback/SKILL.md")},
		}},
	}

	copies, err := ScanProjectConfigSet(root, library)
	if err != nil {
		t.Fatalf("scan project: %v", err)
	}
	if len(copies) != 2 {
		t.Fatalf("expected 2 deduplicated skills (not 4), got %d: %#v", len(copies), copies)
	}

	review := assertProjectCopy(t, copies, "skill", "review-feedback", "synced", ".claude/skills/review-feedback/SKILL.md")
	if review.Ownership != OwnershipNexusManaged {
		t.Fatalf("expected review-feedback ownership %q, got %q", OwnershipNexusManaged, review.Ownership)
	}
	if len(review.Projections) != 2 {
		t.Fatalf("expected 2 client projections for review-feedback, got %#v", review.Projections)
	}
	if review.Projections[0].Status != "synced" || review.Projections[1].Status != "synced" {
		t.Fatalf("expected both projections synced, got %#v", review.Projections)
	}

	custom := assertProjectCopy(t, copies, "skill", "custom-skill", "detached", ".claude/skills/custom-skill/SKILL.md")
	if custom.Ownership != OwnershipProjectOwned {
		t.Fatalf("expected custom-skill ownership %q, got %q", OwnershipProjectOwned, custom.Ownership)
	}
	if custom.Summary != "Custom v2." {
		t.Fatalf("expected frontmatter summary, got %q", custom.Summary)
	}
	hasDriftIssue := false
	for _, issue := range custom.Issues {
		if issue.Code == "projection_drift" {
			hasDriftIssue = true
		}
	}
	if !hasDriftIssue {
		t.Fatalf("expected projection_drift lint issue, got %#v", custom.Issues)
	}

	store := NewStoreFromData(BootstrapData{
		TemplateLibrary:   library,
		ProjectConfigSets: map[string][]ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(ProjectInput{Name: "demo", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	var customID string
	for _, c := range store.data.ProjectConfigSets[project.ID] {
		if c.Name == "custom-skill" {
			customID = c.ID
		}
	}
	aligned, ok, err := store.AlignProjectCopyProjections(project.ID, customID)
	if err != nil || !ok {
		t.Fatalf("align projections: ok=%v err=%v", ok, err)
	}
	for _, proj := range aligned.Copy.Projections {
		if proj.Status != "synced" {
			t.Fatalf("expected aligned projection synced, got %#v", aligned.Copy.Projections)
		}
	}
}

func TestScanClassifiesRetiredTemplatesProjectOwnedAndUntracked(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	writeTestFile(t, root, ".claude/agents/unity-bugfix-developer.md", "# Unity Bugfix Developer\nLegacy agent.")
	writeTestFile(t, root, ".codex/agents/unity-bugfix-developer.toml", "name = \"unity-bugfix-developer\"\nmodel = \"gpt-5.4\"\n")
	writeTestFile(t, root, ".agents/skills/kb-maintenance/SKILL.md", "---\nname: kb-maintenance\ndescription: Old KB maintenance.\n---\n")
	writeTestFile(t, root, ".claude/rules/rtc-integration-project-boundaries.md", "# RTC 分层边界\n\n仅适用于当前项目。\n")
	writeTestFile(t, root, ".opencode/skills/multica-squads/SKILL.md", "---\nname: multica-squads\ndescription: External multica skill.\n---\n")

	copies, err := ScanProjectConfigSet(root, TemplateLibrary{})
	if err != nil {
		t.Fatalf("scan project: %v", err)
	}
	byName := map[string]ProjectCopy{}
	for _, c := range copies {
		byName[c.Name] = c
	}

	agent := byName["unity-bugfix-developer"]
	if agent.Ownership != OwnershipRetiredTemplate {
		t.Fatalf("expected retired_template for unity-bugfix-developer, got %#v", agent)
	}
	hasOutdatedModel := false
	for _, issue := range agent.Issues {
		if issue.Code == "outdated_model" {
			hasOutdatedModel = true
		}
	}
	if !hasOutdatedModel {
		t.Fatalf("expected outdated_model issue for gpt-5.4 toml, got %#v", agent.Issues)
	}

	if byName["kb-maintenance"].Ownership != OwnershipRetiredTemplate {
		t.Fatalf("expected retired_template for kb-maintenance, got %#v", byName["kb-maintenance"])
	}
	if byName["rtc-integration-project-boundaries"].Ownership != OwnershipProjectOwned {
		t.Fatalf("expected project_owned for rtc-integration-project-boundaries, got %#v", byName["rtc-integration-project-boundaries"])
	}
	if byName["multica-squads"].Ownership != OwnershipUntracked {
		t.Fatalf("expected untracked for opencode-only skill, got %#v", byName["multica-squads"])
	}
}

func TestScanThreeWayStatusDetectsTemplateUpdatedAndDiverged(t *testing.T) {
	root := t.TempDir()
	templateRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	baseContent := "# Rule v1\nline one\n"
	newTemplateContent := "# Rule v2\nline one\nline two\n"
	localEditContent := "# Rule v1\nlocal edit\n"

	writeTestFile(t, templateRoot, ".claude/rules/r-updated.md", newTemplateContent)
	writeTestFile(t, templateRoot, ".claude/rules/r-diverged.md", newTemplateContent)
	writeTestFile(t, root, ".claude/rules/r-updated.md", baseContent)
	writeTestFile(t, root, ".claude/rules/r-diverged.md", localEditContent)

	library := TemplateLibrary{
		Rules: []TemplateItem{
			{ID: "r-updated", Kind: "rule", Name: "r-updated", Version: 2, Entry: filepath.Join(templateRoot, ".claude/rules/r-updated.md")},
			{ID: "r-diverged", Kind: "rule", Name: "r-diverged", Version: 2, Entry: filepath.Join(templateRoot, ".claude/rules/r-diverged.md")},
		},
	}

	store := NewStoreFromData(BootstrapData{
		TemplateLibrary:   library,
		ProjectConfigSets: map[string][]ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(ProjectInput{Name: "three-way", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}
	baseHash := hashTemplateSyncContent([]byte(baseContent))
	if err := persistProjectTemplateSyncFiles(project, map[string]string{
		".claude/rules/r-updated.md":  baseHash,
		".claude/rules/r-diverged.md": baseHash,
	}, "sha256:rev1", "2026-12-09T00:00:00Z"); err != nil {
		t.Fatalf("persist sync manifest: %v", err)
	}

	_, copies, ok, err := store.RescanProject(project.ID)
	if err != nil || !ok {
		t.Fatalf("rescan: ok=%v err=%v", ok, err)
	}
	updated := assertProjectCopy(t, copies, "rule", "r-updated", "template_updated", ".claude/rules/r-updated.md")
	if !strings.Contains(updated.UnifiedDiff, "+line two") {
		t.Fatalf("expected unified diff for template_updated, got %q", updated.UnifiedDiff)
	}
	diverged := assertProjectCopy(t, copies, "rule", "r-diverged", "diverged", ".claude/rules/r-diverged.md")
	if !strings.Contains(diverged.UnifiedDiff, "-local edit") || !strings.Contains(diverged.UnifiedDiff, "+line two") {
		t.Fatalf("expected unified diff for diverged, got %q", diverged.UnifiedDiff)
	}
}

func TestStoreProjectCopyCreateUpdateAdoptDetachAndBatchDelete(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	writeTestFile(t, root, ".agents/skills/kb-maintenance/SKILL.md", "---\nname: kb-maintenance\ndescription: Legacy.\n---\n")
	writeTestFile(t, root, ".claude/agents/unity-debugger.md", "# Legacy Debugger")
	writeTestFile(t, root, ".codex/agents/unity-debugger.toml", "name = \"unity-debugger\"\nmodel = \"gpt-5.4\"\n")

	store := NewStoreFromData(BootstrapData{
		ProjectConfigSets: map[string][]ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(ProjectInput{Name: "workbench-proj", Path: root})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}

	// Create project-owned multi-client skill.
	created, ok, err := store.CreateProjectCopy(project.ID, ProjectCopyCreateInput{
		Kind:    "skill",
		Name:    "rtc-build-check",
		Summary: "Verify RTC Unity build boundaries.",
		Targets: []string{"claude", "codex"},
		Content: "---\nname: rtc-build-check\ndescription: Verify RTC Unity build boundaries.\n---\n\n# RTC Build Check\n",
	})
	if err != nil || !ok {
		t.Fatalf("create project copy: ok=%v err=%v", ok, err)
	}
	if created.Copy.Ownership != OwnershipProjectOwned || len(created.Copy.Projections) != 2 {
		t.Fatalf("unexpected created copy: %#v", created.Copy)
	}

	// Update and mirror projections.
	updated, ok, err := store.UpdateProjectCopy(project.ID, created.Copy.ID, ProjectCopyUpdateInput{
		Content:         "---\nname: rtc-build-check\ndescription: Updated description.\n---\n\n# Updated\n",
		SyncProjections: true,
	})
	if err != nil || !ok {
		t.Fatalf("update project copy: ok=%v err=%v", ok, err)
	}
	assertTestFileContent(t, root, ".agents/skills/rtc-build-check/SKILL.md", "---\nname: rtc-build-check\ndescription: Updated description.\n---\n\n# Updated\n")
	if updated.Copy.Summary != "Updated description." {
		t.Fatalf("expected updated summary, got %q", updated.Copy.Summary)
	}

	// Adopt retired template as project-owned and confirm persistence across rescan.
	var kbID, agentID string
	for _, c := range updated.Copies {
		if c.Name == "kb-maintenance" {
			kbID = c.ID
		}
		if c.Name == "unity-debugger" {
			agentID = c.ID
		}
	}
	adopted, ok, err := store.AdoptProjectCopy(project.ID, kbID)
	if err != nil || !ok {
		t.Fatalf("adopt copy: ok=%v err=%v", ok, err)
	}
	if adopted.Copy.Ownership != OwnershipProjectOwned {
		t.Fatalf("expected adopted copy to be project_owned, got %#v", adopted.Copy)
	}

	// Batch delete retired agent + created skill.
	deleted, ok, err := store.BatchDeleteProjectCopies(project.ID, []string{agentID, created.Copy.ID})
	if err != nil || !ok {
		t.Fatalf("batch delete: ok=%v err=%v", ok, err)
	}
	if deleted.DeletedCount != 2 || len(deleted.DeletedPaths) != 4 {
		t.Fatalf("expected 2 copies / 4 files deleted, got %#v", deleted)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills", "rtc-build-check")); !os.IsNotExist(err) {
		t.Fatalf("expected empty skill leaf dir to be cleaned up, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills")); err != nil {
		t.Fatalf("expected parent .claude/skills dir to remain, err=%v", err)
	}
}

func TestStorePromoteProjectCopyAndFleetPush(t *testing.T) {
	templatesRoot := t.TempDir()
	projARoot := t.TempDir()
	projBRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("NEXUS_TEMPLATES_ROOT", templatesRoot)

	writeTestFile(t, projARoot, ".claude/rules/team-logging.md", "# Team Logging\n\nAlways include traceId.\n")

	store := NewStoreFromData(BootstrapData{
		ProjectConfigSets: map[string][]ProjectCopy{},
	}, nil, nil)
	projA, err := store.ImportProject(ProjectInput{Name: "proj-a", Path: projARoot})
	if err != nil {
		t.Fatalf("import projA: %v", err)
	}
	projB, err := store.ImportProject(ProjectInput{Name: "proj-b", Path: projBRoot})
	if err != nil {
		t.Fatalf("import projB: %v", err)
	}

	copiesA, _ := store.ProjectConfigSet(projA.ID, "rule")
	if len(copiesA) != 1 {
		t.Fatalf("expected 1 rule in projA, got %#v", copiesA)
	}

	promoted, ok, err := store.PromoteProjectCopyToTemplate(projA.ID, copiesA[0].ID, ProjectCopyPromoteInput{
		Name: "team-logging",
		Slug: "team-logging",
	})
	if err != nil || !ok {
		t.Fatalf("promote copy: ok=%v err=%v", ok, err)
	}
	assertTestFileContent(t, templatesRoot, ".claude/rules/team-logging.md", "# Team Logging\n\nAlways include traceId.\n")
	if promoted.Template.ID != "team-logging" {
		t.Fatalf("unexpected promoted template: %#v", promoted.Template)
	}

	pushed, ok, err := store.PushTemplateToProjects("rules", "team-logging", []string{projB.ID})
	if err != nil || !ok {
		t.Fatalf("fleet push: ok=%v err=%v", ok, err)
	}
	if len(pushed.Results) != 1 || pushed.Results[0].Error != "" || pushed.Results[0].Action != "install" {
		t.Fatalf("unexpected fleet push result: %#v", pushed.Results)
	}
	assertTestFileContent(t, projBRoot, ".claude/rules/team-logging.md", "# Team Logging\n\nAlways include traceId.\n")
}

func TestApplyProjectTemplateSyncSelectedOnlyAppliesCheckedPaths(t *testing.T) {
	templatesRoot := t.TempDir()
	projectRoot := t.TempDir()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("NEXUS_TEMPLATES_ROOT", templatesRoot)

	writeTestFile(t, templatesRoot, ".claude/rules/alpha.md", "alpha template\n")
	writeTestFile(t, templatesRoot, ".claude/rules/beta.md", "beta template\n")

	store := NewStoreFromData(BootstrapData{
		ProjectConfigSets: map[string][]ProjectCopy{},
	}, nil, nil)
	project, err := store.ImportProject(ProjectInput{Name: "selective-sync", Path: projectRoot})
	if err != nil {
		t.Fatalf("import project: %v", err)
	}

	plan, ok, err := store.PreviewProjectTemplateSync(project.ID)
	if err != nil || !ok {
		t.Fatalf("preview sync: ok=%v err=%v", ok, err)
	}
	if plan.Created < 2 {
		t.Fatalf("expected at least 2 created files, got %#v", plan)
	}

	result, ok, err := store.ApplyProjectTemplateSyncSelected(plan, []string{".claude/rules/alpha.md"})
	if err != nil || !ok {
		t.Fatalf("selective apply: ok=%v err=%v", ok, err)
	}
	if result.Created != 1 {
		t.Fatalf("expected 1 file created in selective apply, got %#v", result)
	}
	assertTestFileContent(t, projectRoot, ".claude/rules/alpha.md", "alpha template\n")
	if _, err := os.Stat(filepath.Join(projectRoot, ".claude", "rules", "beta.md")); !os.IsNotExist(err) {
		t.Fatalf("expected unselected beta.md not to be created, err=%v", err)
	}
}
