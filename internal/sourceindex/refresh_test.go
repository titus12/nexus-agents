package sourceindex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type countingTransport struct {
	requests int64
}

func (t *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	atomic.AddInt64(&t.requests, 1)
	return nil, errors.New("network access is not allowed")
}

func TestRefreshThirtyFiveNoModel(t *testing.T) {
	root := t.TempDir()
	for index := 0; index < 800; index++ {
		extension := ".md"
		content := fmt.Sprintf("# Document %d\n\nbaseline content %d\n", index, index)
		if index%2 == 0 {
			extension = ".go"
			content = fmt.Sprintf("package fixture\n\n// baseline %d\nfunc Baseline%d() {}\n", index, index)
		}
		writeSourceFile(t, root, fmt.Sprintf("f%03d%s", index, extension), content)
	}
	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}

	transport := &countingTransport{}
	originalTransport := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })

	changed := []string{}
	for position := 0; position < 35; position++ {
		fileIndex := position * 7
		extension := ".md"
		if fileIndex%2 == 0 {
			extension = ".go"
		}
		relative := fmt.Sprintf("f%03d%s", fileIndex, extension)
		target := filepath.Join(root, filepath.FromSlash(relative))
		handle, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatalf("open %s: %v", relative, err)
		}
		_, writeErr := fmt.Fprintf(handle, "\nmodified-marker-%d\n", position)
		closeErr := handle.Close()
		if writeErr != nil || closeErr != nil {
			t.Fatalf("append %s: write=%v close=%v", relative, writeErr, closeErr)
		}
		changed = append(changed, relative)
	}

	started := time.Now()
	state, err := index.EnsureFresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000})
	if err != nil {
		t.Fatalf("ensure fresh: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 60*time.Second {
		t.Fatalf("refresh exceeded 60s: %v", elapsed)
	}
	if state.Status != StateReady {
		t.Fatalf("state = %#v", state)
	}
	if atomic.LoadInt64(&transport.requests) != 0 {
		t.Fatalf("refresh made %d network requests", transport.requests)
	}
	for _, position := range []int{0, 12, 34} {
		result, err := index.Search(context.Background(), fmt.Sprintf("modified-marker-%d", position), 10)
		if err != nil {
			t.Fatalf("search %d: %v", position, err)
		}
		if len(result.Hits) == 0 {
			t.Fatalf("modified marker %d was not indexed", position)
		}
	}
}

func TestRefreshDeleteRename(t *testing.T) {
	root := t.TempDir()
	writeSourceFile(t, root, "service/old_file.go", `package service

func RemovedSymbol() {}

func KeptSymbol() {}
`)
	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}

	writeSourceFile(t, root, "service/old_file.go", `package service

func KeptSymbol() {}
`)
	if err := os.Rename(
		filepath.Join(root, "service", "old_file.go"),
		filepath.Join(root, "service", "new_file.go"),
	); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh after delete and rename: %v", err)
	}

	removed, err := index.Search(context.Background(), "RemovedSymbol", 10)
	if err != nil {
		t.Fatalf("search removed symbol: %v", err)
	}
	for _, hit := range removed.Hits {
		if hit.File == "service/old_file.go" || strings.Contains(hit.Text, "RemovedSymbol") {
			t.Fatalf("stale symbol or path returned: %#v", hit)
		}
	}
	kept, err := index.Search(context.Background(), "KeptSymbol", 10)
	if err != nil {
		t.Fatalf("search kept symbol: %v", err)
	}
	foundNewPath := false
	for _, hit := range kept.Hits {
		if hit.File == "service/old_file.go" {
			t.Fatalf("old path returned after rename: %#v", hit)
		}
		if hit.File == "service/new_file.go" && strings.Contains(hit.Text, "KeptSymbol") {
			foundNewPath = true
		}
	}
	if !foundNewPath {
		t.Fatalf("new path was not searchable: %#v", kept.Hits)
	}

	previous := index.Status()
	fixedNow := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	index.now = func() time.Time { return fixedNow }
	writeSourceFile(t, root, "service/new_file.go", "package service\n\nfunc KeptSymbol() {}\n\n// changed\n")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.Refresh(cancelled, root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err == nil {
		t.Fatal("expected the cancelled refresh to fail")
	}
	failed := index.Status()
	if failed.Status != StateFailed || failed.Reason == "" {
		t.Fatalf("state after failure = %#v", failed)
	}
	stillSearchable, err := index.Search(context.Background(), "KeptSymbol", 10)
	if err != nil || len(stillSearchable.Hits) == 0 {
		t.Fatalf("old index was not preserved: hits=%#v err=%v", stillSearchable.Hits, err)
	}

	index.now = func() time.Time { return fixedNow.Add(30 * time.Second) }
	state, err := index.EnsureFresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000})
	if err != nil {
		t.Fatalf("ensure fresh after failure: %v", err)
	}
	if state.Status != StateFailed {
		t.Fatalf("retry inside the cooldown must stay failed: %#v", state)
	}
	if state.RefreshedAt != previous.RefreshedAt {
		t.Fatalf("refresh ran during the cooldown: before=%q after=%q", previous.RefreshedAt, state.RefreshedAt)
	}
}

func TestEnsureFreshReturnsBuildingWhenIndexIsAbsent(t *testing.T) {
	root := t.TempDir()
	for index := 0; index < 200; index++ {
		writeSourceFile(t, root, fmt.Sprintf("f%03d.md", index), fmt.Sprintf("# File %d\n\ncontent\n", index))
	}
	index := openTestIndex(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state, err := index.EnsureFresh(ctx, root, Options{})
	if err != nil {
		t.Fatalf("ensure fresh: %v", err)
	}
	if state.Status != StateBuilding || state.RefreshedAt != "" {
		t.Fatalf("first use must report building: %#v", state)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if index.Status().Status == StateReady {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("background build did not finish: %#v", index.Status())
}

func TestRefreshResumesAfterInterruptedBuild(t *testing.T) {
	root := t.TempDir()
	const total = 1500
	for index := 0; index < total; index++ {
		writeSourceFile(t, root, fmt.Sprintf("f%04d.md", index), fmt.Sprintf("# Document %d\n\ncontent %d\n", index, index))
	}
	index := openTestIndex(t)
	options := Options{MaxFileSizeKB: 512, MaxFiles: 3000}

	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				if existing, err := index.loadFileMeta(); err == nil && len(existing) >= refreshBatchFiles {
					cancel()
					return
				}
			}
		}
	}()
	_, err := index.Refresh(ctx, root, options)
	close(stop)
	cancel()
	if err == nil {
		t.Skip("build finished before it could be interrupted")
	}
	committed, loadErr := index.loadFileMeta()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(committed) == 0 || len(committed) >= total {
		t.Fatalf("interrupted build kept %d of %d files, want a partial batch", len(committed), total)
	}
	if status := index.Status(); status.Status == StateReady {
		t.Fatalf("an unfinished first build must not be ready: %#v", status)
	}

	stats, err := index.Refresh(context.Background(), root, options)
	if err != nil {
		t.Fatalf("resume refresh: %v", err)
	}
	if stats.Files != total || stats.Added != total-len(committed) {
		t.Fatalf("resume stats = %#v, want %d files and %d added", stats, total, total-len(committed))
	}
	if status := index.Status(); status.Status != StateReady || status.Files != total {
		t.Fatalf("status after resume = %#v", status)
	}
}
