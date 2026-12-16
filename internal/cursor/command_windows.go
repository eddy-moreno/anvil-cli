//go:build windows

package cursor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	ext := strings.ToLower(filepath.Ext(bin))
	if ext != ".cmd" && ext != ".bat" {
		return exec.CommandContext(ctx, bin, args...)
	}
	com := os.Getenv("ComSpec")
	cmd := exec.CommandContext(ctx, comspec(com))
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: windowsCmdLine(com, bin, args)}
	return cmd
}

func comspec(com string) string {
	if strings.TrimSpace(com) == "" {
		return `C:\Windows\System32\cmd.exe`
	}
	return com
}
