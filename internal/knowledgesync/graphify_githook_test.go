package knowledgesync

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"nexus-agents/internal/projectjobs"
)

// graphify's own post-commit hook rebuilds the graph, so the commit-triggered Nexus refresh
// must not run a second build for the same commit, and must keep running when no hook exists.
func TestGraphRefreshJobSkipsWhenGraphifyGitHooksInstalled(t *testing.T) {
	cases := []struct {
		name        string
		hook        string
		wantRefresh int32
	}{
		{name: "no-hook", wantRefresh: 1},
		{name: "unrelated-hook", hook: "#!/bin/sh\necho committed\n", wantRefresh: 1},
		{name: "graphify-hook", hook: "#!/bin/sh\n# graphify-hook-start\ngraphify update .\n# graphify-hook-end\n", wantRefresh: 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			writeRepoFile(t, root, "graphify-out/graph.json", "{}\n")
			if testCase.hook != "" {
				writeRepoFile(t, root, ".git/hooks/post-commit", testCase.hook)
			}
			var refreshes atomic.Int32
			service := NewService(ServiceOptions{
				SourceIndexDir: t.TempDir(),
				Graphify: &fakeStructureGraphClient{refresh: func(ctx context.Context, projectRoot string) (GraphStatus, error) {
					refreshes.Add(1)
					return GraphStatus{RefreshedAt: "2026-12-02T00:00:00Z"}, nil
				}},
			})
			t.Cleanup(func() { _ = service.Close() })
			history := projectjobs.NewHistory(t.TempDir())

			job := GraphRefreshJob(service, history)
			if err := job(context.Background(), projectjobs.ProjectRef{ID: "p", Root: root}, "c1"); err != nil {
				t.Fatalf("job: %v", err)
			}
			if got := refreshes.Load(); got != testCase.wantRefresh {
				t.Fatalf("refresh calls = %d, want %d", got, testCase.wantRefresh)
			}
			entries := history.List("p")["graph"]
			if len(entries) != 1 || !entries[0].OK {
				t.Fatalf("graph history = %#v", entries)
			}
			if testCase.wantRefresh == 0 && !strings.Contains(entries[0].Summary, "git hooks") {
				t.Fatalf("a skipped refresh must say why: %#v", entries[0])
			}
		})
	}
}
