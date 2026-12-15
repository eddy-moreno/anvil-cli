package tui

import (
	"os"
	"regexp"
	"strings"
)

const (
	ansiReset  = "\x1b[0m"
	ansiOption = "\x1b[1;36m" // bold cyan: a key you can press
	ansiHint   = "\x1b[2m"    // dim: legend, not a control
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

// hint marks the help bar so it does not look like another row of choices.
func hint(s string) string {
	if !colorOn() || s == "" {
		return s
	}
	return ansiHint + s + ansiReset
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
