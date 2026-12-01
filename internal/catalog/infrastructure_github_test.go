package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeGitHubWorld serves GitHub API, raw manifests, PyPI and npm from one test server.
type fakeGitHubWorld struct {
	repos     map[string]fakeRepo    // key: lower-case "owner/repo" (also old names after a rename)
	manifests map[string]string      // key: "owner/repo@branch/file"
	pypi      map[string]fakePackage // key: package name
	npm       map[string]fakePackage // key: package name
	calls     []string
}

type fakeRepo struct {
	ID            int64
	FullName      string
	DefaultBranch string
	Description   string
}

type fakePackage struct {
	Version  string
	RepoURLs []string
	Requires string
}

func (w *fakeGitHubWorld) server(t *testing.T) (*httptest.Server, InfrastructureResolverOptions) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/gh/repos/", func(rw http.ResponseWriter, r *http.Request) {
		w.calls = append(w.calls, r.URL.Path)
		key := strings.ToLower(strings.TrimPrefix(r.URL.Path, "/gh/repos/"))
		repo, ok := w.repos[key]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{
			"id": repo.ID, "full_name": repo.FullName, "default_branch": repo.DefaultBranch,
			"description": repo.Description, "html_url": "https://github.com/" + repo.FullName,
		})
	})
	mux.HandleFunc("/raw/", func(rw http.ResponseWriter, r *http.Request) {
		w.calls = append(w.calls, r.URL.Path)
		key := strings.TrimPrefix(r.URL.Path, "/raw/")
		// key = owner/repo/branch/file
		parts := strings.SplitN(key, "/", 4)
		if len(parts) != 4 {
			http.NotFound(rw, r)
			return
		}
		body, ok := w.manifests[parts[0]+"/"+parts[1]+"@"+parts[2]+"/"+parts[3]]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(body))
	})
	mux.HandleFunc("/pypi/", func(rw http.ResponseWriter, r *http.Request) {
		w.calls = append(w.calls, r.URL.Path)
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/pypi/"), "/json")
		pkg, ok := w.pypi[name]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		urls := map[string]string{}
		for index, value := range pkg.RepoURLs {
			urls[fmt.Sprintf("Link%d", index)] = value
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{
			"info": map[string]any{"name": name, "version": pkg.Version, "requires_python": pkg.Requires, "project_urls": urls},
		})
	})
	mux.HandleFunc("/npm/", func(rw http.ResponseWriter, r *http.Request) {
		w.calls = append(w.calls, r.URL.Path)
		name := strings.TrimPrefix(r.URL.Path, "/npm/")
		pkg, ok := w.npm[name]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		repoURL := ""
		if len(pkg.RepoURLs) > 0 {
			repoURL = pkg.RepoURLs[0]
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{
			"name":       name,
			"dist-tags":  map[string]string{"latest": pkg.Version},
			"repository": map[string]string{"type": "git", "url": repoURL},
			"versions":   map[string]any{pkg.Version: map[string]any{"engines": map[string]string{"node": pkg.Requires}}},
		})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, InfrastructureResolverOptions{
		GitHubAPIBase: server.URL + "/gh",
		RawBase:       server.URL + "/raw",
		PyPIBase:      server.URL + "/pypi",
		NPMBase:       server.URL + "/npm",
	}
}

const graphifyPyProject = `[build-system]
requires = ["setuptools>=68"]

[project]
name = "graphifyy"
version = "0.9.99"
requires-python = ">=3.11.5,<3.15"

[project.scripts]
graphify = "graphify.__main__:main"
graphify-mcp = "graphify.serve:main"

[project.urls]
Repository = "https://github.com/Graphify-Labs/graphify"
`

func graphifyWorld() *fakeGitHubWorld {
	return &fakeGitHubWorld{
		repos: map[string]fakeRepo{
			"graphify-labs/graphify": {ID: 1200597263, FullName: "Graphify-Labs/graphify", DefaultBranch: "v8", Description: "knowledge graph"},
			// The old owner name keeps resolving to the same repository id after a rename.
			"safishamsi/graphify": {ID: 1200597263, FullName: "Graphify-Labs/graphify", DefaultBranch: "v8"},
		},
		manifests: map[string]string{
			"Graphify-Labs/graphify@v8/pyproject.toml": graphifyPyProject,
			// A stale manifest on main must not be used.
			"Graphify-Labs/graphify@main/pyproject.toml": strings.ReplaceAll(graphifyPyProject, `name = "graphifyy"`, `name = "stale-name"`),
		},
		pypi: map[string]fakePackage{
			"graphifyy": {Version: "0.9.99", Requires: ">=3.11.5,<3.15", RepoURLs: []string{"https://github.com/Graphify-Labs/graphify"}},
		},
	}
}

func newTestResolver(t *testing.T, world *fakeGitHubWorld) *InfrastructureResolver {
	t.Helper()
	_, options := world.server(t)
	return NewInfrastructureResolver(options)
}

func TestResolveGraphifyFromDefaultBranchAndVerifiesPackageRepository(t *testing.T) {
	world := graphifyWorld()
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.RepoID != 1200597263 || resolution.DefaultBranch != "v8" || resolution.FullName != "Graphify-Labs/graphify" {
		t.Fatalf("repository identity = %#v", resolution)
	}
	if resolution.Ecosystem != "pypi" || resolution.Package != "graphifyy" {
		t.Fatalf("package = %s/%s, want pypi/graphifyy (the main branch manifest is stale)", resolution.Ecosystem, resolution.Package)
	}
	if !resolution.Verified || !resolution.Installable {
		t.Fatalf("verified=%v installable=%v reason=%q checks=%#v", resolution.Verified, resolution.Installable, resolution.Reason, resolution.Checks)
	}
	if resolution.Executable != "graphify" {
		t.Fatalf("executable = %q, want graphify", resolution.Executable)
	}
	if resolution.Version != "0.9.99" || !strings.Contains(resolution.Requires, "3.11.5") {
		t.Fatalf("version/requires = %q / %q", resolution.Version, resolution.Requires)
	}
}

func TestResolveAcceptsRenamedRepositoryByRepositoryID(t *testing.T) {
	world := graphifyWorld()
	// The registry still declares the pre-rename owner.
	world.pypi["graphifyy"] = fakePackage{Version: "0.9.99", RepoURLs: []string{"https://github.com/safishamsi/graphify"}}
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if !resolution.Verified {
		t.Fatalf("a renamed repository must still verify by id: %#v", resolution.Checks)
	}
}

func TestResolveRejectsPackageThatDeclaresADifferentRepository(t *testing.T) {
	world := graphifyWorld()
	world.repos["someone/graphify-clone"] = fakeRepo{ID: 42, FullName: "someone/graphify-clone", DefaultBranch: "main"}
	world.pypi["graphifyy"] = fakePackage{Version: "9.9.9", RepoURLs: []string{"https://github.com/someone/graphify-clone"}}
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Verified || resolution.Installable {
		t.Fatalf("a package pointing at another repository must not be installable: %#v", resolution)
	}
	if len(resolution.InstallCommand) != 0 {
		t.Fatalf("no install command may be offered, got %v", resolution.InstallCommand)
	}
}

func TestResolveMarksUnknownPackageAsNotInstallable(t *testing.T) {
	world := graphifyWorld()
	delete(world.pypi, "graphifyy")
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Installable || resolution.Verified || !strings.Contains(resolution.Reason, "PyPI") {
		t.Fatalf("resolution = %#v", resolution)
	}
}

func TestResolveRejectsPackageNamesThatCouldInjectArguments(t *testing.T) {
	world := graphifyWorld()
	world.manifests["Graphify-Labs/graphify@v8/pyproject.toml"] = strings.ReplaceAll(graphifyPyProject, `name = "graphifyy"`, `name = "--index-url=http://evil.example/simple"`)
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/Graphify-Labs/graphify")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Installable || len(resolution.InstallCommand) != 0 {
		t.Fatalf("unsafe package name must be rejected: %#v", resolution)
	}
	for _, call := range world.calls {
		if strings.Contains(call, "evil.example") || strings.Contains(call, "index-url") {
			t.Fatalf("unsafe name must not reach the registry lookup: %v", world.calls)
		}
	}
}

func TestResolveSupportsNPMPackages(t *testing.T) {
	world := &fakeGitHubWorld{
		repos: map[string]fakeRepo{"yamadashy/repomix": {ID: 7, FullName: "yamadashy/repomix", DefaultBranch: "main"}},
		manifests: map[string]string{
			"yamadashy/repomix@main/package.json": `{"name":"repomix","version":"1.0.0","bin":{"repomix":"bin/repomix.cjs"},"engines":{"node":">=18"}}`,
		},
		npm: map[string]fakePackage{"repomix": {Version: "1.2.3", Requires: ">=18", RepoURLs: []string{"git+https://github.com/yamadashy/repomix.git"}}},
	}
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/yamadashy/repomix.git")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Ecosystem != "npm" || resolution.Package != "repomix" || resolution.Executable != "repomix" || !resolution.Verified {
		t.Fatalf("resolution = %#v", resolution)
	}
	if resolution.Version != "1.2.3" {
		t.Fatalf("version = %q", resolution.Version)
	}
}

func TestResolveReportsRepositoriesWithoutAKnownManifest(t *testing.T) {
	world := &fakeGitHubWorld{repos: map[string]fakeRepo{"a/b": {ID: 1, FullName: "a/b", DefaultBranch: "main"}}}
	resolver := newTestResolver(t, world)

	resolution, err := resolver.Resolve(context.Background(), "https://github.com/a/b")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Installable || resolution.Ecosystem != "" || resolution.Reason == "" {
		t.Fatalf("resolution = %#v", resolution)
	}
}

func TestParseGitHubRepositoryURL(t *testing.T) {
	valid := map[string][2]string{
		"https://github.com/Graphify-Labs/graphify":         {"Graphify-Labs", "graphify"},
		"https://github.com/Graphify-Labs/graphify.git":     {"Graphify-Labs", "graphify"},
		"github.com/Graphify-Labs/graphify":                 {"Graphify-Labs", "graphify"},
		"  https://github.com/o/r/tree/main/docs  ":         {"o", "r"},
		"git@github.com:o/r.git":                            {"o", "r"},
		"https://www.github.com/o/r/":                       {"o", "r"},
		"https://github.com/o/r?tab=readme-ov-file#install": {"o", "r"},
	}
	for input, want := range valid {
		owner, repo, err := ParseGitHubRepositoryURL(input)
		if err != nil || owner != want[0] || repo != want[1] {
			t.Errorf("ParseGitHubRepositoryURL(%q) = %q, %q, %v; want %v", input, owner, repo, err, want)
		}
	}
	invalid := []string{
		"", "   ", "https://gitlab.com/o/r", "https://github.com/o", "https://github.com/",
		"https://github.com.evil.com/o/r", "https://evil.com/github.com/o/r", "javascript:alert(1)",
		"file:///etc/passwd", "https://github.com/o/../r", "https://github.com/-o/r", "https://github.com/o/r r",
		"http://127.0.0.1:8080/o/r", "https://user:pw@github.com/o/r",
	}
	for _, input := range invalid {
		if owner, repo, err := ParseGitHubRepositoryURL(input); err == nil {
			t.Errorf("ParseGitHubRepositoryURL(%q) = %q, %q, nil; want error", input, owner, repo)
		}
	}
}

func TestResolveFailsClearlyWhenTheRepositoryDoesNotExist(t *testing.T) {
	resolver := newTestResolver(t, &fakeGitHubWorld{})
	if _, err := resolver.Resolve(context.Background(), "https://github.com/no/such-repo"); err == nil || !strings.Contains(err.Error(), "no/such-repo") {
		t.Fatalf("err = %v", err)
	}
}
