package knowledgesync

import (
	"strings"
	"testing"
)

// CodeGraph settings were retired. A Setting.yaml written by an earlier version must still
// load, even when the old section holds values the retired validation would have rejected.
func TestParseProfileIgnoresRetiredCodeGraphSection(t *testing.T) {
	base, err := SerializeProfile(DefaultProfile())
	if err != nil {
		t.Fatalf("serialize default profile: %v", err)
	}
	data := append(base, []byte("codeGraph:\n  enabled: true\n  impactDepth: 9\n")...)

	profile, err := ParseProfile(data)
	if err != nil {
		t.Fatalf("a retired codeGraph section must not fail parsing: %v", err)
	}
	warnings := strings.Join(ProfileWarnings(profile), "\n")
	if !strings.Contains(warnings, "codeGraph") {
		t.Fatalf("expected a warning about the ignored codeGraph section, got %q", warnings)
	}

	saved, err := SerializeProfile(profile)
	if err != nil {
		t.Fatalf("serialize parsed profile: %v", err)
	}
	if strings.Contains(string(saved), "codeGraph") {
		t.Fatalf("a saved profile must no longer carry the retired section:\n%s", saved)
	}
}

func TestValidateProfileMigrationVersion(t *testing.T) {
	for _, version := range []int{0, 1, 2} {
		profile := DefaultProfile()
		profile.Migration.Version = version
		if err := ValidateProfile(profile); err != nil {
			t.Fatalf("migration.version %d must be valid: %v", version, err)
		}
	}
	for _, version := range []int{-1, 3} {
		profile := DefaultProfile()
		profile.Migration.Version = version
		if err := ValidateProfile(profile); err == nil {
			t.Fatalf("migration.version %d must be rejected", version)
		}
	}
}
