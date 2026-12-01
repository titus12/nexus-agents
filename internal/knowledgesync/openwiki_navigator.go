package knowledgesync

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/wikicompiler"
)

// OpenWikiConfigured reports whether the OpenWiki CLI is available. Provider
// authentication is validated by OpenWiki itself on the first map task.
func OpenWikiConfigured() bool {
	_, err := exec.LookPath("openwiki")
	return err == nil
}

type OpenWikiNavigator struct {
	Compiler *wikicompiler.OpenWiki
	DataRoot string
}

func NewOpenWikiNavigator() (*OpenWikiNavigator, error) {
	if !OpenWikiConfigured() {
		return nil, fmt.Errorf("%w: openwiki is not installed", knowledgemap.ErrNavigatorNotConfigured)
	}
	dataRoot := filepath.Join(os.TempDir(), "nexus-openwiki-workspaces")
	return &OpenWikiNavigator{
		Compiler: wikicompiler.NewOpenWiki(),
		DataRoot: dataRoot,
	}, nil
}

func (n *OpenWikiNavigator) Generate(ctx context.Context, request knowledgemap.NavigationRequest) (knowledgemap.NavigationBundle, error) {
	return n.run(ctx, request, false)
}

func (n *OpenWikiNavigator) Rewrite(ctx context.Context, request knowledgemap.NavigationRequest, domain knowledgemap.Domain, staleIDs []string) (knowledgemap.NavigationBundle, error) {
	return n.run(ctx, request, true)
}

func (n *OpenWikiNavigator) run(ctx context.Context, request knowledgemap.NavigationRequest, update bool) (knowledgemap.NavigationBundle, error) {
	if n == nil || n.Compiler == nil {
		return knowledgemap.NavigationBundle{}, knowledgemap.ErrNavigatorNotConfigured
	}
	projectID := strings.TrimSpace(request.ProjectID)
	if projectID == "" {
		projectID = "project"
	}
	language := strings.TrimSpace(request.Language)
	if language == "" {
		language = knowledgemap.DefaultLanguage
	}
	dataRoot := n.DataRoot
	if dataRoot == "" {
		dataRoot = filepath.Join(os.TempDir(), "nexus-openwiki-workspaces")
	}
	// Only files present in the revision can be archived into the workspace, so
	// the manifest handed to OpenWiki must not advertise untracked files.
	candidates := request.Candidates
	if filtered, ok := filterRevisionPaths(ctx, request.ProjectRoot, request.Revision, candidates); ok {
		candidates = filtered
	}
	input := wikicompiler.CompileInput{
		Navigation:         true,
		ProjectID:          projectID,
		RunID:              fmt.Sprintf("map-%d", time.Now().UnixNano()),
		ProjectRoot:        request.ProjectRoot,
		Revision:           request.Revision,
		DataRoot:           dataRoot,
		KnowledgeRoot:      "KnowledgeBase/project",
		Language:           language,
		ScanManifest:       candidates,
		RestrictToManifest: true,
		ExistingKnowledge:  request.Existing,
		AffectedPaths:      request.Affected,
		Timeout:            request.Timeout,
		// A user-triggered regeneration should re-plan instead of replaying an
		// older plan for the same commit.
		IgnorePlanCache: !update,
	}
	var bundle wikicompiler.GeneratedBundle
	input.Progress = func(done, total int, message string) {
		if request.Progress == nil {
			return
		}
		phase := knowledgemap.PhaseGenerate
		if total == 0 && done == 0 && strings.Contains(message, "规划") {
			phase = knowledgemap.PhasePlan
		}
		request.Progress(knowledgemap.ProgressEvent{
			Phase:   phase,
			Message: message,
			Done:    done,
			Total:   total,
		})
	}
	var err error
	if update {
		bundle, err = n.Compiler.Update(ctx, input)
	} else {
		bundle, err = n.Compiler.Initialize(ctx, input)
	}
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "openwiki is unavailable") || strings.Contains(message, "openwiki version mismatch") {
			return knowledgemap.NavigationBundle{}, fmt.Errorf("%w: %v", knowledgemap.ErrNavigatorNotConfigured, err)
		}
		return knowledgemap.NavigationBundle{}, err
	}
	return knowledgemap.NavigationBundle{Files: bundle.Files, Warnings: bundle.Warnings}, nil
}

// filterRevisionPaths keeps only manifest paths that exist in the revision.
// The second result is false when the revision could not be listed, in which
// case the caller should keep the original manifest.
func filterRevisionPaths(ctx context.Context, root, revision string, paths []string) ([]string, bool) {
	if len(paths) == 0 {
		return paths, false
	}
	if strings.TrimSpace(revision) == "" {
		revision = "HEAD"
	}
	command := exec.CommandContext(ctx, "git", "-C", root, "ls-tree", "-r", "-z", "--name-only", revision)
	output, err := command.Output()
	if err != nil {
		return paths, false
	}
	present := make(map[string]bool, len(paths))
	for _, relative := range strings.Split(string(output), "\x00") {
		if relative != "" {
			present[relative] = true
		}
	}
	filtered := make([]string, 0, len(paths))
	for _, relative := range paths {
		if present[relative] {
			filtered = append(filtered, relative)
		}
	}
	return filtered, true
}
