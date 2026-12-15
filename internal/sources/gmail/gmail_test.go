package gmail

import (
	"context"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestMapLabels(t *testing.T) {
	if MapLabels([]string{"INBOX", "UNREAD"}) != model.StatusPending {
		t.Fatal("pending")
	}
	if MapLabels([]string{"NEEDS-REVISION"}) != model.StatusNeedsRevision {
		t.Fatal("revision")
	}
	if MapLabels([]string{"CATEGORY_PERSONAL"}) != model.StatusCompleted {
		t.Fatal("archived")
	}
}

func TestListFetchSendArchive(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "list_messages":
			return map[string]any{"messages": []any{map[string]any{"id": "m1", "threadId": "t1"}}}, nil
		case "get_message":
			return map[string]any{
				"id": "m1", "threadId": "t1", "labelIds": []any{"INBOX", "UNREAD"},
				"snippet": "Can you reset my VPN token?",
				"payload": map[string]any{"headers": []any{
					map[string]any{"name": "From", "value": "Ada Lovelace <ada@groupon.com>"},
					map[string]any{"name": "Subject", "value": "VPN token"},
					map[string]any{"name": "Date", "value": "Mon, 01 Dec 2026 15:04:05 +0000"},
				}},
			}, nil
		case "gmail_send_message", "update_message_labels":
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
	src := New(client, fai.DefaultNames(), config.Default().Gmail)
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "VPN token" || items[0].ReplyTo != "ada@groupon.com" || items[0].Status != model.StatusPending {
		t.Fatalf("%+v", items[0])
	}
	if err := src.Reply(context.Background(), items[0], "Reset sent."); err != nil {
		t.Fatal(err)
	}
	if err := src.SetStatus(context.Background(), items[0], model.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	var sent, archived bool
	for _, call := range mock.Calls {
		if call.Name == "gmail_send_message" {
			if call.Args["to"] == "ada@groupon.com" && call.Args["subject"] == "Re: VPN token" && call.Args["threadId"] == "t1" {
				sent = true
			}
		}
		if call.Name == "update_message_labels" {
			archived = true
		}
	}
	if !sent || !archived {
		t.Fatalf("sent %v archived %v", sent, archived)
	}
}
