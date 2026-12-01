package knowledgemap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initMapRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitMap(t, root, "init")
	gitMap(t, root, "config", "user.email", "test@example.com")
	gitMap(t, root, "config", "user.name", "Test")
	return root
}

func gitMap(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeMapRepoFile(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitMapRepo(t *testing.T, root, message string) string {
	t.Helper()
	gitMap(t, root, "add", "-A")
	gitMap(t, root, "commit", "-m", message)
	return gitMap(t, root, "rev-parse", "HEAD")
}

func fileHash(t *testing.T, root, relative string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func gitChangesFor(root string) func(ctx context.Context, base, head string) ([]Change, error) {
	return func(ctx context.Context, base, head string) ([]Change, error) {
		spec := head
		if strings.TrimSpace(base) == "" {
			rootOutput, err := gitOutputForError(root, "rev-list", "--max-parents=0", head)
			if err != nil {
				return nil, err
			}
			first := strings.Fields(rootOutput)
			if len(first) == 0 {
				return nil, fmt.Errorf("no root commit")
			}
			spec = first[0] + ".." + head
		} else {
			spec = base + ".." + head
		}
		output, err := gitOutputForError(root, "diff", "--name-status", "--find-renames", spec)
		if err != nil {
			return nil, err
		}
		var changes []Change
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 2 {
				continue
			}
			status := fields[0]
			if strings.HasPrefix(status, "R") && len(fields) >= 3 {
				changes = append(changes, Change{From: fields[1], To: fields[2]})
				continue
			}
			if status == "D" {
				changes = append(changes, Change{From: fields[1]})
			}
		}
		return changes, nil
	}
}

func gitRecentRenamesFor(root string) func(ctx context.Context, head string, limit int) ([]Change, error) {
	return func(ctx context.Context, head string, limit int) ([]Change, error) {
		output, err := gitOutputForError(root, "log", "--diff-filter=R", "-M", "--name-status", "--format=", "-n", fmt.Sprintf("%d", limit), head)
		if err != nil {
			return nil, err
		}
		var changes []Change
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Split(strings.TrimSpace(line), "	")
			if len(fields) < 3 || !strings.HasPrefix(fields[0], "R") {
				continue
			}
			changes = append(changes, Change{From: fields[1], To: fields[2]})
		}
		return changes, nil
	}
}

func gitOutputForError(root string, args ...string) (string, error) {
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	output, err := command.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func TestValidateRename(t *testing.T) {
	root := initMapRepo(t)
	writeMapRepoFile(t, root, "pkg/a/old.go", "package a\n\nfunc Foo() {}\n")
	base := commitMapRepo(t, root, "c1")
	originalHash := fileHash(t, root, "pkg/a/old.go")
	gitMap(t, root, "mv", "pkg/a/old.go", "pkg/a/new.go")
	renamed := commitMapRepo(t, root, "c2")

	domain := Domain{ID: "rename", Revision: "rev", Entries: []Entry{{
		ID: "foo", Title: "Foo", Status: StatusFresh, Basis: base,
		Targets: []Target{{Path: "pkg/a/old.go", Symbol: "Foo", Kind: KindSource, Hash: originalHash}},
	}}}
	validator := Validator{Root: root, Head: renamed, Changes: gitChangesFor(root)}
	result, report, err := validator.Validate(context.Background(), domain)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Targets[0].Path != "pkg/a/new.go" {
		t.Fatalf("entry after rename = %#v", result.Entries)
	}
	if result.Entries[0].Status != StatusFresh || report.Repaired != 1 {
		t.Fatalf("status=%s report=%#v", result.Entries[0].Status, report)
	}

	writeMapRepoFile(t, root, "pkg/a/new.go", "package a\n\nfunc Foo() { println(\"changed\") }\n")
	changed := commitMapRepo(t, root, "c3")
	changedDomain := Domain{ID: "rename", Revision: "rev", Entries: []Entry{{
		ID: "foo", Title: "Foo", Status: StatusFresh, Basis: renamed,
		Targets: []Target{{Path: "pkg/a/new.go", Symbol: "Foo", Hash: originalHash}},
	}}}
	result, report, err = Validator{Root: root, Head: changed, Changes: gitChangesFor(root)}.Validate(context.Background(), changedDomain)
	if err != nil {
		t.Fatal(err)
	}
	if result.Entries[0].Status != StatusStale || report.Stale != 1 {
		t.Fatalf("changed content status=%s report=%#v", result.Entries[0].Status, report)
	}

	writeMapRepoFile(t, root, "pkg/a/legacy.go", "package a\n\nfunc Legacy() {}\n")
	legacyBase := commitMapRepo(t, root, "c4")
	gitMap(t, root, "mv", "pkg/a/legacy.go", "pkg/a/legacy-renamed.go")
	legacyHead := commitMapRepo(t, root, "c5")
	legacyDomain := Domain{ID: "legacy", Entries: []Entry{{
		ID: "legacy", Title: "Legacy", Status: StatusFresh,
		Targets: []Target{{Path: "pkg/a/legacy.go", Symbol: "Legacy"}},
	}}}
	result, _, err = Validator{Root: root, Head: legacyHead, Changes: gitChangesFor(root), RecentRenames: gitRecentRenamesFor(root)}.Validate(context.Background(), legacyDomain)
	if err != nil {
		t.Fatal(err)
	}
	if result.Entries[0].Targets[0].Path != "pkg/a/legacy-renamed.go" || result.Entries[0].Status != StatusStale {
		t.Fatalf("legacy rename entry = %#v (base %s)", result.Entries[0], legacyBase)
	}
}

func TestValidateRemoval(t *testing.T) {
	root := initMapRepo(t)
	writeMapRepoFile(t, root, "del.go", "package p\n\nfunc Del() {}\n")
	writeMapRepoFile(t, root, "keep.go", "package p\n\nfunc Keep() {}\n")
	writeMapRepoFile(t, root, "multi1.go", "package p\n\nfunc Multi1() {}\n")
	writeMapRepoFile(t, root, "multi2.go", "package p\n\nfunc Multi2() {}\n")
	writeMapRepoFile(t, root, "rename-drop.go", "package p\n\nfunc OldName() {}\n")
	writeMapRepoFile(t, root, "gone.go", "package p\n\nfunc Gone() {}\n")
	base := commitMapRepo(t, root, "c1")
	delHash := fileHash(t, root, "del.go")
	keepHash := fileHash(t, root, "keep.go")
	multi1Hash := fileHash(t, root, "multi1.go")
	multi2Hash := fileHash(t, root, "multi2.go")
	renameHash := fileHash(t, root, "rename-drop.go")

	if err := os.Remove(filepath.Join(root, "del.go")); err != nil {
		t.Fatal(err)
	}
	writeMapRepoFile(t, root, "keep.go", "package p\n\nfunc Other() {}\n")
	if err := os.Remove(filepath.Join(root, "multi1.go")); err != nil {
		t.Fatal(err)
	}
	gitMap(t, root, "mv", "rename-drop.go", "renamed-drop.go")
	writeMapRepoFile(t, root, "renamed-drop.go", "package p\n\nfunc NewName() {}\n")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	head := commitMapRepo(t, root, "c2")

	domain := Domain{ID: "removal", Entries: []Entry{
		{ID: "a", Title: "A", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "del.go", Symbol: "Del", Hash: delHash}}},
		{ID: "b", Title: "B", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "keep.go", Symbol: "Keep", Hash: keepHash}}},
		{ID: "c", Title: "C", Status: StatusFresh, Basis: base, Targets: []Target{
			{Path: "multi1.go", Symbol: "Multi1", Hash: multi1Hash},
			{Path: "multi2.go", Symbol: "Multi2", Hash: multi2Hash},
		}},
		{ID: "e", Title: "E", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "rename-drop.go", Symbol: "OldName", Hash: renameHash}}},
		{ID: "f", Title: "F", Status: StatusFresh, Basis: "deadbeef", Targets: []Target{{Path: "gone.go", Symbol: "Gone", Hash: delHash}}},
	}}
	result, report, err := Validator{Root: root, Head: head, Changes: gitChangesFor(root)}.Validate(context.Background(), domain)
	if err != nil {
		t.Fatalf("Validate must not fail when git history is missing: %v", err)
	}
	if len(result.Entries) != 1 || result.Entries[0].ID != "c" || len(result.Entries[0].Targets) != 1 {
		t.Fatalf("entries = %#v", result.Entries)
	}
	if report.RemovedTargets != 5 || report.RemovedEntries != 4 || report.RenameUnknown == 0 {
		t.Fatalf("report = %#v", report)
	}

	allGone := Domain{ID: "all-gone", Entries: []Entry{
		{ID: "x", Title: "X", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "del.go", Symbol: "Del", Hash: delHash}}},
	}}
	result, _, err = Validator{Root: root, Head: head, Changes: gitChangesFor(root)}.Validate(context.Background(), allGone)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 0 {
		t.Fatalf("all-gone domain entries = %#v", result.Entries)
	}
	if err := SaveDomain(root, result, ""); err != nil {
		t.Fatalf("save empty domain: %v", err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, loadedDomain := range loaded {
		if loadedDomain.ID == "all-gone" {
			t.Fatalf("empty domain was not removed: %#v", loaded)
		}
	}
}

func TestValidateStale(t *testing.T) {
	root := initMapRepo(t)
	writeMapRepoFile(t, root, "stale.go", "package p\n\nfunc Stale() {}\n")
	writeMapRepoFile(t, root, "unchanged.go", "package p\n\nfunc Unchanged() {}\n")
	writeMapRepoFile(t, root, "already.go", "package p\n\nfunc Already() {}\n")
	base := commitMapRepo(t, root, "c1")
	staleHash := fileHash(t, root, "stale.go")
	unchangedHash := fileHash(t, root, "unchanged.go")
	alreadyHash := fileHash(t, root, "already.go")
	writeMapRepoFile(t, root, "stale.go", "package p\n\nfunc Stale() { println(1) }\n")
	head := commitMapRepo(t, root, "c2")

	domain := Domain{ID: "stale", Entries: []Entry{
		{ID: "stale", Title: "Stale", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "stale.go", Symbol: "Stale", Hash: staleHash}}},
		{ID: "unchanged", Title: "Unchanged", Status: StatusFresh, Basis: base, Targets: []Target{{Path: "unchanged.go", Symbol: "Unchanged", Hash: unchangedHash}}},
		{ID: "already", Title: "Already", Status: StatusStale, Basis: base, Targets: []Target{{Path: "already.go", Symbol: "Already", Hash: alreadyHash}}},
	}}
	result, report, err := Validator{Root: root, Head: head, Changes: gitChangesFor(root)}.Validate(context.Background(), domain)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 3 {
		t.Fatalf("entries = %#v", result.Entries)
	}
	if result.Entries[0].Status != StatusStale || len(result.Entries[0].Targets) != 1 {
		t.Fatalf("changed entry = %#v", result.Entries[0])
	}
	if result.Entries[1].Status != StatusFresh {
		t.Fatalf("unchanged entry = %#v", result.Entries[1])
	}
	if result.Entries[2].Status != StatusStale {
		t.Fatalf("already-stale entry = %#v", result.Entries[2])
	}
	if report.Stale != 1 {
		t.Fatalf("report.Stale = %d, want 1: %#v", report.Stale, report)
	}
}
