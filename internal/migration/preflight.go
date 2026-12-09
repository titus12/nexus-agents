package migration

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	return command.CombinedOutput()
}

type PreflightItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Blocking bool   `json:"blocking"`
	Detail   string `json:"detail"`
	Hint     string `json:"hint"`
}

type PreflightReport struct {
	OK    bool            `json:"ok"`
	Items []PreflightItem `json:"items"`
}

type ProjectRef struct {
	ID          string `json:"id"`
	Root        string `json:"root"`
	ProjectType string `json:"projectType,omitempty"`
}

func (m *Migrator) Preflight(ctx context.Context, project ProjectRef) PreflightReport {
	report := PreflightReport{Items: make([]PreflightItem, 0, 5)}
	runner := m.runner()
	root := project.Root

	gitContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, gitErr := runner.Run(gitContext, root, "git", "rev-parse", "--is-inside-work-tree")
	cancel()
	report.Items = append(report.Items, preflightItem("git-repository", "Git 仓库", true, gitErr == nil,
		errorDetail(gitErr, "项目是 Git 仓库"), "在项目目录执行 git init 并提交一次"))

	graphifyOK, graphifyDetail := m.checkGraphify(ctx, runner, root)
	report.Items = append(report.Items, preflightItem("graphify", "graphify 与 Python", true, graphifyOK,
		graphifyDetail, "安装 graphify，并准备 Python 3.11.5 至 3.14"))

	mcpOK, mcpDetail := m.checkGraphifyMCP(ctx, runner, root)
	report.Items = append(report.Items, preflightItem("graphify-mcp", "graphify MCP 依赖", true, mcpOK,
		mcpDetail, "安装 graphify 的 MCP 依赖（mcp 包）"))

	generatorOK := m.generatorConfigured()
	report.Items = append(report.Items, preflightItem("generator", "OpenWiki 生成器", false, generatorOK,
		generatorDetail(generatorOK), "安装 OpenWiki 并配置其 provider（不影响迁移，只影响地图生成）"))

	report.OK = true
	for _, item := range report.Items {
		if item.Blocking && !item.OK {
			report.OK = false
		}
	}
	return report
}

func preflightItem(id, name string, blocking, ok bool, detail, hint string) PreflightItem {
	if strings.TrimSpace(detail) == "" {
		if ok {
			detail = "通过"
		} else {
			detail = "未通过"
		}
	}
	return PreflightItem{ID: id, Name: name, OK: ok, Blocking: blocking, Detail: detail, Hint: hint}
}

func errorDetail(err error, success string) string {
	if err == nil {
		return success
	}
	return boundedText(err.Error(), 300)
}

func generatorDetail(ok bool) string {
	if ok {
		return "OpenWiki 可用"
	}
	return "OpenWiki 不可用或未安装"
}

func (m *Migrator) checkGraphify(ctx context.Context, runner Runner, root string) (bool, string) {
	graphifyContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, graphifyErr := runner.Run(graphifyContext, root, "graphify", "--version")
	cancel()
	if graphifyErr != nil {
		return false, "graphify 不可用：" + boundedText(graphifyErr.Error(), 200)
	}
	pythonVersion, pythonErr := m.pythonVersion(ctx, runner, root)
	if pythonErr != nil {
		return false, plainOutput(pythonErr.Error())
	}
	major, minor, patch, ok := parsePythonVersion(pythonVersion)
	if !ok {
		return false, "无法识别 Python 版本：" + boundedText(pythonVersion, 120)
	}
	if !pythonVersionSupported(major, minor, patch) {
		return false, fmt.Sprintf("Python %d.%d.%d 不在 3.11.5 至 3.14 范围内", major, minor, patch)
	}
	return true, fmt.Sprintf("graphify 可用，Python %d.%d.%d", major, minor, patch)
}

func (m *Migrator) pythonVersion(ctx context.Context, runner Runner, root string) (string, error) {
	for _, name := range []string{"python", "python3"} {
		pythonContext, cancel := context.WithTimeout(ctx, 15*time.Second)
		output, err := runner.Run(pythonContext, root, name, "--version")
		cancel()
		if err == nil {
			return string(output), nil
		}
	}
	return "", fmt.Errorf("python 不可用")
}

var pythonVersionPattern = regexp.MustCompile(`Python\s+(\d+)\.(\d+)\.(\d+)`)

func parsePythonVersion(output string) (int, int, int, bool) {
	match := pythonVersionPattern.FindStringSubmatch(output)
	if match == nil {
		return 0, 0, 0, false
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	patch, _ := strconv.Atoi(match[3])
	return major, minor, patch, true
}

func pythonVersionSupported(major, minor, patch int) bool {
	if major != 3 {
		return false
	}
	if minor < 11 || minor > 14 {
		return false
	}
	if minor == 11 && patch < 5 {
		return false
	}
	return true
}

func (m *Migrator) checkGraphifyMCP(ctx context.Context, runner Runner, root string) (bool, string) {
	mcpContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := runner.Run(mcpContext, root, "graphify-mcp", "--graph", filepath.Join(root, ".nexus-mcp-check.json"))
	text := strings.ToLower(string(output))
	if strings.Contains(text, "mcp not installed") {
		return false, "graphify-mcp 缺少 mcp 依赖"
	}
	if err != nil && strings.TrimSpace(string(output)) == "" {
		return false, "graphify-mcp 不可用：" + boundedText(err.Error(), 200)
	}
	return true, "graphify MCP 依赖可用"
}

func plainOutput(value string) string { return strings.TrimSpace(value) }

func boundedText(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if limit <= 0 || len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "..."
}

// boundedOutputTail keeps the end of a command's output. A failing process reports the cause
// last, after pages of progress and warning lines, so the head is the part not worth keeping.
func boundedOutputTail(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if limit <= 0 || len(runes) <= limit {
		return string(runes)
	}
	return "..." + string(runes[len(runes)-limit:])
}
