package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestUserSkillService(t *testing.T) (*UserSkillService, string) {
	t.Helper()
	skillsRoot := t.TempDir()
	home := t.TempDir()
	writeTestFile(t, skillsRoot, "demo/SKILL.md", "---\nname: demo\ndescription: Demo user skill\n---\n# Demo\n")
	writeTestFile(t, skillsRoot, "demo/references/guide.md", "guide\n")
	writeTestFile(t, skillsRoot, "demo/scripts/__pycache__/ignored.pyc", "junk")
	return NewUserSkillService(UserSkillServiceOptions{SkillsRoot: skillsRoot, HomeDir: home}), home
}

func findUserSkillTarget(t *testing.T, item UserSkillItem, targetID string) UserSkillTarget {
	t.Helper()
	for _, target := range item.Targets {
		if target.ID == targetID {
			return target
		}
	}
	t.Fatalf("target %s not found in %#v", targetID, item.Targets)
	return UserSkillTarget{}
}

func TestUserSkillItemsReportsSourceMetadata(t *testing.T) {
	service, _ := newTestUserSkillService(t)

	items, err := service.Items()
	if err != nil {
		t.Fatalf("list user skills: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one user skill, got %#v", items)
	}
	item := items[0]
	if item.ID != "demo" || item.Name != "demo" {
		t.Fatalf("unexpected item identity: %#v", item)
	}
	if item.Description != "Demo user skill" {
		t.Fatalf("unexpected description: %q", item.Description)
	}
	if item.FileCount != 2 {
		t.Fatalf("expected two tracked files, got %d", item.FileCount)
	}
	if len(item.Targets) != 2 {
		t.Fatalf("expected claude and codex targets, got %#v", item.Targets)
	}
	for _, target := range item.Targets {
		if target.Status != "not_installed" {
			t.Fatalf("expected target %s to be not_installed, got %q", target.ID, target.Status)
		}
	}
}

func TestUserSkillInstallWritesBothTargetsAndUninstallRemovesThem(t *testing.T) {
	service, home := newTestUserSkillService(t)

	item, ok, err := service.Install("demo")
	if err != nil {
		t.Fatalf("install user skill: %v", err)
	}
	if !ok {
		t.Fatal("expected installed user skill to be found")
	}
	for _, target := range item.Targets {
		if target.Status != "installed" {
			t.Fatalf("expected target %s to be installed, got %q", target.ID, target.Status)
		}
		if target.InstalledAt == "" {
			t.Fatalf("expected target %s to record installedAt", target.ID)
		}
	}
	claudeSkill := filepath.Join(home, ".claude", "skills", "demo", "SKILL.md")
	if data, err := os.ReadFile(claudeSkill); err != nil || string(data) == "" {
		t.Fatalf("expected claude skill copy at %s: %v", claudeSkill, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "demo", "references", "guide.md")); err != nil {
		t.Fatalf("expected codex reference copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo", "scripts", "__pycache__")); !os.IsNotExist(err) {
		t.Fatalf("expected ignored cache directory to be omitted, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".nexus", "user-skills.json")); err != nil {
		t.Fatalf("expected install state file: %v", err)
	}

	item, ok, err = service.Uninstall("demo")
	if err != nil {
		t.Fatalf("uninstall user skill: %v", err)
	}
	if !ok {
		t.Fatal("expected uninstalled user skill to be found")
	}
	for _, target := range item.Targets {
		if target.Status != "not_installed" {
			t.Fatalf("expected target %s to be removed, got %q", target.ID, target.Status)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("expected claude skill directory removed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("expected codex skill directory removed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".nexus", "user-skills.json")); !os.IsNotExist(err) {
		t.Fatalf("expected install state file removed, got %v", err)
	}
}

func TestUserSkillStatusDetectsOutdatedAndModifiedCopies(t *testing.T) {
	service, home := newTestUserSkillService(t)
	skillsRoot := service.skillsRoot

	if _, _, err := service.Install("demo"); err != nil {
		t.Fatalf("install user skill: %v", err)
	}
	writeTestFile(t, skillsRoot, "demo/SKILL.md", "---\nname: demo\ndescription: Demo user skill v2\n---\n# Demo\n")

	items, err := service.Items()
	if err != nil {
		t.Fatalf("list user skills after source update: %v", err)
	}
	for _, target := range items[0].Targets {
		if target.Status != "outdated" {
			t.Fatalf("expected target %s to be outdated, got %q", target.ID, target.Status)
		}
	}

	writeTestFile(t, home, ".claude/skills/demo/SKILL.md", "hand edited\n")
	items, err = service.Items()
	if err != nil {
		t.Fatalf("list user skills after target edit: %v", err)
	}
	claude := findUserSkillTarget(t, items[0], "claude")
	if claude.Status != "modified" {
		t.Fatalf("expected claude target to be modified, got %q", claude.Status)
	}
	codex := findUserSkillTarget(t, items[0], "codex")
	if codex.Status != "outdated" {
		t.Fatalf("expected codex target to stay outdated, got %q", codex.Status)
	}
}

func TestUserSkillUninstallRejectsUnmanagedCopy(t *testing.T) {
	service, home := newTestUserSkillService(t)
	writeTestFile(t, home, ".claude/skills/demo/SKILL.md", "unmanaged\n")

	items, err := service.Items()
	if err != nil {
		t.Fatalf("list user skills: %v", err)
	}
	if status := findUserSkillTarget(t, items[0], "claude").Status; status != "unmanaged" {
		t.Fatalf("expected unmanaged status, got %q", status)
	}

	if _, ok, err := service.Uninstall("demo"); !ok || err == nil {
		t.Fatalf("expected unmanaged uninstall to fail, got ok=%v err=%v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo", "SKILL.md")); err != nil {
		t.Fatalf("expected unmanaged copy to remain: %v", err)
	}
}

func TestUserSkillRejectsUnknownIDs(t *testing.T) {
	service, _ := newTestUserSkillService(t)
	if _, ok, err := service.Install("../demo"); ok || err != nil {
		t.Fatalf("expected path traversal install to be ignored, got ok=%v err=%v", ok, err)
	}
	if _, ok, err := service.Install("missing"); ok || err != nil {
		t.Fatalf("expected missing install to be ignored, got ok=%v err=%v", ok, err)
	}
}

func TestRepositoryUserSkillsIncludeDocumentWorkflowSkills(t *testing.T) {
	service := NewUserSkillService(UserSkillServiceOptions{SkillsRoot: resolveDataPath("skills"), HomeDir: t.TempDir()})
	items, err := service.Items()
	if err != nil {
		t.Fatalf("list repository user skills: %v", err)
	}
	wanted := map[string]bool{
		"requirements-doc":      false,
		"implementation-doc":    false,
		"implementation-exec":   false,
		"implementation-review": false,
		"multica-project-bind":  false,
	}
	for _, item := range items {
		if _, ok := wanted[item.ID]; !ok {
			continue
		}
		wanted[item.ID] = true
		if item.Description == "" {
			t.Errorf("expected frontmatter description for %s", item.ID)
		}
		if item.FileCount == 0 {
			t.Errorf("expected files for %s", item.ID)
		}
	}
	for id, found := range wanted {
		if !found {
			t.Errorf("expected repository user skill %s", id)
		}
	}
}
