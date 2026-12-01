package knowledgesync

import (
	"context"
	"testing"
)

func TestFilterRevisionPathsDropsUntrackedFiles(t *testing.T) {
	root := initTestRepository(t)
	writeRepoFile(t, root, "src/app.go", "package src\n")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-m", "initial")
	writeRepoFile(t, root, "src/untracked.go", "package src\n")

	filtered, ok := filterRevisionPaths(context.Background(), root, "HEAD", []string{"src/app.go", "src/untracked.go"})
	if !ok {
		t.Fatal("revision listing failed")
	}
	if len(filtered) != 1 || filtered[0] != "src/app.go" {
		t.Fatalf("filtered = %#v", filtered)
	}
}

func TestFilterRevisionPathsKeepsOriginalWhenRevisionUnknown(t *testing.T) {
	root := initTestRepository(t)
	paths := []string{"src/app.go"}
	filtered, ok := filterRevisionPaths(context.Background(), root, "HEAD", paths)
	if ok {
		t.Fatal("listing an empty repository should fail")
	}
	if len(filtered) != 1 || filtered[0] != "src/app.go" {
		t.Fatalf("filtered = %#v", filtered)
	}
}
