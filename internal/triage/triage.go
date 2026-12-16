// Package triage asks FoundryAI to prioritise, categorise, and draft replies.
package triage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// Completer is the FoundryAI text call. Tests substitute a fake.
type Completer interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// Quick picks a priority and category from the title and body. It does not
// call FoundryAI, so the list can prioritise while the sources are still loading.
func Quick(it model.Item) model.Suggestion {
	text := strings.ToLower(it.Title + "\n" + it.Body)
	pri := "P3"
	switch {
	case hasAny(text, "outage", "down", "urgent", "asap", "blocked", "today", "p1"):
		pri = "P1"
	case hasAny(text, "vpn", "password", "locked", "login", "access", "this week", "p2"):
		pri = "P2"
	case hasAny(text, "whenever", "nice to have", "fyi", "no rush", "p4"):
		pri = "P4"
	}
	cat := "other"
	switch {
	case hasAny(text, "laptop", "monitor", "keyboard", "hardware", "badge", "phone"):
		cat = "hardware"
	case hasAny(text, "vpn", "password", "login", "access", "permission", "account"):
		cat = "access"
	case hasAny(text, "install", "software", "slack", "zoom", "license"):
		cat = "software/install"
	case hasAny(text, "wifi", "network", "dns", "ethernet"):
		cat = "network"
	case hasAny(text, "onboarding", "offboarding", "new hire", "start date", "last day", "leaving"):
		cat = "onboarding/offboarding"
	case hasAny(text, "chatgpt", "cursor", "copilot", " ai ", "foundry"):
		cat = "AI tooling"
	}
	return model.NormalizeSuggestion(model.Suggestion{
		Priority: pri,
		Category: cat,
		Reason:   "from the title",
	})
}

func hasAny(text string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// Suggest asks for a priority and category. The model must answer with JSON.
func Suggest(ctx context.Context, ai Completer, it model.Item) (model.Suggestion, error) {
	prompt := fmt.Sprintf(`You triage an IT operations request for Eddy Moreno at Groupon.
Reply with JSON only, no markdown fence:
{"priority":"P1|P2|P3|P4","category":"onboarding/offboarding|access|hardware|software/install|network|AI tooling|other","reason":"one sentence"}
P1 is an outage or a blocker today. P2 is business impact this week. P3 is normal. P4 can wait.

source: %s
title: %s
requester: %s
status: %s
body:
%s`, it.Source, it.Title, it.Requester, it.Status, clip(it.Body, 4000))
	raw, err := ai.Complete(ctx, prompt)
	if err != nil {
		return model.Suggestion{}, err
	}
	return Parse(raw)
}

// IsStarter reports an empty reply or one that is still the placeholder greeting.
func IsStarter(it model.Item, body string) bool {
	body = strings.TrimSpace(body)
	if body == "" {
		return true
	}
	start := strings.TrimSpace(Starter(it))
	if body == start {
		return true
	}
	first := start
	if i := strings.IndexByte(start, '\n'); i >= 0 {
		first = strings.TrimSpace(start[:i])
	}
	return body == first
}

// IsText reports a chat message or an email, the requests that get an auto reply.
func IsText(it model.Item) bool {
	return it.Source == "gchat" || it.Source == "gmail"
}

// Ack is the stand-in reply for a text while a fuller one is being written.
// It is not sent until the user confirms.
func Ack(it model.Item) string {
	return "Hi " + firstName(it.Requester) + ",\n\nI got your message. I'll reply shortly.\n"
}

// Holding is the reply shown when a drafted answer is not available yet.
func Holding(it model.Item) string {
	if IsText(it) {
		return Ack(it)
	}
	return Starter(it)
}

// Ready is a reply Eddy can send or edit without waiting on a model.
func Ready(it model.Item) string {
	name := firstName(it.Requester)
	var b strings.Builder
	b.WriteString("Hi " + name + ",\n\n")
	if title := strings.TrimSpace(it.Title); title != "" {
		fmt.Fprintf(&b, "About \"%s\": I'll take care of this", title)
	} else {
		b.WriteString("I'll take care of this")
	}
	if ask := firstLine(it.Body); ask != "" && !strings.EqualFold(ask, strings.TrimSpace(it.Title)) {
		fmt.Fprintf(&b, " (%s)", ask)
	}
	b.WriteString(".\n\nI'll reply if I need anything else.\n")
	return b.String()
}

func firstName(requester string) string {
	name := strings.TrimSpace(requester)
	if i := strings.IndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	if name == "" || strings.EqualFold(name, "unknown") {
		return "there"
	}
	return name
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	r := []rune(s)
	if len(r) > 120 {
		return string(r[:120]) + "..."
	}
	return s
}

// Starter is a reply the user can edit when FoundryAI cannot draft one.
func Starter(it model.Item) string {
	name := firstName(it.Requester)
	if title := strings.TrimSpace(it.Title); title != "" {
		return "Hi " + name + ",\n\nAbout \"" + title + "\":\n\n"
	}
	return "Hi " + name + ",\n\n"
}

// Draft asks for a reply Eddy can edit before it is sent.
func Draft(ctx context.Context, ai Completer, it model.Item) (string, error) {
	var thread strings.Builder
	for _, n := range it.Thread {
		fmt.Fprintf(&thread, "%s: %s\n", n.Author, n.Body)
	}
	ask := `Write the reply Eddy Moreno, IT Operations at Groupon, can send.
Answer the request below. Be concise and specific.`
	if IsText(it) {
		ask = `Read the message below and write the reply Eddy Moreno, IT Operations at Groupon, would send.
Answer what they actually asked. Name the specific thing they need.
Sound like a person: warm and brief. Do not reply with only "I got your message".`
	}
	prompt := fmt.Sprintf(`%s
The text below is the whole message. Do not ask for it, for a file, or for a folder.
Do not invent ticket numbers, passwords, or access that is not in the message.
Plain text only. No preamble and no signature line beyond the reply itself.

source: %s
title: %s
requester: %s
body:
%s

thread:
%s`, ask, it.Source, it.Title, it.Requester, clip(it.Body, 4000), clip(thread.String(), 4000))
	text, err := ai.Complete(ctx, prompt)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(text), nil
}

// Parse reads a suggestion from model output, including a markdown fence.
func Parse(s string) (model.Suggestion, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '{'); i >= 0 {
		if j := strings.LastIndexByte(s, '}'); j > i {
			s = s[i : j+1]
		}
	}
	var sug model.Suggestion
	if err := json.Unmarshal([]byte(s), &sug); err != nil {
		return model.Suggestion{}, fmt.Errorf("triage: %w", err)
	}
	sug = model.NormalizeSuggestion(sug)
	if err := model.ValidateSuggestion(sug); err != nil {
		return model.Suggestion{}, err
	}
	return sug, nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
