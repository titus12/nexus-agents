package knowledgesync

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nexus-agents/internal/retrieval"
	"nexus-agents/internal/sourceindex"
)

func newRawHitTestProject(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	writeRepoFile(t, root, "KnowledgeBase/index.md", "# KnowledgeBase\n\n[Project](project/index.md)\n")
	writeRepoFile(t, root, "KnowledgeBase/project/index.md", "# Project\n\nApproved knowledge about guild workflows.\n")
	if err := SaveProfile(root, DefaultProfile()); err != nil {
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
	return root, indexDir
}

func TestFindKnowledgeIncludesRawHits(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root, indexDir := newRawHitTestProject(t)
	service := NewService(ServiceOptions{SourceIndexDir: indexDir})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p1", ProjectRoot: root}

	result, err := service.FindKnowledge(context.Background(), request, nil, "E9137", FindOptions{
		Mode: "context", MaxTokens: 6000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Engine != "source-index" {
		t.Fatalf("engine = %q", result.Engine)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "原文命中") ||
		!strings.Contains(result.LoadedKnowledgeMarkdown, "docs/rules.md:") ||
		!strings.Contains(result.LoadedKnowledgeMarkdown, "E9137") {
		t.Fatalf("raw hits missing from context:\n%s", result.LoadedKnowledgeMarkdown)
	}
	if result.TokenBudget.UsedTokens <= 0 || result.TokenBudget.UsedTokens > 6000 {
		t.Fatalf("token budget = %#v", result.TokenBudget)
	}
}

func TestFindKnowledgeNoHit(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root, indexDir := newRawHitTestProject(t)
	service := NewService(ServiceOptions{SourceIndexDir: indexDir})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "p1", ProjectRoot: root}

	result, err := service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "无命中") {
		t.Fatalf("missing no-hit statement:\n%s", result.LoadedKnowledgeMarkdown)
	}
	if strings.Contains(result.LoadedKnowledgeMarkdown, "原文命中") {
		t.Fatalf("no-hit response must not contain a raw-hit section:\n%s", result.LoadedKnowledgeMarkdown)
	}
	if !result.Diagnostics.ZeroHit {
		t.Fatalf("zeroHit = false: %#v", result.Diagnostics)
	}

	short, err := service.FindKnowledge(context.Background(), request, nil, "ab", FindOptions{Mode: "context", MaxTokens: 6000})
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
	building, err := service.FindKnowledge(cancelled, request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(building.LoadedKnowledgeMarkdown, "原文索引尚未就绪") {
		t.Fatalf("building reason missing:\n%s", building.LoadedKnowledgeMarkdown)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		settled, err := service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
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
		service := NewService(ServiceOptions{SourceIndexDir: t.TempDir()})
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
		if !result.Degraded || !strings.Contains(result.FallbackReason, "knowledge sync profile not found") {
			t.Fatalf("degraded=%v fallbackReason=%q", result.Degraded, result.FallbackReason)
		}
	})

	t.Run("map-not-generated", func(t *testing.T) {
		root, indexDir := newRawHitTestProject(t)
		service := NewService(ServiceOptions{SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "E9137", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		knowledge := result.Diagnostics.Searched[0].KnowledgeBase
		if knowledge.Engine != "map" || knowledge.Degraded || knowledge.Reason != "map not generated" {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
		if result.Diagnostics.Degraded {
			t.Fatalf("a missing map must not degrade diagnostics: %#v", result.Diagnostics)
		}
	})

	t.Run("zero-hit", func(t *testing.T) {
		root, indexDir := newRawHitTestProject(t)
		service := NewService(ServiceOptions{SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Diagnostics.ZeroHit || !result.Diagnostics.Complete || result.Diagnostics.Degraded {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
	})

	t.Run("index-building", func(t *testing.T) {
		root, indexDir := newRawHitTestProject(t)
		for index := 0; index < 300; index++ {
			writeRepoFile(t, root, fmt.Sprintf("bulk/f%03d.md", index), fmt.Sprintf("# File %d\n\ncontent\n", index))
		}
		service := NewService(ServiceOptions{SourceIndexDir: indexDir})
		t.Cleanup(func() { _ = service.Close() })
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		result, err := service.FindKnowledge(cancelled, ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
		if err != nil {
			t.Fatal(err)
		}
		if result.Diagnostics.Complete || result.Diagnostics.ZeroHit || result.Diagnostics.Searched[0].RawIndex.State != "building" {
			t.Fatalf("diagnostics = %#v", result.Diagnostics)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			settled, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "p1", ProjectRoot: root}, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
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

func TestFindWithoutKnowledgeBase(t *testing.T) {
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root := t.TempDir()
	writeRepoFile(t, root, "docs/rules.md", "# Rules\n\n合法来源白名单的唯一规则句：photocheck-allowlist-3771。\n")
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	service := NewService(ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })

	result, err := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "nokb", ProjectRoot: root}, nil,
		"photocheck-allowlist-3771", FindOptions{Mode: "context", MaxTokens: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.LoadedKnowledgeMarkdown, "docs/rules.md:") ||
		!strings.Contains(result.LoadedKnowledgeMarkdown, "photocheck-allowlist-3771") {
		t.Fatalf("raw hit missing without KnowledgeBase/project:\n%s", result.LoadedKnowledgeMarkdown)
	}
	if got := result.Diagnostics.Searched[0].KnowledgeBase.Reason; got != "map not generated" {
		t.Fatalf("knowledgeBase.reason = %q", got)
	}
	if result.Degraded {
		t.Fatalf("missing map must not degrade retrieval: %#v", result.Diagnostics)
	}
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
	service := NewService(ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	request := ProjectRequest{ProjectID: "trunc", ProjectRoot: root}

	var result retrieval.RetrievalResult
	deadline := time.Now().Add(15 * time.Second)
	for {
		var err error
		result, err = service.FindKnowledge(context.Background(), request, nil, "zzunmatchedmarker9988", FindOptions{Mode: "context", MaxTokens: 6000})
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
