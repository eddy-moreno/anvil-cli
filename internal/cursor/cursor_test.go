package cursor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func init() {
	if os.Getenv("ANVIL_CURSOR_HELPER") == "1" {
		helper()
		os.Exit(0)
	}
}

func helper() {
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "ANVIL_FAI_TOKEN=") {
			os.Stderr.WriteString("token leaked\n")
			os.Exit(2)
		}
	}
	joined := strings.Join(os.Args, "\n")
	for _, want := range []string{"--print", "--output-format", "text", "--trust"} {
		if !strings.Contains(joined, want) {
			os.Stderr.WriteString("missing " + want + "\n")
			os.Exit(3)
		}
	}
	if strings.Contains(joined, "--mode") {
		os.Stderr.WriteString("ask mode must not be set\n")
		os.Exit(3)
	}
	prompt := os.Args[len(os.Args)-1]
	if !strings.Contains(prompt, "VPN access") {
		os.Stderr.WriteString("prompt missing title\n")
		os.Exit(4)
	}
	if strings.Contains(strings.ToLower(prompt), "folder") {
		os.Stderr.WriteString("prompt mentions a folder\n")
		os.Exit(4)
	}
	if strings.Contains(prompt, "super-secret-token") {
		os.Stderr.WriteString("token in prompt\n")
		os.Exit(5)
	}
	os.Stdout.WriteString("```\nHi Ada,\n\nVPN is enabled.\n```\n")
}

func TestRunAsksAndStripsToken(t *testing.T) {
	t.Setenv("ANVIL_CURSOR", os.Args[0])
	t.Setenv("ANVIL_CURSOR_HELPER", "1")
	t.Setenv("ANVIL_FAI_TOKEN", "super-secret-token")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	got, err := Run(ctx, "title: VPN access\nbody: Please enable VPN")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Hi Ada,\n\nVPN is enabled." {
		t.Fatalf("reply %q", got)
	}
}

func TestRunMissingCLI(t *testing.T) {
	t.Setenv("ANVIL_CURSOR", "")
	os.Unsetenv("ANVIL_CURSOR")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	_, err := Run(context.Background(), "title: VPN access")
	if !strings.Contains(err.Error(), "not on PATH") {
		t.Fatal(err)
	}
	if !errors.Is(err, model.ErrCursor) {
		t.Fatal(err)
	}
	note := Notice(err, true)
	if !strings.Contains(note, "not on PATH") || !strings.Contains(note, "agent login") {
		t.Fatal(note)
	}
}

func TestBinFindsInstallDir(t *testing.T) {
	t.Setenv("ANVIL_CURSOR", "")
	os.Unsetenv("ANVIL_CURSOR")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	dir := filepath.Join(local, "cursor-agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "agent.exe")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Bin(); got != bin {
		t.Fatalf("Bin() = %q, want %q", got, bin)
	}
}

func TestFailureDetailKeepsTheCLIMessage(t *testing.T) {
	got := failureDetail("", "The syntax of the command is incorrect.", errors.New("exit status 1"))
	if !strings.Contains(got, "syntax of the command is incorrect") {
		t.Fatal(got)
	}
	note := Notice(fmt.Errorf("%w: %s", model.ErrCursor, got), true)
	if !strings.Contains(note, "syntax of the command is incorrect") {
		t.Fatal(note)
	}
	login := failureDetail("Error: Please log in to continue", "", nil)
	if !strings.Contains(login, "not logged in") {
		t.Fatal(login)
	}
}

func TestWindowsCmdLineKeepsThePath(t *testing.T) {
	bin := `C:\Users\eesequielmorenobenav\AppData\Local\cursor-agent\cursor-agent.cmd`
	line := windowsCmdLine(`C:\Windows\System32\cmd.exe`, bin, []string{"--print", "hi"})
	if !strings.Contains(line, "/s /c ") {
		t.Fatal(line)
	}
	if strings.Contains(line, `'"C:`) || !strings.Contains(line, bin) {
		t.Fatal(line)
	}
	// /s strips the outer quotes and leaves a properly quoted program path.
	inner := strings.TrimPrefix(line, `C:\Windows\System32\cmd.exe /s /c `)
	if !strings.HasPrefix(inner, `""`+bin+`"`) {
		t.Fatal(inner)
	}
}

func TestFlatPromptIsOneLine(t *testing.T) {
	got := flatPrompt("title: VPN access\nbody: \"Please enable\"")
	if strings.Contains(got, "\n") || !strings.Contains(got, "VPN access") {
		t.Fatal(got)
	}
	quoted := quoteCmdArg(`say "hi"`)
	if quoted != `"say ""hi"""` {
		t.Fatal(quoted)
	}
}

func TestFitPromptStaysOnTheCommandLine(t *testing.T) {
	short := fitPrompt("title: VPN access")
	if short != "title: VPN access" {
		t.Fatal(short)
	}
	long := strings.Repeat("a", 9000)
	got := fitPrompt(long)
	if len(got) > 6000 {
		t.Fatalf("len %d", len(got))
	}
}

func TestInterviewIsNotAReply(t *testing.T) {
	if !interview("I don't have the message, and the workspace folder is empty.") {
		t.Fatal("empty folder")
	}
	if !interview("I'm in Ask mode, so I'll only draft the text.") {
		t.Fatal("ask mode")
	}
	if interview("Hi Ada,\n\nVPN is enabled.") {
		t.Fatal("real reply")
	}
}
