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
	"strings"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// DefaultTimeout is how long a draft may run when the caller set no deadline.
const DefaultTimeout = 3 * time.Minute

// Bin is the Cursor CLI to run. ANVIL_CURSOR wins. Otherwise the first of
// agent and cursor-agent that is on PATH.
func Bin() string {
	if b := strings.TrimSpace(os.Getenv("ANVIL_CURSOR")); b != "" {
		return b
	}
	for _, name := range []string{"agent", "cursor-agent"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// Run sends prompt to the Cursor CLI and returns the reply text.
func Run(ctx context.Context, prompt string) (string, error) {
	bin := Bin()
	if bin == "" {
		return "", fmt.Errorf("%w: Cursor CLI is not on PATH. Install it, then run agent login", model.ErrCursor)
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
	cmd := exec.CommandContext(ctx, bin, "--print", "--output-format", "text", "--trust", fitPrompt(prompt))
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = scrub(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%w: Cursor took too long", model.ErrCursor)
		}
		return "", fmt.Errorf("%w: %s", model.ErrCursor, explain(stderr.String()))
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
		return "Cursor CLI is not on PATH. Install it and run agent login. " + tail
	case strings.Contains(s, "not logged in"):
		return "Cursor CLI is not logged in. Run agent login. " + tail
	default:
		return "Cursor couldn't draft this reply. " + tail
	}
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

func explain(stderr string) string {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "not logged"), strings.Contains(low, "authentication"), strings.Contains(low, "api key"), strings.Contains(low, "cursor_api_key"):
		return "Cursor CLI is not logged in. Run: agent login"
	default:
		return "Cursor CLI failed"
	}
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
