package knowledgesync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nexus-agents/internal/projectjobs"
)

type fakeStructureGraphClient struct {
	status  GraphStatus
	refresh func(ctx context.Context, projectRoot string) (GraphStatus, error)
}

func (f *fakeStructureGraphClient) Status(projectRoot string) GraphStatus {
	if f.status.GraphPath == "" {
		f.status.GraphPath = filepath.Join(projectRoot, "graphify-out", "graph.json")
	}
	return f.status
}

func (f *fakeStructureGraphClient) Refresh(ctx context.Context, projectRoot string) (GraphStatus, error) {
	return f.refresh(ctx, projectRoot)
}

func newRefreshTestProject(t *testing.T) (string, *Service, string) {
	t.Helper()
	t.Setenv("NEXUS_KB_QUERY_REWRITE_ENABLED", "0")
	root := t.TempDir()
	writeRepoFile(t, root, "docs/rules.md", "# Rules\n\n原始命中标记 refreshtestmarker-991.\n")
	writeRepoFile(t, root, "graphify-out/graph.json", "{}\n")
	if err := SaveProfile(root, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	indexDir := t.TempDir()
	return root, NewService(ServiceOptions{SourceIndexDir: indexDir}), indexDir
}

func TestGraphifyRefreshFailureNonFatal(t *testing.T) {
	root, service, _ := newRefreshTestProject(t)
	t.Cleanup(func() { _ = service.Close() })
	history := projectjobs.NewHistory(t.TempDir())

	cases := []struct {
		name    string
		client  *fakeStructureGraphClient
		wantErr string
		cancel  bool
	}{
		{
			name: "graphify-not-installed",
			client: &fakeStructureGraphClient{
				status: GraphStatus{Reason: graphifyInstallReason},
				refresh: func(ctx context.Context, projectRoot string) (GraphStatus, error) {
					return GraphStatus{Reason: graphifyInstallReason}, context.DeadlineExceeded
				},
			},
			wantErr: "deadline",
		},
		{
			name: "update-failed",
			client: &fakeStructureGraphClient{
				status: GraphStatus{Installed: true},
				refresh: func(ctx context.Context, projectRoot string) (GraphStatus, error) {
					return GraphStatus{Installed: true, Reason: "graphify update failed"}, context.Canceled
				},
			},
			wantErr: "canceled",
		},
		{
			name: "canceled",
			client: &fakeStructureGraphClient{
				status: GraphStatus{Installed: true},
				refresh: func(ctx context.Context, projectRoot string) (GraphStatus, error) {
					<-ctx.Done()
					return GraphStatus{Installed: true, Reason: ctx.Err().Error()}, ctx.Err()
				},
			},
			cancel: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service.graphify = testCase.client
			if testCase.cancel {
				refreshCtx, cancel := context.WithCancel(context.Background())
				go func() {
					time.Sleep(50 * time.Millisecond)
					cancel()
				}()
				started := time.Now()
				_, err := service.RefreshGraph(refreshCtx, ProjectRequest{ProjectID: "refresh", ProjectRoot: root})
				if err == nil {
					t.Fatal("expected a cancellation error")
				}
				if time.Since(started) > time.Second {
					t.Fatalf("canceled refresh took %s", time.Since(started))
				}
				cancel()
			} else {
				_, err := service.RefreshGraph(context.Background(), ProjectRequest{ProjectID: "refresh", ProjectRoot: root})
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					t.Fatalf("refresh error = %v, want %q", err, testCase.wantErr)
				}
			}
			result, findErr := service.FindKnowledge(context.Background(), ProjectRequest{ProjectID: "refresh", ProjectRoot: root}, nil,
				"refreshtestmarker-991", FindOptions{Mode: "context", MaxTokens: 6000})
			if findErr != nil {
				t.Fatalf("retrieval failed after refresh failure: %v", findErr)
			}
			if !strings.Contains(result.LoadedKnowledgeMarkdown, "refreshtestmarker-991") {
				t.Fatalf("raw hit missing after refresh failure:\n%s", result.LoadedKnowledgeMarkdown)
			}

			job := GraphRefreshJob(service, history)
			jobCtx := context.Background()
			if testCase.cancel {
				var cancelJob context.CancelFunc
				jobCtx, cancelJob = context.WithCancel(jobCtx)
				go func() {
					time.Sleep(50 * time.Millisecond)
					cancelJob()
				}()
				defer cancelJob()
			}
			_ = job(jobCtx, projectjobs.ProjectRef{ID: "refresh", Root: root}, "commit-"+testCase.name)
		})
	}

	entries := history.List("refresh")["graph"]
	if len(entries) != len(cases) {
		t.Fatalf("graph history entries = %d, want %d: %#v", len(entries), len(cases), entries)
	}
	for _, entry := range entries {
		if entry.Kind != "graph" || entry.Commit == "" {
			t.Fatalf("graph history entry = %#v", entry)
		}
		if entry.OK || entry.Reason == "" {
			t.Fatalf("failed graph refresh must record a reason: %#v", entry)
		}
	}
	if !strings.Contains(entries[0].Reason, "interrupted") {
		t.Fatalf("canceled refresh was not marked as interrupted: %#v", entries[0])
	}
}

func TestGraphifyRefreshOnCommit(t *testing.T) {
	if strings.TrimSpace(os.Getenv("NEXUS_TEST_REAL_TOOLS")) != "1" {
		t.Skip("NEXUS_TEST_REAL_TOOLS is not set")
	}
	if _, err := exec.LookPath("graphify"); err != nil {
		t.Skip("graphify is not installed")
	}
	root := t.TempDir()
	runGitCommand(t, root, "init")
	runGitCommand(t, root, "config", "user.email", "test@example.com")
	runGitCommand(t, root, "config", "user.name", "Test")
	writeRepoFile(t, root, "go.mod", "module refreshdemo\n\ngo 1.26\n")
	writeRepoFile(t, root, "a.go", "package refreshdemo\n\nfunc A() {}\n")
	runGitCommand(t, root, "add", ".")
	runGitCommand(t, root, "commit", "-m", "c1")

	build := exec.Command("graphify", "update", ".")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("initial graphify build: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(root, "graphify-out", "graph.json")); err != nil {
		t.Fatalf("graph was not built: %v", err)
	}

	writeRepoFile(t, root, "c.go", "package refreshdemo\n\nfunc C() { A() }\n")
	runGitCommand(t, root, "add", ".")
	runGitCommand(t, root, "commit", "-m", "c2")
	commitTime := time.Now()

	service := NewService(ServiceOptions{SourceIndexDir: t.TempDir()})
	t.Cleanup(func() { _ = service.Close() })
	status, err := service.RefreshGraph(context.Background(), ProjectRequest{ProjectID: "refresh", ProjectRoot: root})
	if err != nil {
		t.Fatalf("RefreshGraph: %v", err)
	}
	refreshedAt, parseErr := time.Parse(time.RFC3339, status.RefreshedAt)
	if parseErr != nil || refreshedAt.Before(commitTime.Truncate(time.Second)) {
		t.Fatalf("refreshedAt = %q, commit time = %s", status.RefreshedAt, commitTime.Format(time.RFC3339))
	}

	affected := exec.Command("graphify", "affected", "A", "--relation", "calls", "--depth", "1")
	affected.Dir = root
	output, err := affected.CombinedOutput()
	if err != nil {
		t.Fatalf("graphify affected: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "C") {
		t.Fatalf("new caller C missing from graph:\n%s", output)
	}
}

func runGitCommand(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}
