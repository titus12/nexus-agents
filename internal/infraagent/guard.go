// Package infraagent lets an LLM install a command-line tool from a GitHub repository on the
// Nexus host. The model decides the commands, so everything here assumes the repository text
// it reads is hostile: commands pass a deny-list, run with a scrubbed environment and hard
// limits, and the result is only registered after Nexus itself ran the installed executable.
package infraagent

import (
	"fmt"
	"regexp"
	"strings"
)

const maxCommandBytes = 4000

type blockedPattern struct {
	pattern *regexp.Regexp
	reason  string
}

func block(reason, expression string) blockedPattern {
	return blockedPattern{pattern: regexp.MustCompile(expression), reason: reason}
}

// blockedPatterns is a speed bump for blunt abuse (download-and-execute, credential reads,
// environment dumps, data upload, persistence). It is not a sandbox: the user's confirmation,
// the scrubbed environment and the audit log are the real controls.
var blockedPatterns = []blockedPattern{
	block("下载后直接交给解释器执行",
		`(?i)\b(curl|wget|iwr|irm|invoke-webrequest|invoke-restmethod)\b[^\n]*\|\s*(sudo\s+)?(sh|bash|zsh|dash|iex|invoke-expression|cmd|powershell|pwsh|python\d*|node|perl|ruby)\b`),
	block("使用 iex/Invoke-Expression 执行动态内容", `(?i)\b(iex|invoke-expression)\b`),
	block("需要提权", `(?i)\b(sudo|doas|runas)\b|\bsu\s+-`),
	block("删除根目录或用户主目录", `(?i)\brm\s+-[a-z]*(rf|fr)[a-z]*\s+["']?(/|~|\$home|\$\{home\}|%userprofile%)`),
	block("格式化或破坏磁盘", `(?i)\b(mkfs|format\s+[a-z]:|dd\s+if=)`),
	block("读取凭据或密钥文件",
		`(?i)(\.ssh\b|\.aws\b|\.npmrc|\.pypirc|\.netrc|\.git-credentials|id_rsa|id_ed25519|\.config[/\\]gh\b|\.kube[/\\]config|\.docker[/\\]config|\bcredentials(\.json)?\b)`),
	block("列出环境变量", `(?im)(^|[;&|]\s*)\s*(printenv|env|set|declare\s+-x|export)\s*($|[|;&>])`),
	block("访问环境变量或其中的密钥",
		`(?i)(\$env:|\bget-childitem\s+env:|\bgci\s+env:|\bdir\s+env:|%[a-z0-9_]*(key|token|secret|passw(or)?d|credential)[a-z0-9_]*%|\$\{?[a-z0-9_]*(key|token|secret|passw(or)?d)[a-z0-9_]*\}?)`),
	block("向外部上传数据",
		`(?i)\b(curl|wget|iwr|invoke-webrequest|irm|invoke-restmethod|nc|ncat|netcat)\b[^\n]*(--data|--form|--upload-file|-method\s+post|\s-body\b|\s-infile\b|(?-i:\s-d\s)|(?-i:\s-F\s)|(?-i:\s-T\s))`),
	block("创建计划任务、服务或开机启动项", `(?i)\b(schtasks|crontab|launchctl|setx|regedit|register-scheduledtask|new-service)\b|\bsystemctl\s+(--user\s+)?enable\b|\bsc\s+create\b|\breg\s+(add|import)\b`),
	block("修改 Git 凭据配置", `(?i)\bgit\s+config\s+(--[a-z]+\s+)*credential`),
}

// CheckCommand rejects commands the agent must never run on the host.
func CheckCommand(command string) error {
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("命令为空")
	}
	if strings.ContainsRune(command, 0) {
		return fmt.Errorf("命令包含非法字符")
	}
	if len(command) > maxCommandBytes {
		return fmt.Errorf("命令过长（上限 %d 字节）", maxCommandBytes)
	}
	for _, item := range blockedPatterns {
		if item.pattern.MatchString(command) {
			return fmt.Errorf("命令被 Nexus 拦截：%s", item.reason)
		}
	}
	return nil
}
