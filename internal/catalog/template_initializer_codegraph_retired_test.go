package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInitializerFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readInitializerJSON(t *testing.T, root, relative string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode %s: %v\n%s", relative, err, data)
	}
	return document
}

// CodeGraph is no longer managed: configuration that Nexus itself wrote earlier is removed,
// graphify and unrelated settings stay, and the result is stable on the next preview.
func TestApplyTemplateInitializationRemovesManagedCodeGraphConfig(t *testing.T) {
	target := t.TempDir()
	writeInitializerFixture(t, target, ".codex/config.toml", ""+
		"model = \"gpt-5.4\"\n\n"+
		"# >>> Nexus CodeGraph MCP >>>\n[mcp_servers.codegraph]\ncommand = \"codegraph\"\nargs = [\"serve\", \"--mcp\"]\nstartup_timeout_sec = 30\ntool_timeout_sec = 60\n# <<< Nexus CodeGraph MCP <<<\n"+
		"# >>> Nexus Graphify MCP >>>\n[mcp_servers.graphify]\ncommand = \"graphify-mcp\"\nargs = [\"--graph\", \"graphify-out/graph.json\"]\nstartup_timeout_sec = 30\ntool_timeout_sec = 60\n# <<< Nexus Graphify MCP <<<\n")
	writeInitializerFixture(t, target, ".mcp.json", `{"mcpServers":{`+
		`"codegraph":{"command":"codegraph","args":["serve","--mcp"]},`+
		`"graphify":{"command":"graphify-mcp","args":["--graph","graphify-out/graph.json"]},`+
		`"other":{"command":"other"}}}`)
	writeInitializerFixture(t, target, "opencode.json", `{"theme":"x","mcp":{`+
		`"codegraph":{"type":"local","command":["codegraph","serve","--mcp"],"enabled":true,"timeout":30000},`+
		`"graphify":{"type":"local","command":["graphify-mcp","--graph","graphify-out/graph.json"],"enabled":true,"timeout":30000}}}`)

	for _, relative := range []string{".codex/config.toml", ".mcp.json", "opencode.json"} {
		preview, err := PreviewTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: TemplateProjectTypeGeneral})
		if err != nil {
			t.Fatalf("preview: %v", err)
		}
		assertInitializationAction(t, preview, relative, "update")
	}
	if _, err := ApplyTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: TemplateProjectTypeGeneral}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	config, err := os.ReadFile(filepath.Join(target, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(config), "odeGraph") || strings.Contains(string(config), "codegraph") {
		t.Fatalf("managed CodeGraph block was not removed:\n%s", config)
	}
	for _, expected := range []string{`model = "gpt-5.4"`, "# >>> Nexus Graphify MCP >>>", "[mcp_servers.graphify]"} {
		if !strings.Contains(string(config), expected) {
			t.Fatalf("codex config lost %q:\n%s", expected, config)
		}
	}

	servers, _ := readInitializerJSON(t, target, ".mcp.json")["mcpServers"].(map[string]any)
	if servers["codegraph"] != nil || servers["graphify"] == nil || servers["other"] == nil {
		t.Fatalf(".mcp.json servers = %#v", servers)
	}
	openCode := readInitializerJSON(t, target, "opencode.json")
	mcp, _ := openCode["mcp"].(map[string]any)
	if mcp["codegraph"] != nil || mcp["graphify"] == nil || openCode["theme"] != "x" {
		t.Fatalf("opencode.json = %#v", openCode)
	}

	preview, err := PreviewTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: TemplateProjectTypeGeneral})
	if err != nil {
		t.Fatalf("preview after cleanup: %v", err)
	}
	for _, relative := range []string{".codex/config.toml", ".mcp.json", "opencode.json"} {
		assertInitializationAction(t, preview, relative, "unchanged")
	}
}

// An entry whose command differs from the one Nexus wrote is the user's own configuration.
func TestApplyTemplateInitializationKeepsCustomCodeGraphServerEntries(t *testing.T) {
	target := t.TempDir()
	writeInitializerFixture(t, target, ".mcp.json", `{"mcpServers":{"codegraph":{"command":"custom-codegraph","args":["serve"]}}}`)
	writeInitializerFixture(t, target, "opencode.json", `{"mcp":{"codegraph":{"type":"local","command":["custom-codegraph"],"enabled":false}}}`)

	if _, err := ApplyTemplateInitialization(TemplateInitializationInput{TargetPath: target, ProjectType: TemplateProjectTypeGeneral}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	servers, _ := readInitializerJSON(t, target, ".mcp.json")["mcpServers"].(map[string]any)
	custom, _ := servers["codegraph"].(map[string]any)
	if custom["command"] != "custom-codegraph" || servers["graphify"] == nil {
		t.Fatalf(".mcp.json servers = %#v", servers)
	}
	mcp, _ := readInitializerJSON(t, target, "opencode.json")["mcp"].(map[string]any)
	customOpenCode, _ := mcp["codegraph"].(map[string]any)
	if customOpenCode["enabled"] != false || mcp["graphify"] == nil {
		t.Fatalf("opencode mcp = %#v", mcp)
	}
}
