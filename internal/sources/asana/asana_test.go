package asana

import (
	"context"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestMapStatus(t *testing.T) {
	if MapStatus(false, "") != model.StatusPending {
		t.Fatal("pending")
	}
	if MapStatus(true, "") != model.StatusCompleted {
		t.Fatal("done")
	}
	if MapStatus(true, "changes_requested") != model.StatusNeedsRevision {
		t.Fatal("revision")
	}
}

func TestListCommentAndComplete(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "get_my_tasks":
			if args["completed_since"] != "now" {
				t.Errorf("completed_since %v", args["completed_since"])
			}
			return map[string]any{"data": []any{map[string]any{
				"gid":             "9001",
				"name":            "Laptop for a new hire",
				"notes":           "Need a 14 inch laptop",
				"completed":       false,
				"created_at":      "2026-12-10T12:00:00Z",
				"permalink_url":   "https://app.asana.com/0/1/9001",
				"created_by":      map[string]any{"name": "Grace Hopper"},
				"approval_status": "pending",
			}}}, nil
		case "get_task":
			return map[string]any{"data": map[string]any{
				"gid": "9001", "name": "Laptop for a new hire", "notes": "Need a 14 inch laptop",
				"created_by": map[string]any{"name": "Grace Hopper"},
			}}, nil
		case "get_task_stories":
			return []any{map[string]any{
				"text": "Still needed this week", "created_at": "2026-12-11T12:00:00Z",
				"created_by": map[string]any{"name": "Grace Hopper"},
			}}, nil
		case "add_comment", "update_tasks":
			return map[string]any{"ok": true}, nil
		default:
			t.Errorf("tool %s", name)
			return map[string]any{}, nil
		}
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.Default().Asana)
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "asana:9001" || items[0].Requester != "Grace Hopper" {
		t.Fatalf("%+v", items)
	}
	if items[0].URL != "https://app.asana.com/0/1/9001" {
		t.Fatalf("link %q", items[0].URL)
	}
	got, err := src.Get(context.Background(), "9001")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Thread) != 1 || got.Body != "Need a 14 inch laptop" {
		t.Fatalf("%+v", got)
	}
	if got.URL != "https://app.asana.com/0/0/9001" {
		t.Fatalf("link %q", got.URL)
	}
	if err := src.Reply(context.Background(), got, "Ordered."); err != nil {
		t.Fatal(err)
	}
	if err := src.SetStatus(context.Background(), got, model.StatusCompleted); err != nil {
		t.Fatal(err)
	}
}

func TestHTMLNotesAndComment(t *testing.T) {
	body := taskBody(map[string]any{"html_notes": "<body>Need <b>VPN</b> access</body>"})
	if body != "Need VPN access" {
		t.Fatalf("body %q", body)
	}
	notes := parseStories([]byte(`{"data":[{"html_text":"<p>Please today</p>","created_by":{"name":"Ada"}}]}`))
	if len(notes) != 1 || notes[0].Body != "Please today" || notes[0].Author != "Ada" {
		t.Fatalf("%+v", notes)
	}
}
