package model

import (
	"testing"
	"time"
)

func TestFromAuthor(t *testing.T) {
	if !FromAuthor("Eddy Moreno", "Eddy Esequiel Moreno", "emoreno@groupon.com") {
		t.Fatal("shorter name")
	}
	if !FromAuthor("Eddy Moreno <emoreno@groupon.com>", "", "emoreno@groupon.com") {
		t.Fatal("email")
	}
	if FromAuthor("Grace Hopper", "Eddy Moreno", "emoreno@groupon.com") {
		t.Fatal("someone else")
	}
	it := Item{Thread: []Note{{Author: "Ada", Body: "help"}, {Author: "Eddy", Mine: true, Body: "done"}}}
	if !LastCommentIsMine(it) {
		t.Fatal("last")
	}
}

func TestFromMe(t *testing.T) {
	eddy := Item{Requester: "Eddy Moreno", ReplyTo: "emoreno@groupon.com"}
	if !FromMe(eddy, "Eddy Moreno", "emoreno@groupon.com") {
		t.Fatal("same name")
	}
	if !FromMe(Item{ReplyTo: "emoreno@groupon.com"}, "", "emoreno@groupon.com") {
		t.Fatal("same email")
	}
	if FromMe(Item{Requester: "Eddy"}, "Eddy Moreno", "emoreno@groupon.com") {
		t.Fatal("first name is not enough")
	}
	if FromMe(Item{Requester: "Ada Lovelace", ReplyTo: "ada@groupon.com"}, "Eddy Moreno", "emoreno@groupon.com") {
		t.Fatal("someone else")
	}
}

func TestSplitID(t *testing.T) {
	src, native, err := SplitID("gchat:spaces/AAA/messages/1")
	if err != nil || src != "gchat" || native != "spaces/AAA/messages/1" {
		t.Fatalf("got %s %s %v", src, native, err)
	}
	if _, _, err := SplitID("nope"); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseStatus(t *testing.T) {
	s, err := ParseStatus("needs-revision")
	if err != nil || s != StatusNeedsRevision {
		t.Fatal(s, err)
	}
	if _, err := ParseStatus("closed"); err == nil {
		t.Fatal("expected error")
	}
}

func TestOnboardingOffboarding(t *testing.T) {
	if CanonicalCategory("onboarding") != "onboarding/offboarding" {
		t.Fatal(CanonicalCategory("onboarding"))
	}
	if CanonicalCategory("offboarding") != "onboarding/offboarding" {
		t.Fatal(CanonicalCategory("offboarding"))
	}
	old := Item{Source: "asana", Status: StatusPending, Category: "onboarding"}
	if !(Filter{Category: "onboarding/offboarding"}).Match(old) {
		t.Fatal("old onboarding should match the combined category")
	}
}

func TestFilter(t *testing.T) {
	it := Item{Source: "jira", Status: StatusPending, Priority: "P1", Category: "access"}
	if !(Filter{Source: "jira,asana", Priority: "P1"}).Match(it) {
		t.Fatal("expected match")
	}
	if (Filter{Status: "completed"}).Match(it) {
		t.Fatal("status should exclude")
	}
	blank := Item{Source: "gmail", Status: StatusPending}
	if !(Filter{Priority: "unset"}).Match(blank) {
		t.Fatal("unset should match a blank priority")
	}
	if (Filter{Priority: "unset"}).Match(it) {
		t.Fatal("unset should not match P1")
	}
}

func TestCategoryAndSuggestion(t *testing.T) {
	if CanonicalCategory("software") != "software/install" {
		t.Fatal(CanonicalCategory("software"))
	}
	if CanonicalCategory("ai") != "AI tooling" {
		t.Fatal(CanonicalCategory("ai"))
	}
	s := NormalizeSuggestion(Suggestion{Priority: "p2", Category: "access", Reason: " x "})
	if err := ValidateSuggestion(s); err != nil {
		t.Fatal(err)
	}
	if s.Priority != "P2" || s.Reason != "x" {
		t.Fatalf("%+v", s)
	}
	if err := ValidateSuggestion(Suggestion{Priority: "P9", Category: "access"}); err == nil {
		t.Fatal("expected bad priority")
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if Age(now.Add(-3*time.Minute), now) != "3m" {
		t.Fatal(Age(now.Add(-3*time.Minute), now))
	}
	if Age(now.Add(-5*time.Hour), now) != "5h" {
		t.Fatal(Age(now.Add(-5*time.Hour), now))
	}
	if Age(now.Add(-72*time.Hour), now) != "3d" {
		t.Fatal(Age(now.Add(-72*time.Hour), now))
	}
	if Age(now.Add(-21*24*time.Hour), now) != "3w" {
		t.Fatal(Age(now.Add(-21*24*time.Hour), now))
	}
	if Age(time.Time{}, now) != "-" {
		t.Fatal("zero")
	}
}

func TestSort(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	items := []Item{
		{ID: "b", Status: StatusCompleted, Priority: "P1", CreatedAt: now},
		{ID: "a", Status: StatusPending, Priority: "P2", CreatedAt: now},
		{ID: "c", Status: StatusPending, Priority: "P1", CreatedAt: now.Add(time.Hour)},
		{ID: "d", Status: StatusPending, Priority: "P1", CreatedAt: now},
	}
	Sort(items)
	got := []string{items[0].ID, items[1].ID, items[2].ID, items[3].ID}
	want := []string{"d", "c", "a", "b"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}
