package coerce

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTextADF(t *testing.T) {
	raw := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{"type": "paragraph", "content": []any{
				map[string]any{"type": "text", "text": "Need VPN"},
			}},
		},
	}
	if got := Text(raw); got != "Need VPN" {
		t.Fatalf("got %q", got)
	}
}

func TestTimeFormats(t *testing.T) {
	j := Time("2026-12-01T15:04:05.000+0000")
	if j.IsZero() || j.Hour() != 15 {
		t.Fatalf("jira time %v", j)
	}
	r := Time("2026-12-10T12:00:00.000Z")
	if r.IsZero() {
		t.Fatal("rfc3339")
	}
	ms := Time(float64(1_733_000_000_000))
	if ms.Before(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal(ms)
	}
}

func TestItems(t *testing.T) {
	raw := json.RawMessage(`{"data":[{"gid":"1"}]}`)
	items, _, err := Items(raw, "data", "tasks")
	if err != nil || len(items) != 1 {
		t.Fatal(err, len(items))
	}
}

func TestEmail(t *testing.T) {
	if Email("Ada Lovelace <ada@groupon.com>") != "ada@groupon.com" {
		t.Fatal(Email("Ada Lovelace <ada@groupon.com>"))
	}
	if DisplayName("Ada Lovelace <ada@groupon.com>") != "Ada Lovelace" {
		t.Fatal(DisplayName("Ada Lovelace <ada@groupon.com>"))
	}
}
