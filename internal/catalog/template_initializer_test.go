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
		"[mcp_servers.codegraph]",
		`command = "codegraph"`,
		`args = ["serve", "--mcp"]`,
	} {
		if !strings.Contains(string(config), expected) {
			t.Fatalf("expected project Codex config to contain %q, got %s", expected, config)
		}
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
		"[mcp_servers.codegraph]",
		`command = "codegraph"`,
		`args = ["serve", "--mcp"]`,
	} {
		if !strings.Contains(string(config), expected) {
			t.Fatalf("expected project Codex config to contain %q, got %s", expected, config)
		}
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
		".codegraph/",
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

func TestApplyTemplateInitializationMergesManagedCodeGraphMCPConfig(t *testing.T) {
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
		"# >>> Nexus CodeGraph MCP >>>",
		"[mcp_servers.codegraph]",
		`args = ["serve", "--mcp"]`,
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
		t.Fatalf("preview after CodeGraph MCP merge: %v", err)
	}
	assertInitializationAction(t, preview, ".codex/config.toml", "unchanged")
}

func TestPreviewTemplateInitializationDoesNotOverwriteCustomCodeGraphMCPConfig(t *testing.T) {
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
	assertInitializationAction(t, preview, ".codex/config.toml", "conflict")

	result, err := ApplyTemplateInitialization(TemplateInitializationInput{
		TargetPath:  target,
		ProjectType: TemplateProjectTypeGeneral,
	})
	if err != nil {
		t.Fatalf("apply template initialization: %v", err)
	}
	assertInitializationAction(t, TemplateInitializationPreview{Writes: result.Writes}, ".codex/config.toml", "conflict")
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != custom {
		t.Fatalf("custom project config should remain untouched, data=%q err=%v", data, err)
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

func TestTemplateInitializationProvider(t *testing.T) {
	templateOpenCode, err := os.ReadFile(resolveDataPath(filepath.Join("templates", "opencode.json")))
	if err != nil {
		t.Fatal(err)
	}

	for _, provider := range []string{"", "codegraph"} {
		name := "unset"
		if provider != "" {
			name = provider
		}
		t.Run(name, func(t *testing.T) {
			target := t.TempDir()
			writeTemplateProvider(t, target, provider)
			if _, err := ApplyTemplateInitialization(TemplateInitializationInput{
				TargetPath: target, ProjectType: TemplateProjectTypeGo,
			}); err != nil {
				t.Fatalf("apply: %v", err)
			}
			config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if string(config) != nexusCodeGraphMCPBlock {
				t.Fatalf("codegraph Codex config changed:\n%s", config)
			}
			openCode, err := os.ReadFile(filepath.Join(target, "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			if string(openCode) != string(templateOpenCode) {
				t.Fatalf("codegraph opencode.json changed:\n%s", openCode)
			}
			ignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(ignore), "graphify-out/") {
				t.Fatalf("codegraph .gitignore must not contain graphify-out/:\n%s", ignore)
			}
		})
	}

	t.Run("graphify", func(t *testing.T) {
		target := t.TempDir()
		writeTemplateProvider(t, target, "graphify")
		if _, err := ApplyTemplateInitialization(TemplateInitializationInput{
			TargetPath: target, ProjectType: TemplateProjectTypeGo,
		}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(config), "graphify-mcp") || strings.Contains(string(config), "codegraph") {
			t.Fatalf("graphify Codex config is wrong:\n%s", config)
		}
		var openCode map[string]any
		data, err := os.ReadFile(filepath.Join(target, "opencode.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &openCode); err != nil {
			t.Fatalf("decode opencode.json: %v", err)
		}
		mcp := openCode["mcp"].(map[string]any)
		graphify := mcp["graphify"].(map[string]any)
		codegraph := mcp["codegraph"].(map[string]any)
		if graphify["enabled"] != true || codegraph["enabled"] != false {
			t.Fatalf("unexpected opencode mcp settings: %s", data)
		}
		ignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(ignore), "graphify-out/") {
			t.Fatalf("graphify .gitignore must contain graphify-out/:\n%s", ignore)
		}

		writeTemplateProvider(t, target, "codegraph")
		if _, err := ApplyTemplateInitialization(TemplateInitializationInput{
			TargetPath: target, ProjectType: TemplateProjectTypeGo,
		}); err != nil {
			t.Fatalf("apply after switching back: %v", err)
		}
		config, err = os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(config), "graphify") || !strings.Contains(string(config), "[mcp_servers.codegraph]") {
			t.Fatalf("switching back left a Graphify block:\n%s", config)
		}
	})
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

func TestTemplateInitializationKeepsExistingOpenCodeForDefaultProvider(t *testing.T) {
	custom := "{\"mcp\":{\"codegraph\":{\"enabled\":false,\"type\":\"local\"}},\"theme\":\"x\"}\n"
	target := t.TempDir()
	path := filepath.Join(target, "opencode.json")
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	input := TemplateInitializationInput{TargetPath: target, ProjectType: TemplateProjectTypeGo}
	preview, err := PreviewTemplateInitialization(input)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	for _, write := range preview.Writes {
		if write.RelativePath == "opencode.json" && write.Action != "conflict" {
			t.Fatalf("opencode.json action = %q, want conflict", write.Action)
		}
	}
	if _, err := ApplyTemplateInitialization(input); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != custom {
		t.Fatalf("existing opencode.json was rewritten:\n%s", got)
	}
}
