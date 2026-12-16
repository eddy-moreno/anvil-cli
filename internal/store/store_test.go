package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	if err := s.SaveTriage("jira:OPS-1", model.Suggestion{Priority: "P2", Category: "access", Reason: "vpn"}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus("jira:OPS-1", model.StatusNeedsRevision, model.StatusPending); err != nil {
		t.Fatal(err)
	}
	// A second write replaces the file, including on Windows.
	if err := s.SetStatus("jira:OPS-1", model.StatusCompleted, model.StatusPending); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "token") || strings.Contains(string(b), "secret") {
		t.Fatalf("state should not mention secrets: %s", b)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	it := model.Item{ID: "jira:OPS-1", Status: model.StatusPending, SourceStatus: model.StatusPending, NativeStatus: "Open"}
	again.Apply(&it)
	if it.Status != model.StatusCompleted || it.Priority != "P2" || it.Category != "access" {
		t.Fatalf("%+v", it)
	}
}

func TestOverrideDropsWhenSourceMoves(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus("jira:OPS-1", model.StatusCompleted, model.StatusPending); err != nil {
		t.Fatal(err)
	}
	same := model.Item{ID: "jira:OPS-1", Status: model.StatusPending, SourceStatus: model.StatusPending}
	s.Apply(&same)
	if same.Status != model.StatusCompleted {
		t.Fatalf("override missing: %+v", same)
	}
	moved := model.Item{ID: "jira:OPS-1", Status: model.StatusNeedsRevision, SourceStatus: model.StatusNeedsRevision}
	s.Apply(&moved)
	if moved.Status != model.StatusNeedsRevision {
		t.Fatalf("stale override applied: %+v", moved)
	}
}

func TestMergeKeepsTheOtherProcess(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveTriage("jira:1", model.Suggestion{Priority: "P1", Category: "access", Reason: "down"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.SetStatus("jira:2", model.StatusCompleted, model.StatusPending); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	one := model.Item{ID: "jira:1"}
	two := model.Item{ID: "jira:2", Status: model.StatusPending, SourceStatus: model.StatusPending}
	again.Apply(&one)
	again.Apply(&two)
	if one.Priority != "P1" || two.Status != model.StatusCompleted {
		t.Fatalf("one %+v two %+v", one, two)
	}
}

func TestAtomicWriteKeepsOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	orig := renameFile
	renameFile = func(string, string) error { return errors.New("busy") }
	t.Cleanup(func() { renameFile = orig })
	if err := atomicWrite(path, []byte("new\n")); err == nil {
		t.Fatal("expected rename to fail")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "old\n" {
		t.Fatalf("old file was replaced: %q", b)
	}
}
