// Package gchat adapts Google Chat-shaped FoundryAI tools.
//
// search_messages and send_message are the default Chat tools. list_messages
// is wired to Gmail, because that is the name Eddy gave Gmail; set
// tools.gchat_list once tools/list confirms a Chat list tool. search_threads
// is not called: it sits with the Gmail tool names. Argument shapes for Chat
// are assumptions and are documented in the README.
package gchat

import (
	"context"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/coerce"
	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/sources"
)

// Source reads and sends Google Chat messages through FoundryAI.
type Source struct {
	Client *fai.Client
	Names  fai.Names
	Cfg    config.GChat
}

// New builds a Chat source.
func New(c *fai.Client, names fai.Names, cfg config.GChat) *Source {
	return &Source{Client: c, Names: names, Cfg: cfg}
}

func (s *Source) Name() string { return "gchat" }

func (s *Source) listTool() string {
	if strings.TrimSpace(s.Names.GChatList) != "" {
		return s.Names.GChatList
	}
	return s.Names.GChatSearch
}

func (s *Source) List(ctx context.Context) ([]model.Item, error) {
	args := map[string]any{}
	if q := strings.TrimSpace(s.Cfg.Query); q != "" {
		args["query"] = q
	}
	size := config.Limit(s.Cfg.PageSize, 25, 50)
	args["pageSize"] = size
	raw, err := s.Client.Call(ctx, s.listTool(), args)
	if err != nil {
		return nil, err
	}
	return parseMessages(raw), nil
}

func (s *Source) Get(ctx context.Context, nativeID string) (model.Item, error) {
	raw, err := s.Client.Call(ctx, s.listTool(), map[string]any{
		"query":    nativeID,
		"pageSize": 10,
	})
	if err != nil {
		return model.Item{}, err
	}
	items := parseMessages(raw)
	for _, it := range items {
		if it.NativeID == nativeID {
			return it, nil
		}
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return model.Item{
		ID:       model.ID("gchat", nativeID),
		Source:   "gchat",
		NativeID: nativeID,
		Title:    nativeID,
		Status:   model.StatusPending,
		Body:     "Chat message could not be reloaded. What was on the list is the latest copy anvil had.",
	}, nil
}

func (s *Source) Reply(ctx context.Context, item model.Item, body string) error {
	args := map[string]any{"text": body}
	if item.Space != "" {
		args["space"] = item.Space
	}
	if item.ThreadRef != "" {
		args["thread"] = item.ThreadRef
	}
	_, err := s.Client.Call(ctx, s.Names.GChatSend, args)
	return err
}

// SetStatus reports that Chat has no status field. The caller keeps the
// local overlay.
func (s *Source) SetStatus(context.Context, model.Item, model.Status) error {
	return sources.ErrRemoteUnsupported
}

func parseMessages(raw []byte) []model.Item {
	items, _, err := coerce.Items(raw, "messages", "results")
	if err != nil {
		return nil
	}
	var out []model.Item
	for _, e := range items {
		m := coerce.Map(e)
		if m == nil {
			continue
		}
		out = append(out, messageItem(m))
	}
	return out
}

func messageItem(m map[string]any) model.Item {
	name := coerce.String(m["name"])
	if name == "" {
		name = coerce.String(m["id"])
	}
	text := coerce.String(m["text"])
	if text == "" {
		text = coerce.Text(m["formattedText"])
	}
	sender := coerce.Map(m["sender"])
	who := coerce.String(sender["displayName"])
	email := coerce.String(sender["email"])
	if who == "" {
		who = email
	}
	if who == "" {
		who = "unknown"
	}
	space := coerce.Map(m["space"])
	thread := coerce.Map(m["thread"])
	title := text
	if i := strings.IndexByte(title, '\n'); i >= 0 {
		title = title[:i]
	}
	if title == "" {
		title = coerce.String(space["displayName"])
	}
	when := coerce.Time(m["createTime"])
	it := model.Item{
		ID:           model.ID("gchat", name),
		Source:       "gchat",
		NativeID:     name,
		Title:        title,
		Requester:    who,
		CreatedAt:    when,
		Status:       model.StatusPending,
		NativeStatus: "message",
		Body:         text,
		ReplyTo:      email,
		ThreadRef:    coerce.String(thread["name"]),
		Space:        coerce.String(space["name"]),
		Subject:      coerce.String(space["displayName"]),
	}
	if text != "" {
		it.Thread = []model.Note{{Author: who, At: when, Body: text}}
	}
	return it
}
