package triage

import (
	"context"
	"strings"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestQuick(t *testing.T) {
	vpn := Quick(model.Item{Title: "VPN access", Body: "Please enable VPN"})
	if vpn.Priority != "P2" || vpn.Category != "access" {
		t.Fatalf("%+v", vpn)
	}
	down := Quick(model.Item{Title: "Network is down"})
	if down.Priority != "P1" || down.Category != "network" {
		t.Fatalf("%+v", down)
	}
	laptop := Quick(model.Item{Title: "New laptop"})
	if laptop.Category != "hardware" || laptop.Priority != "P3" {
		t.Fatalf("%+v", laptop)
	}
}

func TestIsStarter(t *testing.T) {
	it := model.Item{Requester: "Bob", Title: "VPN"}
	if !IsStarter(it, "") || !IsStarter(it, "Hi Bob,") || !IsStarter(it, Starter(it)) {
		t.Fatal("placeholder should be refused")
	}
	if IsStarter(it, "Hi Bob,\n\nThe VPN is on.") {
		t.Fatal("a finished reply is not a placeholder")
	}
}

type script struct {
	replies []string
	prompts []string
}

func (s *script) Complete(_ context.Context, prompt string) (string, error) {
	s.prompts = append(s.prompts, prompt)
	if len(s.replies) == 0 {
		return "", context.Canceled
	}
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r, nil
}

func TestParseFence(t *testing.T) {
	got, err := Parse("```json\n{\"priority\":\"p1\",\"category\":\"hardware\",\"reason\":\"laptop\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if got.Priority != "P1" || got.Category != "hardware" {
		t.Fatalf("%+v", got)
	}
}

func TestAckForAText(t *testing.T) {
	it := model.Item{Source: "gchat", Requester: "Ada Lovelace", Title: "Can you reset my VPN?"}
	if !IsText(it) || IsText(model.Item{Source: "jira"}) {
		t.Fatal("text detection")
	}
	got := Ack(it)
	if !strings.Contains(got, "Hi Ada,") || !strings.Contains(got, "I got your message") {
		t.Fatal(got)
	}
	ai := &script{replies: []string{"Hi Ada, I reset the VPN. Try connecting again."}}
	it.Body = "The VPN client says authentication failed."
	draft, err := Draft(context.Background(), ai, it)
	if err != nil || !strings.Contains(draft, "reset the VPN") {
		t.Fatal(draft, err)
	}
	if len(ai.prompts) != 1 || !strings.Contains(ai.prompts[0], "authentication failed") || !strings.Contains(ai.prompts[0], "Answer what they actually asked") {
		t.Fatalf("prompt %q", ai.prompts)
	}
}

func TestSuggestAndDraft(t *testing.T) {
	ai := &script{replies: []string{
		`{"priority":"P3","category":"software","reason":"install"}`,
		"Try the installer again.",
	}}
	it := model.Item{Source: "jira", Title: "Install Slack", Requester: "Ada", Body: "Please install Slack", Status: model.StatusPending}
	sug, err := Suggest(context.Background(), ai, it)
	if err != nil {
		t.Fatal(err)
	}
	if sug.Category != "software/install" || sug.Priority != "P3" {
		t.Fatalf("%+v", sug)
	}
	draft, err := Draft(context.Background(), ai, it)
	if err != nil || draft != "Try the installer again." {
		t.Fatal(draft, err)
	}
}
