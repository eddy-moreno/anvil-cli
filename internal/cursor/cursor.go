// Package cursor drafts a reply by running the Cursor CLI.
// The process runs in a temporary directory that holds only the request, so
// it does not read or edit a project. ANVIL_FAI_TOKEN is removed from its
// environment.
package cursor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// DefaultTimeout is how long a draft may run when the caller set no deadline.
const DefaultTimeout = 3 * time.Minute

// Bin is the Cursor CLI to run. ANVIL_CURSOR wins. Otherwise cursor-agent,
// then agent, on PATH. A normal install is also checked when the process
// was started before that folder was added to PATH.
func Bin() string {
	if b := strings.TrimSpace(os.Getenv("ANVIL_CURSOR")); b != "" {
		return b
	}
	for _, name := range []string{"cursor-agent", "agent"} {
		if p, err := exec.LookPath(name); err == nil {
			return preferExe(p)
		}
	}
	for _, p := range installCandidates() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// preferExe uses the real executable when LookPath returned a .cmd shim.
func preferExe(bin string) string {
	ext := strings.ToLower(filepath.Ext(bin))
	if ext != ".cmd" && ext != ".bat" {
		return bin
	}
	exe := strings.TrimSuffix(bin, filepath.Ext(bin)) + ".exe"
	if st, err := os.Stat(exe); err == nil && !st.IsDir() {
		return exe
	}
	return bin
}

// installCandidates are the folders the official installer uses.
func installCandidates() []string {
	var out []string
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		for _, name := range []string{"cursor-agent.exe", "agent.exe", "cursor-agent.cmd", "agent.cmd"} {
			out = append(out, filepath.Join(local, "cursor-agent", name))
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, name := range []string{"cursor-agent", "agent"} {
			out = append(out, filepath.Join(home, ".local", "bin", name))
		}
	}
	return out
}

// InstallHint is the command that installs the CLI on this operating system.
func InstallHint() string {
	if runtime.GOOS == "windows" {
		return "In PowerShell run: irm 'https://cursor.com/install?win32=true' | iex    Then open a new window and run: agent login"
	}
	return "Run: curl https://cursor.com/install -fsS | bash    Then run: agent login"
}

// Run sends prompt to the Cursor CLI and returns the reply text.
func Run(ctx context.Context, prompt string) (string, error) {
	bin := Bin()
	if bin == "" {
		return "", fmt.Errorf("%w: Cursor CLI is not on PATH. %s", model.ErrCursor, InstallHint())
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	dir, err := os.MkdirTemp("", "anvil-draft-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	// The task sits in the working directory so Cursor is not looking at an
	// empty project, and on the command line so Windows can pass it. The
	// command line stays under the 8191-character limit.
	if err := os.WriteFile(filepathJoin(dir, "request.txt"), []byte(prompt), 0o600); err != nil {
		return "", err
	}
	cmd := command(ctx, bin, "--print", "--output-format", "text", "--trust", flatPrompt(prompt))
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = withCLIDir(scrub(os.Environ()), bin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%w: Cursor took too long", model.ErrCursor)
		}
		return "", fmt.Errorf("%w: %s", model.ErrCursor, failureDetail(stdout.String(), stderr.String(), err))
	}
	text := unwrap(stdout.String())
	if text == "" {
		return "", fmt.Errorf("%w: Cursor returned an empty reply", model.ErrCursor)
	}
	if interview(text) {
		return "", fmt.Errorf("%w: Cursor asked for the request instead of writing the reply", model.ErrCursor)
	}
	return text, nil
}

func filepathJoin(dir, name string) string {
	return dir + string(os.PathSeparator) + name
}

// fitPrompt keeps the task on the command line. Windows rejects a command
// longer than 8191 characters, which was dropping the request before Cursor
// could read it.
func fitPrompt(prompt string) string {
	const max = 6000
	if len(prompt) <= max {
		return prompt
	}
	r := []rune(prompt)
	if len(r) <= max {
		return prompt
	}
	return string(r[:max])
}

// flatPrompt is the task on one line. A Windows .cmd launcher breaks when
// the command line contains a newline.
func flatPrompt(prompt string) string {
	return strings.Join(strings.Fields(fitPrompt(prompt)), " ")
}

func interview(text string) bool {
	s := strings.ToLower(text)
	for _, phrase := range []string{
		"workspace folder is empty",
		"i'm in ask mode",
		"i am in ask mode",
		"paste the message",
		"what you want to say",
		"could you paste",
	} {
		if strings.Contains(s, phrase) {
			return true
		}
	}
	return false
}

// Notice is the sentence shown when a draft has to be written by hand.
// interactive uses the session keys. The command line opens the editor itself.
func Notice(err error, interactive bool) string {
	if err == nil {
		return ""
	}
	tail := "Edit it, then confirm to send."
	if interactive {
		tail = "The greeting below is the reply. Press e to write it, then y to send."
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "not on PATH"):
		return "Cursor CLI is not on PATH. " + InstallHint() + " " + tail
	case strings.Contains(s, "not logged in"):
		return "Cursor CLI is not logged in. Run agent login. " + tail
	default:
		reason := s
		if i := strings.Index(reason, ": "); i >= 0 {
			reason = strings.TrimSpace(reason[i+2:])
		}
		return reason + " " + tail
	}
}

// command starts the CLI. A Windows .cmd launcher has to go through cmd.exe.
func command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(bin))
		if ext == ".cmd" || ext == ".bat" {
			com := os.Getenv("ComSpec")
			if com == "" {
				com = "cmd.exe"
			}
			return exec.CommandContext(ctx, com, "/c", quoteCmd(bin, args))
		}
	}
	return exec.CommandContext(ctx, bin, args...)
}

func quoteCmd(bin string, args []string) string {
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, quoteCmdArg(bin))
	for _, a := range args {
		parts = append(parts, quoteCmdArg(a))
	}
	return strings.Join(parts, " ")
}

func quoteCmdArg(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func withCLIDir(env []string, bin string) []string {
	dir := filepath.Dir(bin)
	if dir == "" || dir == "." {
		return env
	}
	for i, e := range env {
		if len(e) >= 5 && strings.EqualFold(e[:5], "PATH=") {
			env[i] = e[:5] + dir + string(os.PathListSeparator) + e[5:]
			return env
		}
	}
	return append(env, "PATH="+dir)
}

func scrub(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, "ANVIL_FAI_TOKEN=") {
			continue
		}
		out = append(out, e)
	}
	return out
}

func failureDetail(stdout, stderr string, runErr error) string {
	combined := strings.TrimSpace(stderr + "\n" + stdout)
	low := strings.ToLower(combined)
	switch {
	case strings.Contains(low, "not logged"), strings.Contains(low, "not authenticated"), strings.Contains(low, "please log in"), strings.Contains(low, "sign in to"), strings.Contains(low, "authentication"), strings.Contains(low, "api key"), strings.Contains(low, "cursor_api_key"):
		return "Cursor CLI is not logged in. Run: agent login"
	}
	line := oneLine(combined)
	if line == "" && runErr != nil {
		line = oneLine(runErr.Error())
	}
	if line == "" {
		return "Cursor CLI failed with no message"
	}
	return "Cursor CLI failed: " + line
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const max = 240
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}

func unwrap(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
		s = strings.TrimSpace(s)
	}
	return s
}
