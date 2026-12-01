package knowledgesync

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"nexus-agents/internal/knowledgemap"
)

func TestProfileLanguageDefaultsToChinese(t *testing.T) {
	data, err := SerializeProfile(DefaultProfile())
	if err != nil {
		t.Fatal(err)
	}
	withoutLanguage := strings.Replace(string(data), "language: zh-CN\n", "language: \"\"\n", 1)
	if withoutLanguage == string(data) {
		t.Fatalf("serialized profile has no language line:\n%s", data)
	}
	parsed, err := ParseProfile([]byte(withoutLanguage))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Knowledge.Language != knowledgemap.DefaultLanguage {
		t.Fatalf("language = %q, want %q", parsed.Knowledge.Language, knowledgemap.DefaultLanguage)
	}
}

func TestMapLanguageUsesProfileAndDefaultsToChinese(t *testing.T) {
	root := t.TempDir()
	if got := MapLanguage(root); got != knowledgemap.DefaultLanguage {
		t.Fatalf("missing profile language = %q", got)
	}
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	if got := MapLanguage(root); got != knowledgemap.DefaultLanguage {
		t.Fatalf("default profile language = %q", got)
	}
	profile := DefaultProfile()
	profile.Knowledge.Language = "en-US"
	if err := SaveProfile(root, profile); err != nil {
		t.Fatal(err)
	}
	if got := MapLanguage(root); got != "en-US" {
		t.Fatalf("configured language = %q", got)
	}
}

func TestProfileRoundTripAndSafetyRules(t *testing.T) {
	profile := DefaultProfile()
	profile.Scan.Rules = []ScanRule{
		{Pattern: `internal\**`, Action: "include", Category: "code", Reason: "core"},
		{Pattern: "docs/**", Action: "exclude", Category: "docs"},
	}
	data, err := SerializeProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseProfile(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scan.Rules[0].Pattern != "internal/**" {
		t.Fatalf("normalized pattern = %q", parsed.Scan.Rules[0].Pattern)
	}
	if len(EffectiveRules(parsed)) <= len(parsed.Scan.Rules) {
		t.Fatal("hard safety rules were not appended")
	}
	if parsed.Migration.Version != 0 || parsed.Scan.Limits.MaxFilesPerUpdate != DefaultMaxFilesPerUpdate {
		t.Fatalf("profile defaults = %#v", parsed)
	}
	if !IsHardExcluded("services/auth/.env.production") || !IsHardExcluded("web/node_modules/vue/index.js") {
		t.Fatal("expected sensitive and dependency paths to be hard excluded")
	}
}

func TestProfileRejectsUnsafePathsAndModes(t *testing.T) {
	for _, pattern := range []string{"../secret", "C:/secret", "/etc/passwd"} {
		profile := DefaultProfile()
		profile.Scan.Rules = []ScanRule{{Pattern: pattern, Action: "include"}}
		if _, err := SerializeProfile(profile); err == nil {
			t.Fatalf("expected %q to be rejected", pattern)
		}
	}
	profile := DefaultProfile()
	profile.Knowledge.UpdateMode = "automatic"
	if _, err := SerializeProfile(profile); err == nil {
		t.Fatal("automatic update mode should be rejected")
	}

}

func TestLoadAndSaveProfile(t *testing.T) {
	root := t.TempDir()
	if _, err := LoadProfile(root); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("missing profile error = %v", err)
	}
	profile := DefaultProfile()
	profile.Migration.Version = 1
	if err := SaveProfile(root, profile); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ProfileRelativePath)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "version: 1") {
		t.Fatalf("saved profile missing migration marker:\n%s", data)
	}
	loaded, err := LoadProfile(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Migration.Version != 1 {
		t.Fatalf("migration version = %d", loaded.Migration.Version)
	}
}

func TestRepositoryKnowledgeProfilesMatchCurrentSchema(t *testing.T) {
	for _, relative := range []string{
		filepath.Join("..", "..", "KnowledgeBase", "Setting.yaml"),
		filepath.Join("..", "..", "templates", "KnowledgeBase", "Setting.yaml"),
	} {
		data, err := os.ReadFile(relative)
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		profile, err := ParseProfile(data)
		if err != nil {
			t.Fatalf("parse %s: %v", relative, err)
		}
		if profile.Scan.Limits.MaxFileSizeKB <= 0 || profile.Scan.Source != "git-tracked" {
			t.Fatalf("scan settings in %s = %#v", relative, profile.Scan)
		}
	}
}

func TestScanExtensionsDefaultNormalizeAndValidation(t *testing.T) {
	profile := DefaultProfile()
	if got := EffectiveExtensions(profile); len(got) != 2 || got[0] != "cs" || got[1] != "go" {
		t.Fatalf("default extensions = %#v", got)
	}
	profile.Scan.Extensions = []string{".CS", " go ", "go", "md"}
	data, err := SerializeProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseProfile(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Scan.Extensions; len(got) != 3 || got[0] != "cs" || got[1] != "go" || got[2] != "md" {
		t.Fatalf("normalized extensions = %#v", got)
	}
	for _, invalid := range [][]string{{"c++"}, {"../x"}, {"a b"}} {
		profile := DefaultProfile()
		profile.Scan.Extensions = invalid
		if _, err := SerializeProfile(profile); err == nil {
			t.Fatalf("expected %q to be rejected", invalid)
		}
	}
	if !ExtensionAllowed(parsed.Scan.Extensions, ".cs") || !ExtensionAllowed(parsed.Scan.Extensions, "CS") {
		t.Fatal("ExtensionAllowed should match normalized extensions")
	}
	if ExtensionAllowed(parsed.Scan.Extensions, ".md.cs") || ExtensionAllowed(parsed.Scan.Extensions, "") {
		t.Fatal("ExtensionAllowed must reject unknown or empty extensions")
	}
}

func TestScanExtensionsAbsentFallsBackToCodeDefault(t *testing.T) {
	data, err := SerializeProfile(DefaultProfile())
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	scan := raw["scan"].(map[string]interface{})
	delete(scan, "extensions")
	stripped, err := yaml.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseProfile(stripped)
	if err != nil {
		t.Fatalf("legacy profile without scan.extensions must load: %v", err)
	}
	if got := parsed.Scan.Extensions; len(got) != 2 || got[0] != "cs" || got[1] != "go" {
		t.Fatalf("fallback extensions = %#v", got)
	}
}

func TestLimitManifestKeepsHigherPriority(t *testing.T) {
	profile := DefaultProfile()
	profile.Scan.Rules = []ScanRule{
		{Pattern: "core/**", Action: "include", Priority: "high"},
		{Pattern: "extras/**", Action: "include", Priority: "low"},
	}
	paths := []string{"extras/b.go", "core/b.go", "extras/a.go", "core/a.go"}
	kept, dropped := LimitManifest(profile, paths, 2)
	if dropped != 2 || len(kept) != 2 {
		t.Fatalf("kept/dropped = %#v / %d", kept, dropped)
	}
	if kept[0] != "core/a.go" || kept[1] != "core/b.go" {
		t.Fatalf("priority order = %#v", kept)
	}
	kept, dropped = LimitManifest(profile, paths, 10)
	if dropped != 0 || len(kept) != 4 {
		t.Fatalf("under-limit keep = %#v dropped=%d", kept, dropped)
	}
}

func TestProfileWarningsDetectsConflictsAndShadowing(t *testing.T) {
	profile := DefaultProfile()
	profile.Scan.Rules = []ScanRule{
		{Pattern: "Packages/**", Action: "exclude"},
		{Pattern: "Packages/**", Action: "include"},
		{Pattern: "Packages/com.acme/sdk/Client.cs", Action: "include"},
		{Pattern: "docs/**", Action: "exclude"},
		{Pattern: "src/**", Action: "include"},
	}
	warnings := ProfileWarnings(profile)
	var conflicts, shadows int
	for _, warning := range warnings {
		if strings.Contains(warning, "both include and exclude") {
			conflicts++
		}
		if strings.Contains(warning, "shadowed by exclude") && strings.Contains(warning, "Packages/com.acme/sdk/Client.cs") {
			shadows++
		}
		if strings.Contains(warning, "src/**") {
			t.Fatalf("healthy include flagged: %q", warning)
		}
	}
	if conflicts != 1 || shadows != 1 {
		t.Fatalf("warnings = %#v", warnings)
	}
}
