// Package editor opens $EDITOR. On Windows the fallback is notepad.
package editor

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode"
)

// Default is $EDITOR, or notepad on Windows, or vi elsewhere.
func Default() string {
	if e := strings.TrimSpace(os.Getenv("EDITOR")); e != "" {
		return e
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	return "vi"
}

// Split splits an EDITOR value, honoring double quotes.
func Split(s string) ([]string, error) {
	var args []string
	var b strings.Builder
	inQuote := false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
		case unicode.IsSpace(r) && !inQuote:
			if b.Len() > 0 {
				args = append(args, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if inQuote {
		return nil, errors.New("unbalanced quotes in EDITOR")
	}
	if b.Len() > 0 {
		args = append(args, b.String())
	}
	if len(args) == 0 {
		return nil, errors.New("EDITOR is empty")
	}
	return args, nil
}

// Command builds the editor command for path.
func Command(path string) (*exec.Cmd, error) {
	parts, err := Split(Default())
	if err != nil {
		return nil, err
	}
	return exec.Command(parts[0], append(parts[1:], path)...), nil
}

// WriteDraft creates a temp file. Windows gets CRLF so notepad shows separate lines.
func WriteDraft(body string) (string, error) {
	f, err := os.CreateTemp("", "anvil-reply-*.txt")
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(body, "\r\n", "\n")
	if runtime.GOOS == "windows" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// ReadDraft reads a draft, strips a UTF-8 BOM, and normalizes newlines to LF.
func ReadDraft(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s), nil
}
