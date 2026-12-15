package app

import "testing"

func TestCredentialNote(t *testing.T) {
	for _, kind := range []string{"", "user_pat", "stack_pat"} {
		if note := credentialNote(kind); note != "" {
			t.Fatalf("%q produced a warning: %s", kind, note)
		}
	}
	if note := credentialNote("session"); note == "" {
		t.Fatal("expected a warning for an unknown credential")
	}
}
