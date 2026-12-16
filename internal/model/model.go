// Package model holds the inbox types shared by every source.
package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is the only workflow state anvil stores. Source-specific states are
// mapped onto these three.
type Status string

const (
	StatusPending       Status = "pending"
	StatusNeedsRevision Status = "needs-revision"
	StatusCompleted     Status = "completed"
)

// ErrDryRun is returned when a write was refused because dry-run is on.
var ErrDryRun = errors.New("dry-run: nothing was changed")

// ErrAgentChat means FoundryAI's MCP route cannot run an agent chat.
// Triage can continue without that call.
var ErrAgentChat = errors.New("foundryai agent chat is unavailable from this connection")

// ErrCursor means the Cursor CLI could not draft a reply. The starter text
// is still usable.
var ErrCursor = errors.New("cursor could not draft a reply")

// ErrNothingNew means the newest comment is the signed-in user's, so there
// is no one else to reply to.
var ErrNothingNew = errors.New("the last comment is yours")

// Priorities the triage engine is allowed to store.
var Priorities = []string{"P1", "P2", "P3", "P4"}

// Categories the triage engine is allowed to store.
var Categories = []string{
	"onboarding/offboarding",
	"access",
	"hardware",
	"software/install",
	"network",
	"AI tooling",
	"other",
}

// Item is one request, regardless of which system it came from.
type Item struct {
	ID           string
	Source       string
	NativeID     string
	Title        string
	Requester    string
	CreatedAt    time.Time
	Priority     string
	Category     string
	Status       Status
	NativeStatus string
	Body         string
	URL          string
	Thread       []Note
	ReplyTo      string
	CC           []string
	MessageIDs   []string
	ThreadRef    string
	Subject      string
	Space        string
	// SourceStatus is the status the source reported, before a local override.
	SourceStatus Status
	// Mine is set when the requester is the signed-in user.
	Mine bool
}

// FromMe reports whether the requester is the signed-in user.
// A matching email wins. The display name matches only when it is the same
// full name, so a shared first name is not treated as you.
func FromMe(it Item, name, email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	reply := strings.ToLower(strings.TrimSpace(it.ReplyTo))
	who := strings.ToLower(strings.TrimSpace(it.Requester))
	if email != "" && (reply == email || who == email || strings.Contains(who, "<"+email+">")) {
		return true
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name != "" && who == name {
		return true
	}
	return false
}

// FromAuthor reports whether a comment author is the signed-in user.
// Two names match when the shorter one's words all appear in the longer one,
// so "Eddy Moreno" matches "Eddy Esequiel Moreno".
func FromAuthor(author, name, email string) bool {
	author = strings.TrimSpace(author)
	if author == "" || strings.EqualFold(author, "unknown") {
		return false
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email != "" && strings.Contains(strings.ToLower(author), email) {
		return true
	}
	if name != "" && strings.EqualFold(strings.TrimSpace(name), author) {
		return true
	}
	short, long := words(author), words(name)
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) < 2 {
		return false
	}
	have := map[string]bool{}
	for _, w := range long {
		have[w] = true
	}
	for _, w := range short {
		if !have[w] {
			return false
		}
	}
	return true
}

func words(s string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(s)) {
		if len(w) > 1 {
			out = append(out, w)
		}
	}
	return out
}

// LastCommentIsMine reports that the newest comment was written by the signed-in user.
func LastCommentIsMine(it Item) bool {
	if len(it.Thread) == 0 {
		return false
	}
	return it.Thread[len(it.Thread)-1].Mine
}

// Note is one message in a request's thread.
type Note struct {
	Author string
	At     time.Time
	Body   string
	// Mine is set when Author is the signed-in user.
	Mine bool
}

// Suggestion is an AI priority and category.
type Suggestion struct {
	Priority string `json:"priority"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

// Filter selects items. Empty fields match everything. Priority "unset"
// matches items that have no priority yet. Commas in a field mean any of
// those values.
type Filter struct {
	Source   string
	Status   string
	Priority string
	Category string
}

// ID joins a source name and its native id.
func ID(source, native string) string {
	return source + ":" + native
}

// SplitID splits "jira:OPS-1". The native id may itself contain colons.
func SplitID(id string) (source, native string, err error) {
	source, native, ok := strings.Cut(id, ":")
	if !ok || source == "" || native == "" {
		return "", "", fmt.Errorf("id %q should look like jira:OPS-1", id)
	}
	switch source {
	case "jira", "asana", "gmail", "gchat":
	default:
		return "", "", fmt.Errorf("unknown source %q", source)
	}
	return source, native, nil
}

// ParseStatus accepts the three workflow states.
func ParseStatus(s string) (Status, error) {
	switch Status(strings.ToLower(strings.TrimSpace(s))) {
	case StatusPending:
		return StatusPending, nil
	case StatusNeedsRevision:
		return StatusNeedsRevision, nil
	case StatusCompleted:
		return StatusCompleted, nil
	default:
		return "", fmt.Errorf("status must be pending, needs-revision, or completed")
	}
}

// Match reports whether it passes f.
func (f Filter) Match(it Item) bool {
	if !matchList(f.Source, it.Source) {
		return false
	}
	if !matchList(f.Status, string(it.Status)) {
		return false
	}
	if f.Priority == "unset" {
		if it.Priority != "" {
			return false
		}
	} else if !matchList(f.Priority, it.Priority) {
		return false
	}
	if !matchList(CanonicalCategory(f.Category), CanonicalCategory(it.Category)) {
		return false
	}
	return true
}

func matchList(filter, val string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" || filter == "all" {
		return true
	}
	for _, p := range strings.Split(filter, ",") {
		if strings.EqualFold(strings.TrimSpace(p), val) {
			return true
		}
	}
	return false
}

// CanonicalCategory maps a few obvious aliases onto the allowed set.
func CanonicalCategory(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "software", "software install", "software/install", "install":
		return "software/install"
	case "ai", "ai tooling", "ai-tooling":
		return "AI tooling"
	case "onboarding", "offboarding", "onboarding/offboarding", "onboarding / offboarding":
		return "onboarding/offboarding"
	case "access", "hardware", "network", "other":
		return strings.ToLower(s)
	default:
		for _, c := range Categories {
			if strings.EqualFold(c, s) {
				return c
			}
		}
		return s
	}
}

// ValidateSuggestion checks priority and category.
func ValidateSuggestion(s Suggestion) error {
	s.Priority = strings.ToUpper(strings.TrimSpace(s.Priority))
	ok := false
	for _, p := range Priorities {
		if s.Priority == p {
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("priority must be P1, P2, P3, or P4")
	}
	cat := CanonicalCategory(s.Category)
	for _, c := range Categories {
		if cat == c {
			return nil
		}
	}
	return fmt.Errorf("category %q is not one of %s", s.Category, strings.Join(Categories, ", "))
}

// NormalizeSuggestion canonicalizes fields after a successful validation.
func NormalizeSuggestion(s Suggestion) Suggestion {
	s.Priority = strings.ToUpper(strings.TrimSpace(s.Priority))
	s.Category = CanonicalCategory(s.Category)
	s.Reason = strings.TrimSpace(s.Reason)
	return s
}

// Age is a short age like 5m, 3h, 4d, or 2w.
func Age(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	if d < time.Hour {
		m := int(d.Minutes())
		if m < 1 {
			return "0m"
		}
		return fmt.Sprintf("%dm", m)
	}
	if d < 48*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	days := int(d.Hours()) / 24
	if days < 14 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dw", days/7)
}

// Sort orders pending work first, then priority, then oldest first.
func Sort(items []Item) {
	rankS := func(s Status) int {
		switch s {
		case StatusPending:
			return 0
		case StatusNeedsRevision:
			return 1
		case StatusCompleted:
			return 2
		default:
			return 3
		}
	}
	rankP := func(p string) int {
		switch p {
		case "P1":
			return 0
		case "P2":
			return 1
		case "P3":
			return 2
		case "P4":
			return 3
		default:
			return 4
		}
	}
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 {
			a, b := items[j-1], items[j]
			less := false
			if rankS(b.Status) != rankS(a.Status) {
				less = rankS(b.Status) < rankS(a.Status)
			} else if rankP(b.Priority) != rankP(a.Priority) {
				less = rankP(b.Priority) < rankP(a.Priority)
			} else if !b.CreatedAt.Equal(a.CreatedAt) {
				less = b.CreatedAt.Before(a.CreatedAt)
			} else {
				less = b.ID < a.ID
			}
			if !less {
				break
			}
			items[j-1], items[j] = items[j], items[j-1]
			j--
		}
	}
}

// Untriaged reports whether priority or category has not been chosen yet.
func Untriaged(it Item) bool {
	return it.Priority == "" || it.Category == ""
}
