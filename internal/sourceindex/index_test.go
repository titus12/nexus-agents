package sourceindex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSourceFile(t *testing.T, root, relative, content string) string {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("create dir for %s: %v", relative, err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", relative, err)
	}
	return target
}

func openTestIndex(t *testing.T) *Index {
	t.Helper()
	index, err := Open(t.TempDir(), "demo")
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	t.Cleanup(func() { _ = index.Close() })
	return index
}

func TestIndexSearchFindsRuleSentence(t *testing.T) {
	root := t.TempDir()
	rule := "网关必须拒绝超过每分钟三十七次的订阅请求，错误码为 E9137。"
	markdown := strings.Join([]string{
		"---",
		"title: 网关规则",
		"---",
		"# 网关规则",
		"",
		"## 限流",
		"",
		rule,
		"",
		"## 其他",
		"",
		"没有更多内容。",
	}, "\n")
	writeSourceFile(t, root, "docs/rules.md", markdown)
	writeSourceFile(t, root, "service/server.go", "package service\n\nfunc Reset() {}\n")
	writeSourceFile(t, root, "Service/Program.cs", "class Program { static void Main() {} }\n")

	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	before, err := os.Stat(index.path)
	if err != nil {
		t.Fatalf("stat index: %v", err)
	}

	result, err := index.Search(context.Background(), "E9137", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if result.TermsUsed == 0 {
		t.Fatalf("expected terms to participate: %#v", result)
	}
	var matched *Hit
	for position := range result.Hits {
		if result.Hits[position].File == "docs/rules.md" {
			matched = &result.Hits[position]
		}
	}
	if matched == nil {
		t.Fatalf("rule document was not found: %#v", result.Hits)
	}
	if matched.StartLine > 7 || matched.EndLine < 7 {
		t.Fatalf("hit lines %d-%d do not cover the rule line 7", matched.StartLine, matched.EndLine)
	}
	if !strings.Contains(matched.Text, rule) {
		t.Fatalf("hit text does not contain the rule sentence: %q", matched.Text)
	}
	overlapping := 0
	for _, hit := range result.Hits {
		if hit.File == "docs/rules.md" {
			overlapping++
		}
	}
	if overlapping != 1 {
		t.Fatalf("overlapping chunks in one file must merge into one hit: %#v", result.Hits)
	}

	after, err := os.Stat(index.path)
	if err != nil {
		t.Fatalf("stat index after search: %v", err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("search modified the index file: before=%v/%v after=%v/%v", before.Size(), before.ModTime(), after.Size(), after.ModTime())
	}

	short, err := index.Search(context.Background(), "网络", 10)
	if err != nil {
		t.Fatalf("short search: %v", err)
	}
	if short.TermsUsed != 0 || len(short.Hits) != 0 {
		t.Fatalf("two-character query must not participate: %#v", short)
	}
}

func TestIndexSearchReturnsEmptySliceWithoutHits(t *testing.T) {
	root := t.TempDir()
	writeSourceFile(t, root, "docs/rules.md", "# Rules\n\nNothing relevant here.\n")
	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	result, err := index.Search(context.Background(), "nonexistent-marker-9911", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if result.Hits == nil || len(result.Hits) != 0 {
		t.Fatalf("expected an empty hit slice, got %#v", result.Hits)
	}
}

func TestOpenReportsCorruptIndexWithProjectID(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "source-index"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "source-index", "corrupt-index.sqlite")
	if err := os.WriteFile(path, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	index, err := openWithPath(path, "corrupt-index")
	if err != nil {
		t.Fatalf("corrupt index should be rebuilt, got %v", err)
	}
	_ = index.Close()
}

func TestIndexSearchRespectsContextCancellation(t *testing.T) {
	root := t.TempDir()
	writeSourceFile(t, root, "docs/rules.md", "# Rules\n\nmarker-9911\n")
	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.Search(ctx, "marker-9911", 10); err == nil {
		t.Fatal("expected canceled context to fail the query")
	}
}

func TestRefreshRecordsFileAndChunkCounts(t *testing.T) {
	root := t.TempDir()
	writeSourceFile(t, root, "a.go", "package a\n\nfunc A() {}\n")
	writeSourceFile(t, root, "docs/b.md", "# B\n\ncontent\n")
	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state := index.Status()
	if state.Status != StateReady || state.Files != 2 || state.Chunks < 2 || state.Truncated {
		t.Fatalf("unexpected state: %#v", state)
	}
	if _, err := time.Parse(time.RFC3339, state.RefreshedAt); err != nil {
		t.Fatalf("refreshedAt must be RFC3339: %#v", state)
	}
}
