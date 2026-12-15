// Package redact removes credential material from strings before they are
// shown or logged. The token itself is never written here.
package redact

import "strings"

// Secret replaces every occurrence of secret in s. An empty secret is a no-op.
func Secret(secret, s string) string {
	if secret == "" || s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "Bearer "+secret, "Bearer [redacted]")
	s = strings.ReplaceAll(s, secret, "[redacted]")
	return s
}
