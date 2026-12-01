package wikicompiler

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// Temporary live reproduction; removed after use.
func TestZZLiveDomainOne(t *testing.T) {
	if os.Getenv("NEXUS_LIVE") == "" {
		t.Skip()
	}
	data, err := os.ReadFile(os.Getenv("NEXUS_LIVE_PLAN"))
	if err != nil {
		t.Fatal(err)
	}
	var plan domainPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var manifest []string
	for _, d := range plan.Domains {
		for _, p := range d.Paths {
			if !seen[p] {
				seen[p] = true
				manifest = append(manifest, p)
			}
		}
	}
	sort.Strings(manifest)
	input := CompileInput{
		ProjectID: "entrix-live", RunID: "live1", ProjectRoot: `D:\workspace\src\entrix-sdk\UnityProject`, Revision: "HEAD",
		DataRoot: filepath.Join(os.TempDir(), "nexus-live"), KnowledgeRoot: "KnowledgeBase/project", Language: "zh-CN",
		RequiredTopics: []string{"data-ownership", "integration-boundaries", "service-responsibility", "verification-paths"},
		ScanManifest:   manifest, Timeout: 40 * time.Minute,
	}
	o := NewOpenWiki()
	ws, err := o.Workspaces.Prepare(context.Background(), WorkspaceInput{DataRoot: input.DataRoot, ProjectID: input.ProjectID, RunID: input.RunID, ProjectRoot: input.ProjectRoot, Revision: "HEAD", Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	if err := PruneToManifest(ws.RepositoryRoot, manifest); err != nil {
		t.Fatal(err)
	}
	if err := WriteInstructions(ws.RepositoryRoot, BuildInstructions(input)); err != nil {
		t.Fatal(err)
	}
	fmt.Println("WORKSPACE", ws.RepositoryRoot, "files", len(manifest))
	start := time.Now()
	out, err := o.generateDomain(context.Background(), input, ws, plan, plan.Domains[0])
	fmt.Println("ELAPSED", time.Since(start))
	fmt.Println("ERR", err)
	fmt.Println("OUT", out)
}
