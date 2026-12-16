package gchat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/sources"
)

func TestSearchSendAndNoStatus(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "search_messages":
			return map[string]any{"messages": []any{
				map[string]any{
					"name":       "spaces/AAA/messages/1",
					"text":       "Room chatter",
					"createTime": "2026-12-01T15:04:05Z",
					"sender":     map[string]any{"displayName": "Ada Lovelace", "email": "ada@groupon.com"},
					"space":      map[string]any{"name": "spaces/AAA", "displayName": "IT Help", "spaceType": "SPACE"},
					"thread":     map[string]any{"name": "spaces/AAA/threads/T1"},
				},
				map[string]any{
					"name":   "spaces/CCC/messages/3",
					"text":   "Unlabeled space",
					"sender": map[string]any{"displayName": "Grace Hopper"},
					"space":  map[string]any{"name": "spaces/CCC"},
				},
				map[string]any{
					"name":       "spaces/BBB/messages/2",
					"text":       "Need a laptop",
					"createTime": "2026-12-01T16:04:05Z",
					"sender":     map[string]any{"displayName": "Ada Lovelace", "email": "ada@groupon.com"},
					"space":      map[string]any{"name": "spaces/BBB", "spaceType": "DIRECT_MESSAGE"},
					"thread":     map[string]any{"name": "spaces/BBB/threads/T2"},
				},
			}}, nil
		case "send_message":
			return map[string]any{"ok": true}, nil
		default:
			t.Errorf("tool %s", name)
			return nil, nil
		}
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.Default().GChat)
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "gchat:spaces/BBB/messages/2" || items[0].Space != "spaces/BBB" {
		t.Fatalf("%+v", items)
	}
	if strings.Contains(items[0].Title, "Room") {
		t.Fatal("space message was listed")
	}
	if err := src.Reply(context.Background(), items[0], "On the way."); err != nil {
		t.Fatal(err)
	}
	if err := src.SetStatus(context.Background(), items[0], model.StatusCompleted); !errors.Is(err, sources.ErrRemoteUnsupported) {
		t.Fatal(err)
	}
	var sent bool
	for _, call := range mock.Calls {
		if call.Name == "send_message" && call.Args["messageText"] == "On the way." && call.Args["conversationId"] == "spaces/BBB" && call.Args["threadId"] == "spaces/BBB/threads/T2" {
			sent = true
		}
	}
	if !sent {
		t.Fatal("send was not called with space and thread")
	}
}

func TestGetRejectsADifferentMessage(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Handle = func(name string, args map[string]any) (any, error) {
		return map[string]any{"messages": []any{map[string]any{
			"name": "spaces/AAA/messages/9",
			"text": "other",
		}}}, nil
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.Default().GChat)
	_, err = src.Get(context.Background(), "spaces/AAA/messages/1")
	if err == nil {
		t.Fatal("expected a miss")
	}
}

func TestReplyRequiresConversation(t *testing.T) {
	src := New(nil, fai.DefaultNames(), config.GChat{})
	err := src.Reply(context.Background(), model.Item{NativeID: "hello"}, "hi")
	if err == nil || !strings.Contains(err.Error(), "conversation") {
		t.Fatal(err)
	}
}

func TestParseMessagesReturnsErrors(t *testing.T) {
	if _, err := parseMessages([]byte(`{`)); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestConfiguredListTool(t *testing.T) {
	names := fai.DefaultNames()
	names.GChatList = "list_chat_messages"
	src := New(nil, names, config.GChat{})
	if src.listTool() != "list_chat_messages" {
		t.Fatal(src.listTool())
	}
}
