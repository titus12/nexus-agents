package migration

import (
	"strings"
	"testing"
)

func TestBoundedTextKeepsWholeRunes(t *testing.T) {
	if got := boundedText("  迁移失败原因  ", 4); got != "迁移失败..." {
		t.Fatalf("boundedText = %q, want %q", got, "迁移失败...")
	}
	if got := boundedText(" ok ", 10); got != "ok" {
		t.Fatalf("short value = %q, want %q", got, "ok")
	}
}

// graphify prints progress and warnings for minutes before the real error, so a failure must
// carry the end of the output, not its first 300 characters.
func TestBoundedOutputTailKeepsFailureAtTheEnd(t *testing.T) {
	output := strings.Join([]string{
		"[graphify] WARNING: PDF text extraction skipped",
		"[graphify watch] 6849 file(s) not classified",
		"  AST extraction: 4105/4105 uncached files (100%) [16 workers]",
		"Error: graph.json is not valid JSON",
	}, "\n")
	got := boundedOutputTail(output, 40)
	if !strings.HasPrefix(got, "...") {
		t.Fatalf("tail = %q, want a leading ellipsis", got)
	}
	if !strings.HasSuffix(got, "graph.json is not valid JSON") {
		t.Fatalf("tail = %q, want the final error line", got)
	}
	if strings.Contains(got, "PDF text extraction") {
		t.Fatalf("tail = %q, must not spend its budget on the first lines", got)
	}
	if got := boundedOutputTail("失败原因：图谱解析错误", 5); got != "...谱解析错误" {
		t.Fatalf("rune tail = %q, want %q", got, "...谱解析错误")
	}
}
