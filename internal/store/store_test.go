package store

import (
	"os"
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
	if err := s.SetStatus("jira:OPS-1", model.StatusNeedsRevision); err != nil {
		t.Fatal(err)
	}
	// A second write replaces the file, including on Windows.
	if err := s.SetStatus("jira:OPS-1", model.StatusCompleted); err != nil {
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
	it := model.Item{ID: "jira:OPS-1", Status: model.StatusPending, NativeStatus: "Open"}
	again.Apply(&it)
	if it.Status != model.StatusCompleted || it.Priority != "P2" || it.Category != "access" {
		t.Fatalf("%+v", it)
	}
}
