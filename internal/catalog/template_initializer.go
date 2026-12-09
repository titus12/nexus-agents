package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	TemplateProjectTypeGeneral = "general"
	TemplateProjectTypeGo      = "go"
	TemplateProjectTypeUnity   = "unity"
	TemplateProjectTypeDotNet  = "dotnet"
)

func isSupportedTemplateProjectType(projectType string) bool {
	switch strings.ToLower(strings.TrimSpace(projectType)) {
	case TemplateProjectTypeGeneral, TemplateProjectTypeGo, TemplateProjectTypeUnity, TemplateProjectTypeDotNet:
		return true
	default:
		return false
	}
}

func normalizeStoredTemplateProjectType(projectType string) string {
	projectType = strings.ToLower(strings.TrimSpace(projectType))
	if !isSupportedTemplateProjectType(projectType) {
		return TemplateProjectTypeGeneral
	}
	return projectType
}

type TemplateInitializationInput struct {
	TargetPath  string `json:"targetPath"`
	ProjectType string `json:"projectType"`
}

type TemplateInitializationWrite struct {
	RelativePath string `json:"relativePath"`
	SourcePath   string `json:"sourcePath,omitempty"`
	Action       string `json:"action"`
	Reason       string `json:"reason,omitempty"`
}

type TemplateInitializationSummary struct {
	Create    int `json:"create"`
	Update    int `json:"update"`
	Unchanged int `json:"unchanged"`
	Conflict  int `json:"conflict"`
	Protected int `json:"protected"`
}

type TemplateInitializationPreview struct {
	PlanID      string                        `json:"planId,omitempty"`
	TargetPath  string                        `json:"targetPath"`
	ProjectType string                        `json:"projectType"`
	Summary     TemplateInitializationSummary `json:"summary"`
	Writes      []TemplateInitializationWrite `json:"writes"`
}

type TemplateInitializationResult struct {
	TargetPath  string                        `json:"targetPath"`
	ProjectType string                        `json:"projectType"`
	Summary     TemplateInitializationSummary `json:"summary"`
	Writes      []TemplateInitializationWrite `json:"writes"`
}

func PreviewTemplateInitialization(input TemplateInitializationInput) (TemplateInitializationPreview, error) {
	targetPath, projectType, err := validateTemplateInitializationInput(input)
	if err != nil {
		return TemplateInitializationPreview{}, err
	}

	templateRoot := resolveDataPath("templates")
	sourceFiles, err := initializationSourceFiles(templateRoot, projectType)
	if err != nil {
		return TemplateInitializationPreview{}, err
	}

	preview := TemplateInitializationPreview{
		TargetPath:  targetPath,
		ProjectType: projectType,
		Writes:      make([]TemplateInitializationWrite, 0, len(sourceFiles)+2),
	}
	for _, sourcePath := range sourceFiles {
		relativePath, err := filepath.Rel(templateRoot, sourcePath)
		if err != nil {
			return TemplateInitializationPreview{}, fmt.Errorf("derive template relative path: %w", err)
		}
		relativePath = filepath.ToSlash(relativePath)
		if isProtectedTemplateInitializationPath(relativePath) {
			preview.Writes = append(preview.Writes, TemplateInitializationWrite{
				RelativePath: relativePath,
				SourcePath:   filepath.ToSlash(sourcePath),
				Action:       "protected",
				Reason:       "KnowledgeBase/project is never initialized or overwritten.",
			})
			preview.Summary.Protected++
			continue
		}
		// opencode.json is always merged so the graphify server is enabled without
		// replacing other user entries.
		if relativePath == "opencode.json" {
			openCodeWrite, err := templateInitializationOpenCodeWrite(targetPath)
			if err != nil {
				return TemplateInitializationPreview{}, err
			}
			openCodeWrite.SourcePath = filepath.ToSlash(sourcePath)
			preview.Writes = append(preview.Writes, openCodeWrite)
			switch openCodeWrite.Action {
			case "create":
				preview.Summary.Create++
			case "update":
				preview.Summary.Update++
			case "unchanged":
				preview.Summary.Unchanged++
			case "conflict":
				preview.Summary.Conflict++
			}
			continue
		}
		target, err := safeTemplateInitializationTarget(targetPath, relativePath)
		if err != nil {
			return TemplateInitializationPreview{}, err
		}
		action, reason, err := templateInitializationAction(sourcePath, target)
		if err != nil {
			return TemplateInitializationPreview{}, err
		}
		preview.Writes = append(preview.Writes, TemplateInitializationWrite{
			RelativePath: relativePath,
			SourcePath:   filepath.ToSlash(sourcePath),
			Action:       action,
			Reason:       reason,
		})
		switch action {
		case "create":
			preview.Summary.Create++
		case "unchanged":
			preview.Summary.Unchanged++
		case "conflict":
			preview.Summary.Conflict++
		}
	}
	preview.Writes = append(preview.Writes, TemplateInitializationWrite{
		RelativePath: "KnowledgeBase/project/",
		Action:       "protected",
		Reason:       "KnowledgeBase/project is never initialized or overwritten.",
	})
	preview.Summary.Protected++
	codexConfigWrite, err := templateInitializationCodexConfigWrite(targetPath)
	if err != nil {
		return TemplateInitializationPreview{}, err
	}
	preview.Writes = append(preview.Writes, codexConfigWrite)
	switch codexConfigWrite.Action {
	case "create":
		preview.Summary.Create++
	case "update":
		preview.Summary.Update++
	case "unchanged":
		preview.Summary.Unchanged++
	case "conflict":
		preview.Summary.Conflict++
	}
	mcpWrite, err := templateInitializationMCPWrite(targetPath)
	if err != nil {
		return TemplateInitializationPreview{}, err
	}
	preview.Writes = append(preview.Writes, mcpWrite)
	switch mcpWrite.Action {
	case "create":
		preview.Summary.Create++
	case "update":
		preview.Summary.Update++
	case "unchanged":
		preview.Summary.Unchanged++
	case "conflict":
		preview.Summary.Conflict++
	}
	gitignoreWrite, err := templateInitializationGitignoreWrite(targetPath)
	if err != nil {
		return TemplateInitializationPreview{}, err
	}
	preview.Writes = append(preview.Writes, gitignoreWrite)
	switch gitignoreWrite.Action {
	case "create":
		preview.Summary.Create++
	case "update":
		preview.Summary.Update++
	case "unchanged":
		preview.Summary.Unchanged++
	}
	sort.Slice(preview.Writes, func(i, j int) bool {
		return preview.Writes[i].RelativePath < preview.Writes[j].RelativePath
	})
	return preview, nil
}

func ApplyTemplateInitialization(input TemplateInitializationInput) (TemplateInitializationResult, error) {
	preview, err := PreviewTemplateInitialization(input)
	if err != nil {
		return TemplateInitializationResult{}, err
	}
	if err := os.MkdirAll(preview.TargetPath, 0o755); err != nil {
		return TemplateInitializationResult{}, fmt.Errorf("create target root: %w", err)
	}
	result := TemplateInitializationResult{
		TargetPath:  preview.TargetPath,
		ProjectType: preview.ProjectType,
		Writes:      make([]TemplateInitializationWrite, 0, len(preview.Writes)),
	}
	for _, write := range preview.Writes {
		switch write.Action {
		case "protected", "unchanged", "conflict":
			result.Writes = append(result.Writes, write)
		case "update":
			switch write.RelativePath {
			case ".gitignore":
				data, err := mergedTemplateInitializationGitignore(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, ".gitignore"), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .gitignore: %w", err)
				}
			case ".codex/config.toml":
				data, err := mergedTemplateInitializationCodexConfig(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				target := filepath.Join(preview.TargetPath, ".codex", "config.toml")
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("create .codex directory: %w", err)
				}
				if err := os.WriteFile(target, data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .codex/config.toml: %w", err)
				}
			case "opencode.json":
				data, err := mergedTemplateInitializationOpenCode(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, "opencode.json"), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write opencode.json: %w", err)
				}
			case templateMCPRelativePath:
				data, err := mergedTemplateInitializationMCP(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, templateMCPRelativePath), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .mcp.json: %w", err)
				}
			default:
				return TemplateInitializationResult{}, fmt.Errorf("unsupported initialization update %s", write.RelativePath)
			}
			result.Writes = append(result.Writes, write)
		case "create":
			if write.RelativePath == ".gitignore" {
				data, err := mergedTemplateInitializationGitignore(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, ".gitignore"), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .gitignore: %w", err)
				}
				result.Writes = append(result.Writes, write)
				continue
			}
			if write.RelativePath == "opencode.json" {
				data, err := mergedTemplateInitializationOpenCode(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, "opencode.json"), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write opencode.json: %w", err)
				}
				result.Writes = append(result.Writes, write)
				continue
			}
			if write.RelativePath == ".codex/config.toml" {
				data, err := mergedTemplateInitializationCodexConfig(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				target := filepath.Join(preview.TargetPath, ".codex", "config.toml")
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("create .codex directory: %w", err)
				}
				if err := os.WriteFile(target, data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .codex/config.toml: %w", err)
				}
				result.Writes = append(result.Writes, write)
				continue
			}
			if write.RelativePath == templateMCPRelativePath {
				data, err := mergedTemplateInitializationMCP(preview.TargetPath)
				if err != nil {
					return TemplateInitializationResult{}, err
				}
				if err := os.WriteFile(filepath.Join(preview.TargetPath, templateMCPRelativePath), data, 0o644); err != nil {
					return TemplateInitializationResult{}, fmt.Errorf("write .mcp.json: %w", err)
				}
				result.Writes = append(result.Writes, write)
				continue
			}
			target, err := safeTemplateInitializationTarget(preview.TargetPath, write.RelativePath)
			if err != nil {
				return TemplateInitializationResult{}, err
			}
			action, reason, err := templateInitializationAction(filepath.FromSlash(write.SourcePath), target)
			if err != nil {
				return TemplateInitializationResult{}, err
			}
			if action != "create" {
				write.Action = action
				write.Reason = reason
				result.Writes = append(result.Writes, write)
				continue
			}
			data, err := os.ReadFile(filepath.FromSlash(write.SourcePath))
			if err != nil {
				return TemplateInitializationResult{}, fmt.Errorf("read template source %s: %w", write.SourcePath, err)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return TemplateInitializationResult{}, fmt.Errorf("create target directory for %s: %w", write.RelativePath, err)
			}
			if err := os.WriteFile(target, data, 0o644); err != nil {
				return TemplateInitializationResult{}, fmt.Errorf("write template target %s: %w", write.RelativePath, err)
			}
			result.Writes = append(result.Writes, write)
		default:
			return TemplateInitializationResult{}, fmt.Errorf("unsupported initialization action %q", write.Action)
		}
	}
	for _, write := range result.Writes {
		switch write.Action {
		case "create":
			result.Summary.Create++
		case "update":
			result.Summary.Update++
		case "unchanged":
			result.Summary.Unchanged++
		case "conflict":
			result.Summary.Conflict++
		case "protected":
			result.Summary.Protected++
		}
	}
	return result, nil
}

const nexusGitignoreBlock = `# >>> Nexus Agents AI configuration >>>
AGENTS.md
.claude/
.codex/
.agents/
.opencode/
opencode.json
.mcp.json
graphify-out/

# Generated/shared KnowledgeBase configuration
KnowledgeBase/*
!KnowledgeBase/Setting.yaml
!KnowledgeBase/project/
!KnowledgeBase/project/**
# <<< Nexus Agents AI configuration <<<
`

const nexusGraphifyMCPBlock = `# >>> Nexus Graphify MCP >>>
[mcp_servers.graphify]
command = "graphify-mcp"
args = ["--graph", "graphify-out/graph.json"]
startup_timeout_sec = 30
tool_timeout_sec = 60
# <<< Nexus Graphify MCP <<<
`

// The CodeGraph markers identify blocks written by earlier Nexus versions. They are only
// removed on merge and are never written again.
const (
	codexCodeGraphBegin = "# >>> Nexus CodeGraph MCP >>>"
	codexCodeGraphEnd   = "# <<< Nexus CodeGraph MCP <<<"
	codexGraphifyBegin  = "# >>> Nexus Graphify MCP >>>"
	codexGraphifyEnd    = "# <<< Nexus Graphify MCP <<<"
)

func templateInitializationGitignoreBlock() string {
	return nexusGitignoreBlock
}

func templateInitializationCodexBlock() string {
	return nexusGraphifyMCPBlock
}

func templateInitializationGitignoreWrite(targetRoot string) (TemplateInitializationWrite, error) {
	return templateInitializationGitignoreWriteFor(targetRoot)
}

func mergedTemplateInitializationGitignore(targetRoot string) ([]byte, error) {
	return mergedTemplateInitializationGitignoreFor(targetRoot)
}

func templateInitializationGitignoreWriteFor(targetRoot string) (TemplateInitializationWrite, error) {
	target := filepath.Join(targetRoot, ".gitignore")
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return TemplateInitializationWrite{
			RelativePath: ".gitignore",
			Action:       "create",
			Reason:       "Creates the Nexus AI configuration ignore block.",
		}, nil
	}
	if err != nil {
		return TemplateInitializationWrite{}, fmt.Errorf("read .gitignore: %w", err)
	}
	merged := mergeTemplateInitializationGitignore(string(data), templateInitializationGitignoreBlock())
	if string(data) == string(merged) {
		return TemplateInitializationWrite{
			RelativePath: ".gitignore",
			Action:       "unchanged",
			Reason:       "The Nexus AI configuration ignore block is already current.",
		}, nil
	}
	return TemplateInitializationWrite{
		RelativePath: ".gitignore",
		Action:       "update",
		Reason:       "Appends or refreshes the Nexus AI configuration ignore block without replacing existing rules.",
	}, nil
}

func mergedTemplateInitializationGitignoreFor(targetRoot string) ([]byte, error) {
	target := filepath.Join(targetRoot, ".gitignore")
	block := templateInitializationGitignoreBlock()
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return []byte(block), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read .gitignore: %w", err)
	}
	return mergeTemplateInitializationGitignore(string(data), block), nil
}

func mergeTemplateInitializationGitignore(existing, block string) []byte {
	const begin = "# >>> Nexus Agents AI configuration >>>"
	const end = "# <<< Nexus Agents AI configuration <<<"
	text := strings.ReplaceAll(existing, "\r\n", "\n")
	if start := strings.Index(text, begin); start >= 0 {
		if finish := strings.Index(text[start:], end); finish >= 0 {
			finish += start + len(end)
			text = strings.TrimRight(text[:start]+text[finish:], "\n")
		}
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return []byte(block)
	}
	return []byte(text + "\n\n" + block)
}

func templateInitializationCodexConfigWrite(targetRoot string) (TemplateInitializationWrite, error) {
	target := filepath.Join(targetRoot, ".codex", "config.toml")
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return TemplateInitializationWrite{
			RelativePath: ".codex/config.toml",
			Action:       "create",
			Reason:       "Creates the project-scoped structure MCP server configuration.",
		}, nil
	}
	if err != nil {
		return TemplateInitializationWrite{}, fmt.Errorf("read .codex/config.toml: %w", err)
	}
	text := string(data)
	for _, managed := range [][2]string{{codexCodeGraphBegin, codexCodeGraphEnd}, {codexGraphifyBegin, codexGraphifyEnd}} {
		if strings.Contains(text, managed[0]) && !strings.Contains(text, managed[1]) {
			return TemplateInitializationWrite{
				RelativePath: ".codex/config.toml",
				Action:       "conflict",
				Reason:       "A Nexus structure MCP block is incomplete; it will not be overwritten.",
			}, nil
		}
	}
	if strings.Contains(text, codexCodeGraphBegin) || strings.Contains(text, codexGraphifyBegin) {
		if text == string(mergeTemplateInitializationCodexConfigText(text)) {
			return TemplateInitializationWrite{
				RelativePath: ".codex/config.toml",
				Action:       "unchanged",
				Reason:       "The managed structure MCP configuration is already current.",
			}, nil
		}
		return TemplateInitializationWrite{
			RelativePath: ".codex/config.toml",
			Action:       "update",
			Reason:       "Refreshes the managed structure MCP configuration without replacing other project settings.",
		}, nil
	}
	for _, provider := range []string{"graphify"} {
		table := "[mcp_servers." + provider + "]"
		if strings.Contains(text, table) || strings.Contains(text, `[mcp_servers."`+provider+`"]`) {
			return TemplateInitializationWrite{
				RelativePath: ".codex/config.toml",
				Action:       "conflict",
				Reason:       "Project config already defines mcp_servers." + provider + " outside the Nexus managed block; it will not be overwritten.",
			}, nil
		}
	}
	return TemplateInitializationWrite{
		RelativePath: ".codex/config.toml",
		Action:       "update",
		Reason:       "Appends the managed structure MCP configuration without replacing other project settings.",
	}, nil
}

func mergedTemplateInitializationCodexConfig(targetRoot string) ([]byte, error) {
	target := filepath.Join(targetRoot, ".codex", "config.toml")
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return []byte(templateInitializationCodexBlock()), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read .codex/config.toml: %w", err)
	}
	return mergeTemplateInitializationCodexConfigText(string(data)), nil
}

func mergeTemplateInitializationCodexConfigText(existing string) []byte {
	text := strings.ReplaceAll(existing, "\r\n", "\n")
	for _, managed := range [][2]string{{codexCodeGraphBegin, codexCodeGraphEnd}, {codexGraphifyBegin, codexGraphifyEnd}} {
		start := strings.Index(text, managed[0])
		if start < 0 {
			continue
		}
		finish := strings.Index(text[start:], managed[1])
		if finish < 0 {
			continue
		}
		finish += start + len(managed[1])
		text = strings.TrimRight(text[:start]+text[finish:], "\n")
	}
	block := templateInitializationCodexBlock()
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return []byte(block)
	}
	return []byte(text + "\n\n" + block)
}

func templateInitializationOpenCodeWrite(targetRoot string) (TemplateInitializationWrite, error) {
	target := filepath.Join(targetRoot, "opencode.json")
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return TemplateInitializationWrite{
			RelativePath: "opencode.json",
			Action:       "create",
			Reason:       "Creates the project-scoped MCP configuration with the graphify server.",
		}, nil
	}
	if err != nil {
		return TemplateInitializationWrite{}, fmt.Errorf("read opencode.json: %w", err)
	}
	merged, err := openCodeContent(data)
	if err != nil {
		return TemplateInitializationWrite{}, err
	}
	if string(data) == string(merged) {
		return TemplateInitializationWrite{
			RelativePath: "opencode.json",
			Action:       "unchanged",
			Reason:       "The project MCP configuration already enables graphify.",
		}, nil
	}
	return TemplateInitializationWrite{
		RelativePath: "opencode.json",
		Action:       "update",
		Reason:       "Enables the graphify MCP server and removes the retired CodeGraph entry while preserving other OpenCode settings.",
	}, nil
}

func mergedTemplateInitializationOpenCode(targetRoot string) ([]byte, error) {
	target := filepath.Join(targetRoot, "opencode.json")
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		templatePath := resolveDataPath(filepath.Join("templates", "opencode.json"))
		templateData, readErr := os.ReadFile(templatePath)
		if readErr != nil {
			return nil, fmt.Errorf("read template opencode.json: %w", readErr)
		}
		return openCodeContent(templateData)
	}
	if err != nil {
		return nil, fmt.Errorf("read opencode.json: %w", err)
	}
	return openCodeContent(data)
}

func openCodeContent(base []byte) ([]byte, error) {
	var document map[string]any
	if err := json.Unmarshal(base, &document); err != nil {
		return nil, fmt.Errorf("parse opencode.json: %w", err)
	}
	mcp, _ := document["mcp"].(map[string]any)
	if mcp == nil {
		mcp = map[string]any{}
	}
	if codeGraph, ok := mcp["codegraph"].(map[string]any); ok && stringListEquals(codeGraph["command"], "codegraph", "serve", "--mcp") {
		delete(mcp, "codegraph")
	}
	graphify, _ := mcp["graphify"].(map[string]any)
	if graphify == nil {
		graphify = map[string]any{
			"type": "local", "command": []string{"graphify-mcp", "--graph", "graphify-out/graph.json"}, "timeout": 30000,
		}
	}
	graphify["enabled"] = true
	mcp["graphify"] = graphify
	document["mcp"] = mcp
	merged, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(merged, '\n'), nil
}

const templateMCPRelativePath = ".mcp.json"

func templateInitializationMCPWrite(targetRoot string) (TemplateInitializationWrite, error) {
	target := filepath.Join(targetRoot, templateMCPRelativePath)
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return TemplateInitializationWrite{
			RelativePath: templateMCPRelativePath,
			Action:       "create",
			Reason:       "Creates the Claude Code project MCP configuration.",
		}, nil
	}
	if err != nil {
		return TemplateInitializationWrite{}, fmt.Errorf("read .mcp.json: %w", err)
	}
	merged, err := mergedMCPContent(data)
	if err != nil {
		return TemplateInitializationWrite{
			RelativePath: templateMCPRelativePath,
			Action:       "conflict",
			Reason:       "Project .mcp.json is not valid JSON; it will not be overwritten.",
		}, nil
	}
	if string(data) == string(merged) {
		return TemplateInitializationWrite{
			RelativePath: templateMCPRelativePath,
			Action:       "unchanged",
			Reason:       "The project MCP configuration already contains the graphify server.",
		}, nil
	}
	return TemplateInitializationWrite{
		RelativePath: templateMCPRelativePath,
		Action:       "update",
		Reason:       "Adds the graphify MCP server and removes the retired CodeGraph entry while preserving other project settings.",
	}, nil
}

func mergedTemplateInitializationMCP(targetRoot string) ([]byte, error) {
	target := filepath.Join(targetRoot, templateMCPRelativePath)
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return mergedMCPContent([]byte("{}"))
	}
	if err != nil {
		return nil, fmt.Errorf("read .mcp.json: %w", err)
	}
	return mergedMCPContent(data)
}

func mergedMCPContent(base []byte) ([]byte, error) {
	var document map[string]any
	if err := json.Unmarshal(base, &document); err != nil {
		return nil, fmt.Errorf("parse .mcp.json: %w", err)
	}
	servers, _ := document["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if codeGraph, ok := servers["codegraph"].(map[string]any); ok && codeGraph["command"] == "codegraph" && stringListEquals(codeGraph["args"], "serve", "--mcp") {
		delete(servers, "codegraph")
	}
	if _, ok := servers["graphify"]; !ok {
		servers["graphify"] = map[string]any{
			"command": "graphify-mcp",
			"args":    []string{"--graph", "graphify-out/graph.json"},
		}
	}
	document["mcpServers"] = servers
	merged, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(merged, '\n'), nil
}

// stringListEquals reports whether value is a JSON string list equal to want. It is used to
// recognize the CodeGraph server definition earlier Nexus versions wrote; any other definition
// is the user's own configuration and is left alone.
func stringListEquals(value any, want ...string) bool {
	items, ok := value.([]any)
	if !ok || len(items) != len(want) {
		return false
	}
	for index, item := range items {
		if text, ok := item.(string); !ok || text != want[index] {
			return false
		}
	}
	return true
}

func validateTemplateInitializationInput(input TemplateInitializationInput) (string, string, error) {
	targetPath := strings.TrimSpace(input.TargetPath)
	if targetPath == "" {
		return "", "", fmt.Errorf("target path is empty")
	}
	absolutePath, err := filepath.Abs(targetPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve target path: %w", err)
	}
	stat, err := os.Stat(absolutePath)
	if err != nil && !os.IsNotExist(err) {
		return "", "", fmt.Errorf("stat target path: %w", err)
	}
	if err == nil && !stat.IsDir() {
		return "", "", fmt.Errorf("target path %s is not a directory", absolutePath)
	}
	projectType := strings.ToLower(strings.TrimSpace(input.ProjectType))
	switch projectType {
	case TemplateProjectTypeGeneral, TemplateProjectTypeGo, TemplateProjectTypeUnity, TemplateProjectTypeDotNet:
		return absolutePath, projectType, nil
	default:
		return "", "", fmt.Errorf("unsupported project type %q", input.ProjectType)
	}
}

func initializationSourceFiles(templateRoot string, projectType string) ([]string, error) {
	files := []string{}
	err := filepath.Walk(templateRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info == nil || info.IsDir() {
			return nil
		}
		relativePath, err := filepath.Rel(templateRoot, path)
		if err != nil {
			return err
		}
		if includeTemplateInitializationPath(filepath.ToSlash(relativePath), projectType) && !isProtectedTemplateInitializationPath(filepath.ToSlash(relativePath)) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read template sources: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

func includeTemplateInitializationPath(relativePath string, projectType string) bool {
	if strings.HasPrefix(relativePath, ".opencode/commands/wf-go-") {
		return projectType == TemplateProjectTypeGo
	}
	if strings.HasPrefix(relativePath, ".opencode/commands/wf-unity-") {
		return projectType == TemplateProjectTypeUnity
	}
	if strings.HasPrefix(relativePath, ".opencode/commands/wf-dotnet-") {
		return projectType == TemplateProjectTypeDotNet
	}
	if relativePath == "AGENTS.md" ||
		relativePath == "opencode.json" ||
		strings.HasPrefix(relativePath, "KnowledgeBase/") ||
		strings.HasPrefix(relativePath, ".agents/skills/nexus-") ||
		strings.HasPrefix(relativePath, ".claude/rules/01-communication.md") ||
		relativePath == ".claude/rules/coding.md" ||
		strings.HasPrefix(relativePath, ".claude/rules/test-driven-change.md") ||
		strings.HasPrefix(relativePath, ".claude/rules/knowledge-retrieval.md") ||
		strings.HasPrefix(relativePath, ".opencode/commands/") {
		return true
	}
	return projectTypeSpecificTemplatePath(relativePath, projectType)
}

func isProjectTypeSpecificTemplatePath(relativePath string) bool {
	return projectTypeSpecificTemplatePath(relativePath, TemplateProjectTypeGo) ||
		projectTypeSpecificTemplatePath(relativePath, TemplateProjectTypeUnity) ||
		projectTypeSpecificTemplatePath(relativePath, TemplateProjectTypeDotNet)
}

func projectTypeSpecificTemplatePath(relativePath string, projectType string) bool {
	switch projectType {
	case TemplateProjectTypeGo:
		return strings.HasPrefix(relativePath, ".claude/rules/go-") ||
			strings.HasPrefix(relativePath, ".claude/skills/review-feedback/")
	case TemplateProjectTypeUnity:
		return relativePath == ".graphifyignore" ||
			strings.HasPrefix(relativePath, ".claude/rules/unity-") ||
			strings.HasPrefix(relativePath, ".claude/skills/review-feedback/")
	case TemplateProjectTypeDotNet:
		return strings.HasPrefix(relativePath, ".claude/rules/dotnet-") ||
			strings.HasPrefix(relativePath, ".claude/skills/review-feedback/")
	default:
		return false
	}
}

func isProtectedTemplateInitializationPath(relativePath string) bool {
	normalized := filepath.ToSlash(filepath.Clean(relativePath))
	return normalized == "KnowledgeBase/Setting.yaml" ||
		normalized == "KnowledgeBase/project" ||
		strings.HasPrefix(normalized, "KnowledgeBase/project/")
}

func safeTemplateInitializationTarget(targetRoot string, relativePath string) (string, error) {
	if filepath.IsAbs(relativePath) || isProtectedTemplateInitializationPath(filepath.ToSlash(relativePath)) {
		return "", fmt.Errorf("refusing protected or absolute initialization path %s", relativePath)
	}
	target := filepath.Join(targetRoot, filepath.FromSlash(relativePath))
	relative, err := filepath.Rel(targetRoot, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("initialization path escapes target root: %s", relativePath)
	}
	return target, nil
}

func templateInitializationAction(sourcePath string, targetPath string) (string, string, error) {
	sourceData, err := os.ReadFile(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("read template source %s: %w", sourcePath, err)
	}
	targetData, err := os.ReadFile(targetPath)
	if os.IsNotExist(err) {
		return "create", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read target file %s: %w", targetPath, err)
	}
	if bytes.Equal(sourceData, targetData) {
		return "unchanged", "Target content already matches the template.", nil
	}
	return "conflict", "Target file exists with different content; it will not be overwritten.", nil
}
