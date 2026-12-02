package migration

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const integrationTimeout = 60 * time.Second

// retiredRoutingRuleHeading is the first line of the structure-query-routing rule Nexus
// templates used to write. A rule with another heading is the project's own and is kept.
const retiredRoutingRuleHeading = "# 结构查询路由"

const retiredRoutingRulePath = ".claude/rules/structure-query-routing.md"

type integrationInstaller struct {
	id     string
	name   string
	args   []string
	writes string
}

// integrationInstallers are graphify's official installers. Each is idempotent: running it
// again replaces its own section or hook instead of adding a second one, and the three
// assistant installers share one `## graphify` section in AGENTS.md.
var integrationInstallers = []integrationInstaller{
	{
		id: "claude", name: "Claude Code 集成", args: []string{"claude", "install"},
		writes: "AGENTS.md 的 graphify 段落、.claude/settings.json（搜索与读取前的提示 hook）",
	},
	{
		id: "codex", name: "Codex 集成", args: []string{"codex", "install"},
		writes: "AGENTS.md 的 graphify 段落、.codex/hooks.json",
	},
	{
		id: "opencode", name: "OpenCode 集成", args: []string{"opencode", "install"},
		writes: "AGENTS.md 的 graphify 段落、.opencode/plugins/graphify.js",
	},
	{
		id: "git-hooks", name: "git hook 自动重建图", args: []string{"hook", "install"},
		writes: ".git/hooks 下的 post-commit、post-checkout、post-merge、post-rewrite，git 合并驱动配置，" +
			"以及仓库根目录新增的 .gitattributes（未跟踪，是否提交由你决定）",
	},
}

// integrationSnapshotPaths are the project files the installers create or change, including the
// `.graphify-bak` copies graphify keeps when it rewrites an existing settings file. Migration
// snapshots them so a failed run can restore or delete each one. Git hooks and the merge driver
// live inside .git and are removed with `graphify hook uninstall` instead.
var integrationSnapshotPaths = []string{
	"AGENTS.md",
	// graphify's claude installer writes the assistant instructions to CLAUDE.md or
	// .claude/CLAUDE.md when either already exists, so the snapshot has to cover them too.
	"CLAUDE.md",
	".claude/CLAUDE.md",
	".claude/AGENTS.md",
	".claude/settings.json",
	".claude/settings.json.graphify-bak",
	".codex/hooks.json",
	".codex/hooks.json.graphify-bak",
	".opencode/plugins/graphify.js",
	".gitattributes",
	retiredRoutingRulePath,
}

// InstallIntegration installs graphify's official assistant integration into root. On failure
// the returned steps end with the failed one; earlier steps stay in the list so the caller can
// report what was already written.
func InstallIntegration(ctx context.Context, runner Runner, root string) ([]MigrateStep, error) {
	steps := make([]MigrateStep, 0, len(integrationInstallers))
	for _, installer := range integrationInstallers {
		stepID := "integration-" + installer.id
		runContext, cancel := context.WithTimeout(ctx, integrationTimeout)
		output, err := runner.Run(runContext, root, "graphify", installer.args...)
		cancel()
		if err != nil {
			detail := boundedText(strings.TrimSpace(err.Error()+" "+string(output)), 300)
			steps = append(steps, MigrateStep{ID: stepID, Name: installer.name, Status: "failed", Detail: detail})
			return steps, fmt.Errorf("graphify %s: %w", strings.Join(installer.args, " "), err)
		}
		steps = append(steps, MigrateStep{ID: stepID, Name: installer.name, Status: "ok", Detail: "已写入：" + installer.writes})
	}
	return steps, nil
}

// InstallIntegration installs graphify's official assistant integration with the migrator's runner.
func (m *Migrator) InstallIntegration(ctx context.Context, root string) ([]MigrateStep, error) {
	return InstallIntegration(ctx, m.runner(), root)
}

// InstallIntegrationWithRollback installs graphify's official integration and restores every file
// it touched when an installer fails, so the import flow never leaves a half-written integration.
// Git hooks are removed by `graphify hook uninstall` only when this call installed them.
func (m *Migrator) InstallIntegrationWithRollback(ctx context.Context, project ProjectRef) ([]MigrateStep, error) {
	if strings.TrimSpace(project.ID) == "" || strings.TrimSpace(project.Root) == "" {
		err := fmt.Errorf("project id and root are required")
		return []MigrateStep{{ID: "snapshot", Name: "项目快照", Status: "failed", Detail: boundedText(err.Error(), 300)}}, err
	}
	log, err := newIntegrationLog(project)
	if err != nil {
		return []MigrateStep{{ID: "snapshot", Name: "项目快照", Status: "failed", Detail: boundedText(err.Error(), 300)}}, err
	}
	steps, installErr := m.InstallIntegration(ctx, project.Root)
	if installErr == nil {
		return steps, nil
	}
	if restoreErr := m.restore(log); restoreErr != nil {
		logf("integration rollback project=%s error=%v", project.ID, restoreErr)
		steps = append(steps, MigrateStep{ID: "rollback", Name: "回滚官方集成", Status: "failed", Detail: boundedText(restoreErr.Error(), 300)})
		return steps, fmt.Errorf("%w: rollback failed: %v", installErr, restoreErr)
	}
	steps = append(steps, MigrateStep{ID: "rollback", Name: "回滚官方集成", Status: "ok", Detail: "已恢复到安装前状态"})
	return steps, installErr
}

func uninstallGitHooks(ctx context.Context, runner Runner, root string) error {
	if _, err := runner.Run(ctx, root, "graphify", "hook", "uninstall"); err != nil {
		return fmt.Errorf("graphify hook uninstall: %w", err)
	}
	return nil
}

// removeRetiredRoutingRule deletes the structure-query-routing rule that earlier Nexus
// templates wrote. It told agents to fall back to CodeGraph, which is no longer configured.
// Only a rule that still carries the Nexus template heading is removed.
func removeRetiredRoutingRule(root string) MigrateStep {
	step := MigrateStep{ID: "retired-routing-rule", Name: "移除旧结构查询路由规则"}
	target := filepath.Join(root, filepath.FromSlash(retiredRoutingRulePath))
	file, err := os.Open(target)
	if os.IsNotExist(err) {
		step.Status, step.Detail = "skipped", "项目没有该规则"
		return step
	}
	if err != nil {
		step.Status, step.Detail = "failed", boundedText(err.Error(), 300)
		return step
	}
	heading := firstNonEmptyLine(file)
	_ = file.Close()
	if heading != retiredRoutingRuleHeading {
		step.Status = "skipped"
		step.Detail = "项目自有或已修改的规则，未删除；其中如果仍引用 CodeGraph，请自行更新"
		return step
	}
	if err := os.Remove(target); err != nil {
		step.Status, step.Detail = "failed", boundedText(err.Error(), 300)
		return step
	}
	step.Status, step.Detail = "ok", "已移除 Nexus 模板写入的旧规则，检索指引改由 AGENTS.md 的 graphify 段落承担"
	return step
}

func firstNonEmptyLine(file *os.File) string {
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if line != "" {
			return line
		}
	}
	return ""
}

// removeRetiredCodeGraphIndex deletes the .codegraph index directory of a project that used the
// retired CodeGraph setup. The directory can be regenerated, but deleting it cannot be rolled
// back, so migration calls this only after every other step succeeded. The second result is
// false when the project has no such directory.
func removeRetiredCodeGraphIndex(root string) (MigrateStep, bool) {
	target := filepath.Join(root, ".codegraph")
	if !directoryExists(target) {
		return MigrateStep{}, false
	}
	step := MigrateStep{ID: "codegraph-cleanup", Name: "清理 CodeGraph 索引"}
	if err := os.RemoveAll(target); err != nil {
		step.Status, step.Detail = "failed", boundedText(err.Error(), 300)
		return step, true
	}
	step.Status, step.Detail = "ok", ".codegraph/ 已删除（CodeGraph 已不再使用）"
	return step, true
}
