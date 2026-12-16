package tui

import (
	"os"
	"regexp"
	"strings"
)

const (
	ansiReset  = "\x1b[0m"
	ansiOption = "\x1b[1;36m" // bold cyan: a key you can press
	ansiActive = "\x1b[1;30;46m"
	ansiHint   = "\x1b[2m" // dim: legend, not a control
	ansiWarn   = "\x1b[1;33m"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

func colorOn() bool {
	return os.Getenv("NO_COLOR") == ""
}

// option marks a home-screen choice. The anvil and other text stay plain.
func option(s string) string {
	if !colorOn() {
		return s
	}
	return ansiOption + s + ansiReset
}

// hint marks text that is not a control: column titles and help words.
func hint(s string) string {
	if !colorOn() || s == "" {
		return s
	}
	return ansiHint + s + ansiReset
}

// active marks the filter you are changing.
func active(s string) string {
	if !colorOn() {
		return s
	}
	return ansiActive + s + ansiReset
}

// warnText marks an error, including a sign-in link.
func warnText(s string) string {
	if !colorOn() || s == "" {
		return s
	}
	return ansiWarn + s + ansiReset
}

// styleHelp colors the keys and dims the words on every screen's help line.
func styleHelp(s string) string {
	if !colorOn() || s == "" {
		return s
	}
	var b strings.Builder
	i := 0
	for i < len(s) {
		if tok, ok := matchKey(s, i); ok {
			b.WriteString(option(tok))
			i += len(tok)
			continue
		}
		j := i + 1
		for j < len(s) {
			if _, ok := matchKey(s, j); ok {
				break
			}
			j++
		}
		b.WriteString(hint(s[i:j]))
		i = j
	}
	return b.String()
}

var keyTokens = []string{
	"up/down", "left/right", "ctrl+c", "backspace", "enter", "esc",
	"?", "/", "q", "t", "s", "u", "r", "a", "o", "n", "e", "y", "d",
	"c", "p", "f", "x", "z", "g", "k",
	"1", "2", "3", "4", "5",
}

func matchKey(s string, i int) (string, bool) {
	if i > 0 && s[i-1] != ' ' {
		return "", false
	}
	rest := s[i:]
	for _, tok := range keyTokens {
		if !strings.HasPrefix(rest, tok) {
			continue
		}
		end := i + len(tok)
		if end < len(s) && s[end] != ' ' {
			continue
		}
		return tok, true
	}
	return "", false
}

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

// colorChoices paints each exact label, leaving the spaces and the anvil alone.
func colorChoices(line string, labels ...string) string {
	for _, label := range labels {
		line = strings.Replace(line, label, option(label), 1)
	}
	return line
}
