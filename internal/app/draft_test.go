package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/secrets"
	"github.com/eddy-moreno/anvil-cli/internal/store"
)

func TestAskUsesCursor(t *testing.T) {
	var got string
	a := &App{
		CursorRun: func(_ context.Context, prompt string) (string, error) {
			got = prompt
			return "Use the guest network.", nil
		},
	}
	text, err := a.Ask(context.Background(), "Which wifi for visitors?")
	if err != nil || text != "Use the guest network." {
		t.Fatal(text, err)
	}
	if !strings.Contains(got, "Which wifi for visitors?") || !strings.Contains(got, "Do not ask for a file") {
		t.Fatal(got)
	}
	if _, err := a.Ask(context.Background(), "  "); err == nil {
		t.Fatal("empty question")
	}
}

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

func TestSendRefusesPlaceholder(t *testing.T) {
	a := &App{}
	it := model.Item{Requester: "Bob", Title: "VPN"}
	if err := a.Send(context.Background(), it, "  "); err == nil {
		t.Fatal("empty reply")
	}
	if err := a.Send(context.Background(), it, "Hi Bob,"); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatal(err)
	}
}

func TestAIDownResets(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	a := &App{Now: func() time.Time { return now }, aiDown: true, aiDownAt: now}
	if !a.agentDown() {
		t.Fatal("still down")
	}
	now = now.Add(4 * time.Minute)
	if a.agentDown() {
		t.Fatal("should try again")
	}
}

func TestReconnectsAfterRejectedSession(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.RejectSession = 1
	issue := map[string]any{
		"key": "OPS-1",
		"fields": map[string]any{
			"summary": "VPN",
			"status":  map[string]any{"name": "To Do"},
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		if name == "searchJiraIssuesUsingJql" {
			return map[string]any{"issues": []any{issue}, "isLast": true}, nil
		}
		return map[string]any{}, nil
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.EnvVar, token)
	cfg := config.Default()
	cfg.FAIBaseURL = mock.URL
	cfg.Sources = []string{"jira"}
	a := &App{Config: cfg, Store: st, Ring: &secrets.Mem{}}
	items, _, err := a.List(context.Background(), model.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "jira:OPS-1" {
		t.Fatalf("%+v", items)
	}
	if items[0].Mine {
		t.Fatal("empty whoami marked the reporter as you")
	}
}

func TestListMarksOwnRequests(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	issue := map[string]any{
		"key": "OPS-2",
		"fields": map[string]any{
			"summary":  "My own ticket",
			"status":   map[string]any{"name": "To Do"},
			"reporter": map[string]any{"displayName": "Eddy Moreno", "emailAddress": "emoreno@groupon.com"},
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "whoami":
			return map[string]any{"name": "Eddy Moreno", "email": "emoreno@groupon.com"}, nil
		case "searchJiraIssuesUsingJql":
			return map[string]any{"issues": []any{issue}, "isLast": true}, nil
		default:
			return map[string]any{}, nil
		}
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(secrets.EnvVar, token)
	cfg := config.Default()
	cfg.FAIBaseURL = mock.URL
	cfg.Sources = []string{"jira"}
	a := &App{Config: cfg, Store: st, Ring: &secrets.Mem{}}
	items, _, err := a.List(context.Background(), model.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Mine {
		t.Fatalf("%+v", items)
	}
}
