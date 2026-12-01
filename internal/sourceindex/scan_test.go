package sourceindex

import (
	"context"
	"strings"
	"testing"
)

func TestScanExclusions(t *testing.T) {
	root := t.TempDir()
	marker := "quota-marker-4200"
	writeSourceFile(t, root, "a.md", "# A\n\n"+marker+"\n")
	writeSourceFile(t, root, "b.md", "# B\n\n"+marker+"\n")
	writeSourceFile(t, root, "c.md", "# C\n\n"+marker+"\n")
	writeSourceFile(t, root, "KnowledgeBase/rules.md", "# KB\n\n"+marker+"\n")
	writeSourceFile(t, root, "Library/generated.md", "# Library\n\n"+marker+"\n")
	writeSourceFile(t, root, "openwiki/generated.md", "# OpenWiki\n\n"+marker+"\n")
	writeSourceFile(t, root, "graphify-out/graph.md", "# Graph\n\n"+marker+"\n")
	writeSourceFile(t, root, "notes.txt", marker+"\n")
	writeSourceFile(t, root, "script.js", "const marker = \""+marker+"\";\n")
	writeSourceFile(t, root, "huge.go", "package huge\n\n// "+strings.Repeat("x", 4096)+"\n")

	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 1, MaxFiles: 2}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	result, err := index.Search(context.Background(), marker, 20)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	files := map[string]bool{}
	for _, hit := range result.Hits {
		files[hit.File] = true
		if strings.HasPrefix(hit.File, "KnowledgeBase/") || strings.HasPrefix(hit.File, "Library/") ||
			strings.HasPrefix(hit.File, "openwiki/") || strings.HasPrefix(hit.File, "graphify-out/") {
			t.Fatalf("excluded directory was indexed: %#v", result.Hits)
		}
		if hit.File == "notes.txt" || hit.File == "script.js" || hit.File == "huge.go" {
			t.Fatalf("unsupported file was indexed: %#v", result.Hits)
		}
	}
	if !files["a.md"] || !files["b.md"] {
		t.Fatalf("expected the first two in-scope files to be indexed: %#v", result.Hits)
	}
	if files["c.md"] {
		t.Fatalf("file count truncation was not applied: %#v", result.Hits)
	}
	state := index.Status()
	if !state.Truncated || state.Files != 2 {
		t.Fatalf("expected truncated state with two files, got %#v", state)
	}
}

func TestChunkingSplitsLargeMarkdownSectionsAndCodeWindows(t *testing.T) {
	root := t.TempDir()
	var markdown strings.Builder
	markdown.WriteString("# Heading\n\n")
	for index := 0; index < 80; index++ {
		markdown.WriteString("line ")
		markdown.WriteString(strings.Repeat("x", index%5))
		markdown.WriteString("\n")
	}
	writeSourceFile(t, root, "docs/long.md", markdown.String())
	var code strings.Builder
	code.WriteString("package long\n")
	for index := 0; index < 100; index++ {
		code.WriteString("var value")
		code.WriteString(strings.Repeat("x", 1))
		code.WriteString(" = 1\n")
	}
	writeSourceFile(t, root, "long.go", code.String())

	index := openTestIndex(t)
	if _, err := index.Refresh(context.Background(), root, Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	var markdownHits, codeHits int
	rows, err := index.db.Query(`SELECT file, start_line, end_line FROM chunks`)
	if err != nil {
		t.Fatalf("query chunks: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var file string
		var start, end int
		if err := rows.Scan(&file, &start, &end); err != nil {
			t.Fatal(err)
		}
		if end < start {
			t.Fatalf("invalid chunk range %s:%d-%d", file, start, end)
		}
		switch file {
		case "docs/long.md":
			markdownHits++
			if end-start+1 > 50 {
				t.Fatalf("markdown chunk exceeds 50 lines: %s:%d-%d", file, start, end)
			}
		case "long.go":
			codeHits++
			if end-start+1 > 40 {
				t.Fatalf("code chunk exceeds 40 lines: %s:%d-%d", file, start, end)
			}
		}
	}
	if markdownHits < 2 || codeHits < 3 {
		t.Fatalf("expected split chunks, markdown=%d code=%d", markdownHits, codeHits)
	}
}
