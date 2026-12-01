package infraagent

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// shellCommand runs the command line through cmd.exe. The raw command line is passed through
// SysProcAttr.CmdLine so Go does not re-quote it; newlines become sequential separators because
// cmd.exe would otherwise stop at the first line.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	command = strings.ReplaceAll(strings.ReplaceAll(command, "\r\n", "\n"), "\n", " & ")
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /D /S /C "` + command + `"`}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Kill the whole tree: the installer the shell started must not outlive the deadline.
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	return cmd
}
