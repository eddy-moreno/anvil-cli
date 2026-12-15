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
		case "search_threads":
			if args["query"] == "" || args["pageSize"] == nil {
				t.Errorf("search_threads args %#v", args)
			}
			return map[string]any{"threads": []any{map[string]any{
				"id": "t1",
				"messages": []any{map[string]any{
					"id": "m1", "threadId": "t1", "labelIds": []any{"INBOX", "UNREAD"},
					"snippet": "Can you reset my VPN token?",
					"subject": "VPN token",
					"sender":  map[string]any{"displayName": "Ada Lovelace", "email": "ada@groupon.com"},
					"date":    "2026-12-01T15:04:05Z",
				}},
			}}}, nil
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
			to, _ := call.Args["to"].([]any)
			if len(to) == 1 && to[0] == "ada@groupon.com" && call.Args["subject"] == "Re: VPN token" && call.Args["replyThreadId"] == "t1" {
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
