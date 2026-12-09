package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewTemplateInitializationProtectsKnowledgeProject(t *testing.T) {
	target := t.TempDir()

	preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGo,
	})
	if err != nil {
		t.Fatalf("preview template initialization: %v", err)
	}
	if preview.Summary.Create == 0 {
		t.Fatalf("expected create entries, got %#v", preview.Summary)
	}
	if preview.Summary.Protected != 1 {
		t.Fatalf("expected one protected KnowledgeBase/project entry, got %#v", preview.Summary)
	}
	assertInitializationAction(t, preview, "AGENTS.md", "create")
	assertInitializationAction(t, preview, "KnowledgeBase/project/", "protected")
	for _, write := range preview.Writes {
		if write.RelativePath == "KnowledgeBase/project/.gitkeep" {
			t.Fatalf("protected project content must not be included: %#v", write)
		}
	}
}

func TestApplyTemplateInitializationCreatesOnlyMissingFiles(t *testing.T) {
	target := t.TempDir()
	protectedFile := filepath.Join(target, "KnowledgeBase", "project", "local.md")
	if err := os.MkdirAll(filepath.Dir(protectedFile), 0o755); err != nil {
		t.Fatalf("create protected directory: %v", err)
	}
	if err := os.WriteFile(protectedFile, []byte("project knowledge"), 0o644); err != nil {
		t.Fatalf("write protected file: %v", err)
	}
	existingAgents := filepath.Join(target, "AGENTS.md")
	if err := os.WriteFile(existingAgents, []byte("project-specific guide"), 0o644); err != nil {
		t.Fatalf("write existing AGENTS.md: %v", err)
	}

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeUnity,
	})
	if err != nil {
		t.Fatalf("apply template initialization: %v", err)
	}
	assertInitializationAction(t, TemplateInitializationPreview{Writes: result.Writes}, "AGENTS.md", "conflict")
	assertInitializationAction(t, TemplateInitializationPreview{Writes: result.Writes}, "KnowledgeBase/project/", "protected")
	if data, err := os.ReadFile(existingAgents); err != nil || string(data) != "project-specific guide" {
		t.Fatalf("AGENTS.md should remain untouched, data=%q err=%v", data, err)
	}
	if data, err := os.ReadFile(protectedFile); err != nil || string(data) != "project knowledge" {
		t.Fatalf("KnowledgeBase/project must remain untouched, data=%q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(target, ".claude", "rules", "unity-01-project-model.md")); err != nil {
		t.Fatalf("expected Unity template output: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ".claude", "agents", "go-debugger.md")); !os.IsNotExist(err) {
		t.Fatalf("Go output must not be included for Unity profile, err=%v", err)
	}
	config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read project Codex config: %v", err)
	}
	for _, expected := range []string{
		"[mcp_servers.graphify]",
		`command = "graphify-mcp"`,
		`args = ["--graph", "graphify-out/graph.json"]`,
	} {
		if !strings.Contains(string(config), expected) {
			t.Fatalf("expected project Codex config to contain %q, got %s", expected, config)
		}
	}
	if strings.Contains(string(config), "codegraph") {
		t.Fatalf("project Codex config must not configure CodeGraph: %s", config)
	}
}

func TestApplyTemplateInitializationCreatesDotNetProfile(t *testing.T) {
	target := t.TempDir()

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeDotNet,
	})
	if err != nil {
		t.Fatalf("apply .NET template initialization: %v", err)
	}
	if result.ProjectType != TemplateProjectTypeDotNet {
		t.Fatalf("expected .NET project type, got %#v", result)
	}
	for _, relative := range []string{
		".claude/rules/dotnet-01-project-model.md",
		".claude/rules/dotnet-03-library-compatibility.md",
		"opencode.json",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("expected .NET template output %s: %v", relative, err)
		}
	}
	for _, relative := range []string{
		".claude/agents/go-debugger.md",
		".claude/agents/unity-debugger.md",
		".agents/skills/wf-dotnet-feature/SKILL.md",
		".claude/commands/wf-dotnet-feature.md",
		".claude/workflows/dotnet-feature-development.md",
		".opencode/commands/wf-dotnet-feature.md",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative))); !os.IsNotExist(err) {
			t.Fatalf("unexpected non-.NET template output %s, err=%v", relative, err)
		}
	}
	config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read project Codex config: %v", err)
	}
	for _, expected := range []string{
		"[mcp_servers.graphify]",
		`command = "graphify-mcp"`,
		`args = ["--graph", "graphify-out/graph.json"]`,
	} {
		if !strings.Contains(string(config), expected) {
			t.Fatalf("expected project Codex config to contain %q, got %s", expected, config)
		}
	}
	if strings.Contains(string(config), "codegraph") {
		t.Fatalf("project Codex config must not configure CodeGraph: %s", config)
	}
	for _, forbidden := range []string{"model_provider", "model_catalog_json", "nexus-codex"} {
		if strings.Contains(string(config), forbidden) {
			t.Fatalf("project Codex config must not override global routing with %q: %s", forbidden, config)
		}
	}
}

func TestApplyTemplateInitializationCreatesMissingTargetDirectory(t *testing.T) {
	target := filepath.Join(t.TempDir(), "new-project")
	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("apply template initialization to new directory: %v", err)
	}
	if result.Summary.Create == 0 {
		t.Fatalf("expected files to be created, got %#v", result)
	}
	if _, err := os.Stat(filepath.Join(target, "AGENTS.md")); err != nil {
		t.Fatalf("expected initialized AGENTS.md: %v", err)
	}
}

func TestInitializeProjectTemplatesIncludesTestDrivenChangePolicy(t *testing.T) {
	for _, projectType := range []string{
		TemplateProjectTypeGeneral,
		TemplateProjectTypeGo,
		TemplateProjectTypeUnity,
		TemplateProjectTypeDotNet,
	} {
		t.Run(projectType, func(t *testing.T) {
			target := t.TempDir()

			if _, err := ApplyTemplateInitialization(TemplateInitializationInput{
				TargetPath:  target,
				ProjectType: projectType,
			}); err != nil {
				t.Fatalf("apply template initialization: %v", err)
			}

			rule, err := os.ReadFile(filepath.Join(target, ".claude", "rules", "test-driven-change.md"))
			if err != nil {
				t.Fatalf("read test-driven change rule: %v", err)
			}
			if !strings.Contains(string(rule), "## Test Design Decision") {
				t.Fatalf("expected test-design rule, got %q", string(rule))
			}

			agents, err := os.ReadFile(filepath.Join(target, "AGENTS.md"))
			if err != nil {
				t.Fatalf("read AGENTS.md: %v", err)
			}
			if !strings.Contains(string(agents), "## Test-Driven Change Baseline") {
				t.Fatalf("expected TDD baseline in AGENTS.md, got %q", string(agents))
			}
		})
	}
}

func TestApplyTemplateInitializationMergesGitignoreAndKeepsProjectKnowledgeTracked(t *testing.T) {
	target := t.TempDir()
	gitignorePath := filepath.Join(target, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("bin/\n"), 0o644); err != nil {
		t.Fatalf("write existing .gitignore: %v", err)
	}

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("apply template initialization: %v", err)
	}
	if result.Summary.Update != 1 {
		t.Fatalf("expected one .gitignore update, got %#v", result.Summary)
	}
	data, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("read merged .gitignore: %v", err)
	}
	text := string(data)
	for _, expected := range []string{
		"bin/",
		"AGENTS.md",
		"graphify-out/",
		".opencode/",
		"opencode.json",
		"KnowledgeBase/*",
		"!KnowledgeBase/project/",
		"!KnowledgeBase/project/**",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected .gitignore to contain %q, got %s", expected, text)
		}
	}

	preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("preview after .gitignore update: %v", err)
	}
	assertInitializationAction(t, preview, ".gitignore", "unchanged")
}

func TestApplyTemplateInitializationMergesManagedGraphifyMCPConfig(t *testing.T) {
	target := t.TempDir()
	configPath := filepath.Join(target, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create .codex directory: %v", err)
	}
	if err := os.WriteFile(configPath, []byte("model = \"gpt-5.4\"\n"), 0o644); err != nil {
		t.Fatalf("write existing project config: %v", err)
	}

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("apply template initialization: %v", err)
	}
	assertInitializationAction(t, TemplateInitializationPreview{Writes: result.Writes}, ".codex/config.toml", "update")

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read merged project config: %v", err)
	}
	text := string(data)
	for _, expected := range []string{
		`model = "gpt-5.4"`,
		"# >>> Nexus Graphify MCP >>>",
		"[mcp_servers.graphify]",
		`args = ["--graph", "graphify-out/graph.json"]`,
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected project config to contain %q, got %s", expected, text)
		}
	}

	preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("preview after Graphify MCP merge: %v", err)
	}
	assertInitializationAction(t, preview, ".codex/config.toml", "unchanged")
}

func TestApplyTemplateInitializationKeepsCustomCodeGraphMCPConfig(t *testing.T) {
	target := t.TempDir()
	configPath := filepath.Join(target, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create .codex directory: %v", err)
	}
	custom := `[mcp_servers.codegraph]
command = "custom-codegraph"
`
	if err := os.WriteFile(configPath, []byte(custom), 0o644); err != nil {
		t.Fatalf("write custom project config: %v", err)
	}

	preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("preview template initialization: %v", err)
	}
	assertInitializationAction(t, preview, ".codex/config.toml", "update")

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("apply template initialization: %v", err)
	}
	assertInitializationAction(t, TemplateInitializationPreview{Writes: result.Writes}, ".codex/config.toml", "update")
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read project config: %v", err)
	}
	if !strings.Contains(string(data), custom) {
		t.Fatalf("a user-defined CodeGraph server is no longer managed and must be preserved:\n%s", data)
	}
	if !strings.Contains(string(data), "# >>> Nexus Graphify MCP >>>") {
		t.Fatalf("graphify block was not added:\n%s", data)
	}
}

func assertInitializationAction(t *testing.T, preview TemplateInitializationPreview, relativePath string, action string) {
	t.Helper()
	for _, write := range preview.Writes {
		if write.RelativePath == relativePath {
			if write.Action != action {
				t.Fatalf("expected %s action %s, got %#v", relativePath, action, write)
			}
			return
		}
	}
	t.Fatalf("missing initialization entry %s", relativePath)
}

func TestPreviewTemplateInitializationIncludesCodingRulesByProjectType(t *testing.T) {
	cases := []struct {
		projectType string
		specific    string
	}{
		{TemplateProjectTypeGo, ".claude/rules/go-coding.md"},
		{TemplateProjectTypeUnity, ".claude/rules/unity-coding.md"},
		{TemplateProjectTypeDotNet, ".claude/rules/dotnet-coding.md"},
	}
	allSpecific := []string{
		".claude/rules/go-coding.md",
		".claude/rules/unity-coding.md",
		".claude/rules/dotnet-coding.md",
	}
	for _, tc := range cases {
		t.Run(tc.projectType, func(t *testing.T) {
			preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
				TargetPath:  t.TempDir(),
				ProjectType: tc.projectType,
			})
			if err != nil {
				t.Fatalf("preview template initialization: %v", err)
			}
			planned := map[string]bool{}
			for _, write := range preview.Writes {
				planned[write.RelativePath] = true
			}
			if !planned[".claude/rules/coding.md"] {
				t.Fatalf("shared coding rule must be initialized for every project type")
			}
			for _, path := range allSpecific {
				if want := path == tc.specific; planned[path] != want {
					t.Fatalf("%s planned=%v, want %v", path, planned[path], want)
				}
			}
			if want := tc.projectType == TemplateProjectTypeUnity; planned[".graphifyignore"] != want {
				t.Fatalf(".graphifyignore planned=%v, want %v", planned[".graphifyignore"], want)
			}
		})
	}
}

func writeTemplateProvider(t *testing.T, root, provider string) {
	t.Helper()
	if provider == "" {
		return
	}
	target := filepath.Join(root, "KnowledgeBase", "Setting.yaml")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("codeGraph:\n  provider: "+provider+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateInitializationGraphifyMCP(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(t *testing.T, target string)
		wantWrite string
	}{
		{name: "empty", setup: func(t *testing.T, target string) {}},
		{
			name: "custom-open-code",
			setup: func(t *testing.T, target string) {
				custom := `{"mcp":{"codegraph":{"enabled":false,"type":"local","command":["custom-codegraph"]}},"instructions":["CUSTOM.md"],"theme":"x"}`
				if err := os.WriteFile(filepath.Join(target, "opencode.json"), []byte(custom), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantWrite: "update",
		},
		{
			name: "legacy-graphify-provider",
			setup: func(t *testing.T, target string) {
				writeTemplateProvider(t, target, "graphify")
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			target := t.TempDir()
			testCase.setup(t, target)
			preview, err := PreviewTemplateInitialization(TemplateInitializationInput{
				TargetPath: target, ProjectType: TemplateProjectTypeGo,
			})
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if testCase.wantWrite != "" {
				assertInitializationAction(t, preview, "opencode.json", testCase.wantWrite)
			}
			if _, err := ApplyTemplateInitialization(TemplateInitializationInput{
				TargetPath: target, ProjectType: TemplateProjectTypeGo,
			}); err != nil {
				t.Fatalf("apply: %v", err)
			}

			var openCode map[string]any
			data, err := os.ReadFile(filepath.Join(target, "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &openCode); err != nil {
				t.Fatalf("decode opencode.json: %v", err)
			}
			mcp, _ := openCode["mcp"].(map[string]any)
			graphify, _ := mcp["graphify"].(map[string]any)
			if graphify["enabled"] != true {
				t.Fatalf("graphify must be enabled: %s", data)
			}
			codegraph, hasCodeGraph := mcp["codegraph"].(map[string]any)
			if testCase.name == "custom-open-code" {
				if !hasCodeGraph || codegraph["enabled"] != false {
					t.Fatalf("a user-defined codegraph entry must be preserved untouched: %s", data)
				}
			} else if hasCodeGraph {
				t.Fatalf("Nexus must not add a codegraph entry: %s", data)
			}
			command, _ := graphify["command"].([]any)
			if !containsStringValues(command, "graphify-mcp", "--graph", "graphify-out/graph.json") {
				t.Fatalf("graphify command = %#v", command)
			}
			if testCase.name == "custom-open-code" {
				if openCode["theme"] != "x" {
					t.Fatalf("existing opencode settings were lost: %s", data)
				}
			}

			config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(config), "# >>> Nexus Graphify MCP >>>") {
				t.Fatalf("codex config missing the graphify block:\n%s", config)
			}
			if strings.Contains(string(config), "CodeGraph") {
				t.Fatalf("codex config must not contain a CodeGraph block:\n%s", config)
			}

			var mcpDocument map[string]any
			mcpData, err := os.ReadFile(filepath.Join(target, ".mcp.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(mcpData, &mcpDocument); err != nil {
				t.Fatalf("decode .mcp.json: %v", err)
			}
			servers, _ := mcpDocument["mcpServers"].(map[string]any)
			if servers["graphify"] == nil || servers["codegraph"] != nil {
				t.Fatalf(".mcp.json must contain graphify and no codegraph: %s", mcpData)
			}

			ignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
			if err != nil {
				t.Fatal(err)
			}
			for _, expected := range []string{"graphify-out/", ".mcp.json"} {
				if !strings.Contains(string(ignore), expected) {
					t.Fatalf(".gitignore missing %q:\n%s", expected, ignore)
				}
			}
			if strings.Contains(string(ignore), ".codegraph/") {
				t.Fatalf(".gitignore must no longer manage .codegraph/:\n%s", ignore)
			}

			if _, err := os.Stat(filepath.Join(target, ".claude", "rules", "structure-query-routing.md")); !os.IsNotExist(err) {
				t.Fatalf("the retired structure-query-routing rule must not be initialized, err=%v", err)
			}
		})
	}
}

func containsStringValues(values []any, expected ...string) bool {
	found := map[string]bool{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			found[text] = true
		}
	}
	for _, value := range expected {
		if !found[value] {
			return false
		}
	}
	return true
}

func TestTemplateInitializationProviderIncompleteBlockConflicts(t *testing.T) {
	target := t.TempDir()
	writeTemplateProvider(t, target, "graphify")
	configPath := filepath.Join(target, ".codex", "config.toml")
	original := "# >>> Nexus Graphify MCP >>>\n[mcp_servers.graphify]\ncommand = \"graphify-mcp\"\n"
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath: target, ProjectType: TemplateProjectTypeGo,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	conflicted := false
	for _, write := range result.Writes {
		if write.RelativePath == ".codex/config.toml" && write.Action == "conflict" {
			conflicted = true
		}
	}
	if !conflicted {
		t.Fatalf("incomplete managed block must conflict: %#v", result.Writes)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("incomplete block was overwritten:\n%s", data)
	}
}

func TestTemplateInitializationNoLegacyKB(t *testing.T) {
	for _, projectType := range []string{TemplateProjectTypeGo, TemplateProjectTypeUnity} {
		t.Run(projectType, func(t *testing.T) {
			target := t.TempDir()
			preview, err := PreviewTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: projectType})
			if err != nil {
				t.Fatal(err)
			}
			for _, write := range preview.Writes {
				if strings.Contains(write.RelativePath, "kb-maintenance") ||
					strings.Contains(write.RelativePath, "kb-system-curator") ||
					strings.Contains(write.RelativePath, "KnowledgeBase/framework/") {
					t.Fatalf("legacy knowledge path planned: %#v", write)
				}
			}
			protected := map[string]bool{}
			for _, write := range preview.Writes {
				if write.Action == "protected" {
					protected[write.RelativePath] = true
				}
			}
			if !protected["KnowledgeBase/project/"] || !isProtectedTemplateInitializationPath("KnowledgeBase/Setting.yaml") {
				t.Fatalf("protected KnowledgeBase paths missing: %#v", preview.Writes)
			}
			foundRetrieval := false
			for _, write := range preview.Writes {
				if strings.Contains(write.RelativePath, "nexus-knowledge-retrieval") {
					foundRetrieval = true
				}
			}
			if !foundRetrieval {
				t.Fatalf("nexus-knowledge-retrieval skill missing from initialization")
			}
			if _, err := ApplyTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: projectType}); err != nil {
				t.Fatal(err)
			}
			for _, relative := range []string{
				".agents/skills/kb-maintenance",
				".agents/skills/kb-system-curator",
				"KnowledgeBase/framework",
			} {
				if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative))); !os.IsNotExist(err) {
					t.Fatalf("legacy path %s was initialized", relative)
				}
			}
			if _, err := os.Stat(filepath.Join(target, ".agents", "skills", "nexus-knowledge-retrieval", "SKILL.md")); err != nil {
				t.Fatalf("nexus-knowledge-retrieval was not initialized: %v", err)
			}
			if _, err := os.Stat(filepath.Join(target, "KnowledgeBase", "Setting.yaml")); !os.IsNotExist(err) {
				t.Fatalf("Setting.yaml must stay project-owned and untouched by initialization")
			}
		})
	}
}

func TestIncludeTemplateInitializationPathFiltersProjectTypeOpenCodeCommands(t *testing.T) {
	cases := []struct {
		path        string
		projectType string
		want        bool
	}{
		{".opencode/commands/wf-dotnet-bugfix.md", TemplateProjectTypeDotNet, true},
		{".opencode/commands/wf-dotnet-bugfix.md", TemplateProjectTypeUnity, false},
		{".opencode/commands/wf-dotnet-feature.md", TemplateProjectTypeGo, false},
		{".opencode/commands/wf-dotnet-review.md", TemplateProjectTypeGeneral, false},
		{".opencode/commands/wf-unity-bugfix.md", TemplateProjectTypeUnity, true},
		{".opencode/commands/wf-unity-bugfix.md", TemplateProjectTypeDotNet, false},
		{".opencode/commands/wf-go-review.md", TemplateProjectTypeGo, true},
		{".opencode/commands/wf-go-review.md", TemplateProjectTypeUnity, false},
		{".opencode/commands/wf-research.md", TemplateProjectTypeUnity, true},
		{".opencode/commands/wf-research.md", TemplateProjectTypeGeneral, true},
	}
	for _, tc := range cases {
		if got := includeTemplateInitializationPath(tc.path, tc.projectType); got != tc.want {
			t.Errorf("includeTemplateInitializationPath(%q, %q) = %v, want %v", tc.path, tc.projectType, got, tc.want)
		}
	}
}
