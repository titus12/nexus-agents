package knowledgesync

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nexus-agents/internal/knowledgebase"
	"nexus-agents/internal/knowledgegraph"
	"nexus-agents/internal/sourceindex"
)

func TestFindKnowledgeUsesGBrainAcrossProjectScopeAndLoadsApprovedMarkdown(t *testing.T) {
	root := t.TempDir()
	exportRoot := func(projectID string) string { return filepath.Join(root, "exports", projectID) }
	projectA1 := t.TempDir()
	projectA2 := t.TempDir()
	for _, item := range []struct {
		id      string
		root    string
		content string
	}{
		{id: "a1", root: projectA1, content: "A1 owns the guild HTTP entrypoint."},
		{id: "a2", root: projectA2, content: "A2 owns the guild member workflow."},
	} {
		writeRepoFile(t, item.root, "KnowledgeBase/index.md", "# KnowledgeBase\n\n[Project](project/index.md)\n")
		writeRepoFile(t, item.root, "KnowledgeBase/log.md", "# Log\n\nInitial knowledge log entry.\n")
		writeRepoFile(t, item.root, "KnowledgeBase/project/index.md", "# "+strings.ToUpper(item.id)+"\n\n"+item.content+"\n")
		if err := SaveProfile(item.root, DefaultProfile()); err != nil {
			t.Fatal(err)
		}
		if _, err := knowledgegraph.ExportApprovedKnowledge(knowledgegraph.ExportRequest{
			ProjectID: item.id, ProjectRoot: item.root,
			SourceID: "project:" + item.id, ProviderSourceID: "project-" + item.id,
			Revision: "rev-" + item.id, ExportRoot: exportRoot(item.id),
			IncludeDomains: true, IncludeFeatures: true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	provider := &knowledgegraph.FakeProvider{SearchResult: knowledgegraph.GraphSearchResult{
		Hits: []knowledgegraph.GraphSearchHit{
			{SourceID: "project:a1", Path: "project", Title: "A1", Snippet: "guild HTTP entrypoint", Score: 0.9},
			{SourceID: "project:a2", Path: "project", Title: "A2", Snippet: "guild member workflow", Score: 0.8},
		},
	}}
	graph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
		Provider: provider, ExportRoot: exportRoot, Logf: func(string, ...any) {},
	})
	service := NewService(ServiceOptions{KnowledgeGraph: graph, SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	result, err := service.FindKnowledge(
		context.Background(),
		ProjectRequest{ProjectID: "a1", ProjectRoot: projectA1},
		[]ProjectRequest{
			{ProjectID: "a1", ProjectRoot: projectA1},
			{ProjectID: "a2", ProjectRoot: projectA2},
		},
		"guild member workflow",
		FindOptions{Mode: "context", MaxTokens: 6000, Scope: "group"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Engine != "gbrain" || result.Degraded || result.Scope != "group" || len(result.Sources) != 2 {
		t.Fatalf("result = %#v", result)
	}
	for _, expected := range []string{
		"A1 owns the guild HTTP entrypoint.",
		"A2 owns the guild member workflow.",
		"Revision: `rev-a1`",
		"Revision: `rev-a2`",
	} {
		if !strings.Contains(result.LoadedKnowledgeMarkdown, expected) {
			t.Fatalf("context missing %q:\n%s", expected, result.LoadedKnowledgeMarkdown)
		}
	}
	if len(provider.SearchQueries) != 1 || len(provider.SearchQueries[0].SourceIDs) != 2 {
		t.Fatalf("search queries = %#v", provider.SearchQueries)
	}
}

func TestFindKnowledgeFallsBackToExistingFTS5Contract(t *testing.T) {
	project := t.TempDir()
	writeRepoFile(t, project, "KnowledgeBase/project/index.md", "# Fallback Project\n\nGuild fallback knowledge.\n")
	service := NewService(ServiceOptions{KnowledgeGraph: &fakeGraphCoordinator{}, SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	result, err := service.FindKnowledge(
		context.Background(),
		ProjectRequest{ProjectID: "sample", ProjectRoot: project},
		nil,
		"guild fallback",
		FindOptions{Mode: "context", MaxTokens: 6000},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Engine != "fts5" || !result.Degraded || result.FallbackReason == "" {
		t.Fatalf("result = %#v", result)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "Loaded Knowledge") {
		t.Fatalf("fallback context = %q", result.LoadedKnowledgeMarkdown)
	}
}

func newRawHitTestProject(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	writeRepoFile(t, root, "KnowledgeBase/index.md", "# KnowledgeBase\n\n[Project](project/index.md)\n")
	writeRepoFile(t, root, "KnowledgeBase/project/index.md", "# Project\n\nApproved knowledge about guild workflows.\n")
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	exportRoot := t.TempDir()
	if _, err := knowledgegraph.ExportApprovedKnowledge(knowledgegraph.ExportRequest{
		ProjectID: "p1", ProjectRoot: root,
		SourceID: "project:p1", ProviderSourceID: "project-p1",
		Revision: "rev-1", ExportRoot: exportRoot,
		IncludeDomains: true, IncludeFeatures: true,
	}); err != nil {
		t.Fatal(err)
	}
	indexDir := t.TempDir()
	prebuilt, err := sourceindex.Open(indexDir, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prebuilt.Refresh(context.Background(), root, sourceindex.Options{MaxFileSizeKB: 512, MaxFiles: 3000}); err != nil {
		t.Fatal(err)
	}
	_ = prebuilt.Close()
	writeRepoFile(t, root, "docs/rules.md", "# Rules\n\n订阅限流规则要求每分钟最多三十七次，错误码 E9137。\n")
	return root, exportRoot, indexDir
}

func TestFindKnowledgeIncludesRawHits(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root, exportRoot, indexDir := newRawHitTestProject(t)
	provider := &knowledgegraph.FakeProvider{SearchResult: knowledgegraph.GraphSearchResult{
		Hits: []knowledgegraph.GraphSearchHit{{SourceID: "project:p1", Path: "project", Title: "Project", Snippet: "guild", Score: 0.9}},
	}}
	graph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
		Provider: provider, ExportRoot: func(string) string { return exportRoot }, Logf: func(string, ...any) {},
	})
	service := NewService(ServiceOptions{KnowledgeGraph: graph, SourceIndexDir: indexDir})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p1", ProjectRoot: root}

	for _, testCase := range []struct {
		name       string
		engine     string
		wantEngine string
	}{
		{name: "gbrain", wantEngine: "gbrain"},
		{name: "fts5", engine: "fts5", wantEngine: "fts5"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := service.FindKnowledge(context.Background(), request, nil, "E9137", FindOptions{
				Mode: "context", MaxTokens: 6000, Engine: testCase.engine,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Engine != testCase.wantEngine {
				t.Fatalf("engine = %q, want %q", result.Engine, testCase.wantEngine)
			}
			if !strings.Contains(result.LoadedKnowledgeMarkdown, "原文命中") ||
				!strings.Contains(result.LoadedKnowledgeMarkdown, "docs/rules.md:") ||
				!strings.Contains(result.LoadedKnowledgeMarkdown, "E9137") {
				t.Fatalf("raw hits missing from context:\n%s", result.LoadedKnowledgeMarkdown)
			}
			if result.TokenBudget.UsedTokens <= 0 || result.TokenBudget.UsedTokens > 6000 {
				t.Fatalf("token budget = %#v", result.TokenBudget)
			}
		})
	}

	t.Run("gbrain-no-documents", func(t *testing.T) {
		emptyGraph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
			Provider: &knowledgegraph.FakeProvider{}, ExportRoot: func(string) string { return exportRoot }, Logf: func(string, ...any) {},
		})
		emptyService := NewService(ServiceOptions{KnowledgeGraph: emptyGraph, SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = emptyService.Close() })
		result, err := emptyService.FindKnowledge(context.Background(), request, nil, "E9137", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		if result.Engine != "fts5" || !result.Degraded {
			t.Fatalf("expected degraded fallback, got %#v", result)
		}
		if !strings.Contains(result.LoadedKnowledgeMarkdown, "原文命中") || !strings.Contains(result.LoadedKnowledgeMarkdown, "docs/rules.md:") {
			t.Fatalf("raw hits missing from degraded context:\n%s", result.LoadedKnowledgeMarkdown)
		}
	})
}

func TestFindKnowledgeNoHit(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root, _, indexDir := newRawHitTestProject(t)
	graph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
		Provider: &knowledgegraph.FakeProvider{}, Logf: func(string, ...any) {},
	})
	service := NewService(ServiceOptions{KnowledgeGraph: graph, SourceIndexDir: indexDir})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p1", ProjectRoot: root}

	result, err := service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "无命中") {
		t.Fatalf("missing no-hit statement:\n%s", result.LoadedKnowledgeMarkdown)
	}
	if strings.Contains(result.LoadedKnowledgeMarkdown, "原文命中") {
		t.Fatalf("no-hit response must not contain a raw-hit section:\n%s", result.LoadedKnowledgeMarkdown)
	}

	short, err := service.FindKnowledge(context.Background(), request, nil, "网络", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(short.LoadedKnowledgeMarkdown, "查询词少于 3 个字符") {
		t.Fatalf("short query reason missing:\n%s", short.LoadedKnowledgeMarkdown)
	}
	if strings.Contains(short.LoadedKnowledgeMarkdown, "无命中") {
		t.Fatalf("short query must not be reported as no-hit:\n%s", short.LoadedKnowledgeMarkdown)
	}

	for index := 0; index < 300; index++ {
		writeRepoFile(t, root, fmt.Sprintf("bulk/f%03d.md", index), fmt.Sprintf("# File %d\n\ncontent\n", index))
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	building, err := service.FindKnowledge(cancelled, request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(building.LoadedKnowledgeMarkdown, "原文索引尚未就绪") {
		t.Fatalf("building reason missing:\n%s", building.LoadedKnowledgeMarkdown)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		settled, err := service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
		if err == nil && settled.Diagnostics.Complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background index build did not finish: %#v", settled.Diagnostics)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestFindDiagnostics(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")

	t.Run("no-sync-profile", func(t *testing.T) {
		root := t.TempDir()
		service := NewService(ServiceOptions{KnowledgeGraph: &fakeGraphCoordinator{}, SourceIndexDir: t.TempDir()})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "nosync", ProjectRoot: root}, nil, "unmatched-marker-123", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Diagnostics.Degraded || len(result.Diagnostics.Searched) != 1 {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
		if !strings.Contains(result.Diagnostics.Searched[0].KnowledgeBase.Reason, "knowledge sync profile not found") {
			t.Fatalf("diagnostics = %#v", result.Diagnostics.Searched[0])
		}
	})

	t.Run("no-sync-profile-keeps-legacy-fallback-reason", func(t *testing.T) {
		graph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
			Provider: &knowledgegraph.FakeProvider{}, Logf: func(string, ...any) {},
		})
		service := NewService(ServiceOptions{KnowledgeGraph: graph, SourceIndexDir: t.TempDir()})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "nosync", ProjectRoot: t.TempDir()}, nil, "unmatched-marker-123", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.FallbackReason, "knowledge sync profile not found") {
			t.Fatalf("fallbackReason = %q", result.FallbackReason)
		}
	})

	t.Run("gbrain-no-documents", func(t *testing.T) {
		root, _, indexDir := newRawHitTestProject(t)
		graph := knowledgegraph.NewService(knowledgegraph.ServiceOptions{
			Provider: &knowledgegraph.FakeProvider{}, Logf: func(string, ...any) {},
		})
		service := NewService(ServiceOptions{KnowledgeGraph: graph, SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "E9137", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		knowledge := result.Diagnostics.Searched[0].KnowledgeBase
		if knowledge.Engine != "fts5" || !knowledge.Degraded || knowledge.Reason == "" || !result.Diagnostics.Degraded {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
	})

	t.Run("zero-hit", func(t *testing.T) {
		root, _, indexDir := newRawHitTestProject(t)
		service := NewService(ServiceOptions{KnowledgeGraph: &fakeGraphCoordinator{}, SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Diagnostics.ZeroHit || !result.Diagnostics.Complete || result.Diagnostics.Degraded {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
	})

	t.Run("index-building", func(t *testing.T) {
		root, _, indexDir := newRawHitTestProject(t)
		for index := 0; index < 300; index++ {
			writeRepoFile(t, root, fmt.Sprintf("bulk/f%03d.md", index), fmt.Sprintf("# File %d\n\ncontent\n", index))
		}
		service := NewService(ServiceOptions{KnowledgeGraph: &fakeGraphCoordinator{}, SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		result, err := service.FindKnowledge(cancelled, ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Diagnostics.Complete || result.Diagnostics.ZeroHit || result.Diagnostics.Searched[0].RawIndex.State != "building" {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			settled, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
			if err == nil && settled.Diagnostics.Complete {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("background index build did not finish: %#v", settled.Diagnostics)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
}

func TestFindReportsTruncatedRawIndex(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root := t.TempDir()
	for _, name := range []string{"a.md", "b.md", "c.md", "d.md"} {
		writeRepoFile(t, root, "docs/"+name, "# "+name+"\n\nplain content\n")
	}
	profile := DefaultProfile()
	profile.Scan.Limits.MaxFilesPerRun = 2
	if err := SaveProfile(root, profile); err != nil {
		t.Fatal(err)
	}
	service := NewService(ServiceOptions{KnowledgeGraph: &fakeGraphCoordinator{}, SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "trunc", ProjectRoot: root}

	var result knowledgebase.RetrievalResult
	deadline := time.Now().Add(15 * time.Second)
	for {
		var err error
		result, err = service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000, Engine: "fts5"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Diagnostics.Searched[0].RawIndex.State == sourceindex.StateReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("raw index did not become ready: %#v", result.Diagnostics)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !result.Diagnostics.Searched[0].RawIndex.Truncated {
		t.Fatalf("truncation not reported: %#v", result.Diagnostics.Searched[0].RawIndex)
	}
	if result.Diagnostics.ZeroHit || result.Diagnostics.Complete {
		t.Fatalf("a truncated index must not claim a complete zero-hit: %#v", result.Diagnostics)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "已达文件数上限") {
		t.Fatalf("truncation notice missing:\n%s", result.LoadedKnowledgeMarkdown)
	}
}
