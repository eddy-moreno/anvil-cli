// Package gchat adapts FoundryAI's Google Chat tools.
//
// search_messages lists recent messages (searchParameters is required; an
// empty object returns recent messages). send_message posts messageText to a
// conversationId. list_messages reads one known space and needs conversationId,
// so it is not the inbox.
package gchat

import (
	"context"
	"fmt"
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
	params := map[string]any{}
	if q := strings.TrimSpace(s.Cfg.Query); q != "" {
		params["keywords"] = []string{q}
	}
	size := config.Limit(s.Cfg.PageSize, 25, 50)
	raw, err := s.Client.Call(ctx, s.listTool(), map[string]any{
		"pageSize":         size,
		"searchParameters": params,
	})
	if err != nil {
		return nil, err
	}
	return parseMessages(raw)
}

func (s *Source) Get(ctx context.Context, nativeID string) (model.Item, error) {
	params := map[string]any{}
	if space := conversationOf(nativeID); space != "" {
		params["conversationId"] = space
	}
	raw, err := s.Client.Call(ctx, s.listTool(), map[string]any{
		"pageSize":         10,
		"searchParameters": params,
	})
	if err != nil {
		return model.Item{}, err
	}
	items, err := parseMessages(raw)
	if err != nil {
		return model.Item{}, err
	}
	for _, it := range items {
		if it.NativeID == nativeID {
			return it, nil
		}
	}
	return model.Item{}, fmt.Errorf("gchat: message %s was not found", nativeID)
}

func (s *Source) Reply(ctx context.Context, item model.Item, body string) error {
	space := item.Space
	if space == "" {
		space = conversationOf(item.NativeID)
	}
	if strings.TrimSpace(space) == "" {
		return fmt.Errorf("gchat: conversation id is empty")
	}
	args := map[string]any{
		"conversationId": space,
		"messageText":    body,
	}
	if item.ThreadRef != "" {
		args["threadId"] = item.ThreadRef
	}
	_, err := s.Client.Call(ctx, s.Names.GChatSend, args)
	return err
}

// SetStatus reports that Chat has no status field. The caller keeps the
// local overlay.
func (s *Source) SetStatus(context.Context, model.Item, model.Status) error {
	return sources.ErrRemoteUnsupported
}

func parseMessages(raw []byte) ([]model.Item, error) {
	items, _, err := coerce.Items(raw, "messages", "results")
	if err != nil {
		return nil, err
	}
	var out []model.Item
	for _, e := range items {
		m := coerce.Map(e)
		if m == nil || fromSpace(m) {
			continue
		}
		out = append(out, messageItem(m))
	}
	return out, nil
}

func messageItem(m map[string]any) model.Item {
	name := coerce.String(m["messageId"])
	if name == "" {
		name = coerce.String(m["name"])
	}
	if name == "" {
		name = coerce.String(m["id"])
	}
	text := coerce.String(m["plaintextBody"])
	if text == "" {
		text = coerce.String(m["text"])
	}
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
	threadRef := coerce.String(m["threadId"])
	if threadRef == "" {
		threadRef = coerce.String(thread["name"])
	}
	spaceName := coerce.String(m["conversationId"])
	if spaceName == "" {
		spaceName = coerce.String(space["name"])
	}
	if spaceName == "" {
		spaceName = conversationOf(name)
	}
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
		ThreadRef:    threadRef,
		Space:        spaceName,
		Subject:      coerce.String(space["displayName"]),
	}
	if text != "" {
		it.Thread = []model.Note{{Author: who, At: when, Body: text}}
	}
	return it
}

// fromSpace reports a room or a group chat. Direct messages stay in the list.
func fromSpace(m map[string]any) bool {
	space := coerce.Map(m["space"])
	kind := strings.ToUpper(strings.TrimSpace(first(
		coerce.String(space["spaceType"]),
		coerce.String(space["type"]),
		coerce.String(m["spaceType"]),
		coerce.String(m["type"]),
	)))
	switch kind {
	case "DIRECT_MESSAGE", "DM":
		return false
	case "SPACE", "ROOM", "GROUP_CHAT", "GROUP":
		return true
	}
	return strings.TrimSpace(coerce.String(space["displayName"])) != ""
}

func first(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func conversationOf(id string) string {
	const marker = "/messages/"
	if i := strings.Index(id, marker); i > 0 {
		return id[:i]
	}
	if strings.HasPrefix(id, "spaces/") && !strings.Contains(id, "/threads/") {
		return id
	}
	return ""
}
