package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestDraftCursorDoesNotCallFAI(t *testing.T) {
	a := &App{
		Config: config.Config{DraftWith: "cursor"},
		CursorRun: func(ctx context.Context, prompt string) (string, error) {
			if strings.Contains(prompt, "super-secret-token") {
				t.Fatal("token in prompt")
			}
			if !strings.Contains(prompt, "VPN access") || !strings.Contains(prompt, "Ada Lovelace") {
				t.Fatalf("prompt %s", prompt)
			}
			return "Hi Ada,\n\nVPN is enabled.", nil
		},
	}
	text, err := a.Draft(context.Background(), model.Item{
		Source: "jira", Title: "VPN access", Requester: "Ada Lovelace", Body: "Please enable VPN",
	})
	if err != nil {
		t.Fatal(err)
	}
	if text != "Hi Ada,\n\nVPN is enabled." {
		t.Fatalf("reply %q", text)
	}
}

func TestDraftCursorFailureKeepsStarter(t *testing.T) {
	a := &App{
		Config: config.Config{DraftWith: "cursor"},
		CursorRun: func(context.Context, string) (string, error) {
			return "", errors.New("cursor: not on PATH")
		},
	}
	text, err := a.Draft(context.Background(), model.Item{Title: "VPN access", Requester: "Ada Lovelace"})
	if !errors.Is(err, model.ErrCursor) {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Hi Ada") {
		t.Fatalf("starter %q", text)
	}
}
