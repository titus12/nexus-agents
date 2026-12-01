package knowledgesync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestParseProfileLegacyKeys(t *testing.T) {
	legacy, err := os.ReadFile(filepath.Join("testdata", "legacy-setting.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := ParseProfile(legacy)
	if err != nil {
		t.Fatalf("legacy profile must load: %v", err)
	}
	if profile.Scan.Limits.MaxFileSizeKB != 512 ||
		profile.Scan.Limits.MaxFilesPerRun != 3000 ||
		profile.Scan.Limits.MaxFilesPerUpdate != 200 {
		t.Fatalf("scan limits = %#v", profile.Scan.Limits)
	}
	if warnings := strings.Join(ProfileWarnings(profile), "\n"); !strings.Contains(warnings, "ownership") {
		t.Fatalf("removed legacy settings should be reported as ignored keys: %q", warnings)
	}

	var raw map[string]interface{}
	if err := yaml.Unmarshal(legacy, &raw); err != nil {
		t.Fatal(err)
	}
	raw["proposals"] = map[string]interface{}{"enabled": false}
	openWiki, ok := raw["openWiki"].(map[string]interface{})
	if !ok {
		t.Fatalf("openWiki section missing from fixture")
	}
	openWiki["futureKey"] = "ignored"
	extended, err := yaml.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = ParseProfile(extended)
	if err != nil {
		t.Fatalf("profile with unknown keys must load: %v", err)
	}
	warnings := strings.Join(ProfileWarnings(profile), "\n")
	if !strings.Contains(warnings, "proposals") || !strings.Contains(warnings, "openWiki") {
		t.Fatalf("unknown-key warnings = %q", warnings)
	}

	broken := strings.Replace(string(legacy), "maxFileSizeKB: 512", "maxFileSizeKB: not-a-number", 1)
	if _, err := ParseProfile([]byte(broken)); err == nil || !strings.Contains(err.Error(), "maxFileSizeKB") {
		t.Fatalf("invalid known key must report its path, got %v", err)
	}
}
