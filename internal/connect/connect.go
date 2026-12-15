// Package connect turns a FoundryAI "not connected" error into a message
// that includes the full sign-in link.
package connect

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	serviceRE = regexp.MustCompile(`not connected to '([^']+)'`)
	urlRE     = regexp.MustCompile(`https://[^\s,]+`)
)

// Format rewrites a source failure. A missing Atlassian, Gmail, or Chat
// sign-in keeps the URL FoundryAI returned instead of a cut-off sentence.
func Format(source string, err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimPrefix(err.Error(), "fai: ")
	if !strings.Contains(strings.ToLower(msg), "not connected") {
		return source + ": " + msg
	}
	name := source
	if m := serviceRE.FindStringSubmatch(msg); len(m) == 2 {
		name = display(source, m[1])
	}
	if u := urlRE.FindString(msg); u != "" {
		return name + " is not connected. Open this link, choose Connect, sign in, then press r to refresh:\n" + u
	}
	return name + " is not connected. Open https://foundryai.groupondev.com/settings/connections , choose Connect, sign in, then press r to refresh."
}

func display(source, service string) string {
	switch service {
	case "atlassian":
		return "Jira"
	case "gmail", "google":
		if source == "gchat" {
			return "Google Chat"
		}
		return "Gmail"
	case "asana":
		return "Asana"
	default:
		if source != "" {
			return source
		}
		return service
	}
}

// String is Format for a plain message, used when the error is already text.
func String(source, msg string) string {
	return Format(source, fmt.Errorf("%s", msg))
}
