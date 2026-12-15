package redact

import "testing"

func TestSecret(t *testing.T) {
	const token = "anvil-test-token"
	got := Secret(token, "failed: Bearer "+token+" and "+token)
	if got != "failed: Bearer [redacted] and [redacted]" {
		t.Fatalf("got %q", got)
	}
	if Secret("", "leave me") != "leave me" {
		t.Fatal("empty secret should not change the string")
	}
}
