// Package gmail adapts FoundryAI's Gmail tools.
//
// Listing uses search_threads (query, pageSize). list_messages is Google Chat
// and requires a conversation id, so it is not the inbox. Reading one message
// uses get_message (messageId, messageFormat). Sending uses gmail_send_message
// with to as a list of addresses and replyThreadId. Labels use
// update_message_labels.
package gmail

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/coerce"
	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// Source reads and sends Gmail through FoundryAI.
type Source struct {
	Client *fai.Client
	Names  fai.Names
	Cfg    config.Gmail
	// Me is the signed-in address. Empty means look it up with whoami.
	Me string
}

// New builds a Gmail source.
func New(c *fai.Client, names fai.Names, cfg config.Gmail) *Source {
	return &Source{Client: c, Names: names, Cfg: cfg}
}

func (s *Source) Name() string { return "gmail" }

// MapLabels maps Gmail label ids onto anvil's states.
func MapLabels(labels []string) model.Status {
	set := map[string]bool{}
	for _, l := range labels {
		set[strings.ToUpper(l)] = true
	}
	if set["NEEDS-REVISION"] || set["NEEDS_REVISION"] {
		return model.StatusNeedsRevision
	}
	if set["INBOX"] || set["UNREAD"] {
		return model.StatusPending
	}
	if len(labels) == 0 {
		return model.StatusPending
	}
	return model.StatusCompleted
}

func (s *Source) List(ctx context.Context) ([]model.Item, error) {
	max := config.Limit(s.Cfg.MaxResults, 20, 50)
	raw, err := s.Client.Call(ctx, s.Names.GmailList, map[string]any{
		"query":    s.Cfg.Query,
		"pageSize": max,
	})
	if err != nil {
		return nil, err
	}
	rows, _, err := coerce.Items(raw, "threads", "messages", "emails")
	if err != nil {
		return nil, err
	}
	var out []model.Item
	for _, e := range rows {
		m := coerce.Map(e)
		if m == nil {
			continue
		}
		if len(out) >= max {
			break
		}
		if msgs, ok := m["messages"].([]any); ok {
			if len(msgs) > 0 {
				var parsed []map[string]any
				for _, rawMsg := range msgs {
					if mm := coerce.Map(rawMsg); mm != nil {
						parsed = append(parsed, mm)
					}
				}
				it := s.threadItem(ctx, coerce.String(m["id"]), parsed, coerce.String(m["viewUrl"]))
				if it.NativeID != "" {
					out = append(out, it)
				}
			} else if tid := coerce.String(m["id"]); tid != "" {
				out = append(out, emailStub(tid))
			}
			continue
		}
		if bareThread(m) {
			out = append(out, emailStub(coerce.String(m["id"])))
			continue
		}
		if coerce.String(m["subject"]) == "" && coerce.String(m["snippet"]) == "" && header(m, "Subject") == "" {
			id := messageID(m)
			if id == "" {
				continue
			}
			full, err := s.fetchMessage(ctx, id)
			if err != nil {
				return nil, err
			}
			out = append(out, full)
			continue
		}
		out = append(out, s.threadItem(ctx, "", []map[string]any{m}, ""))
	}
	return out, nil
}

func (s *Source) Get(ctx context.Context, nativeID string) (model.Item, error) {
	if it, err := s.fetchMessage(ctx, nativeID); err == nil && (it.NativeID == nativeID || it.ThreadRef == nativeID || hasMessage(it.MessageIDs, nativeID)) {
		return it, nil
	}
	items, err := s.List(ctx)
	if err != nil {
		return model.Item{}, err
	}
	for _, it := range items {
		if it.NativeID == nativeID || it.ThreadRef == nativeID || hasMessage(it.MessageIDs, nativeID) {
			return it, nil
		}
	}
	return model.Item{}, fmt.Errorf("gmail: thread %s was not found", nativeID)
}

func (s *Source) fetchMessage(ctx context.Context, nativeID string) (model.Item, error) {
	raw, err := s.Client.Call(ctx, s.Names.GmailGet, map[string]any{
		"messageId":     nativeID,
		"messageFormat": "PLAIN_TEXT",
	})
	if err != nil {
		return model.Item{}, err
	}
	if msgs, _, err := coerce.Items(raw, "messages"); err == nil && len(msgs) > 0 {
		var parsed []map[string]any
		for _, e := range msgs {
			if m := coerce.Map(e); m != nil {
				parsed = append(parsed, m)
			}
		}
		return s.threadItem(ctx, "", parsed, ""), nil
	}
	m, err := coerce.Object(raw)
	if err != nil {
		return model.Item{}, err
	}
	if inner := coerce.Map(m["message"]); inner != nil {
		m = inner
	}
	return s.threadItem(ctx, "", []map[string]any{m}, ""), nil
}

func (s *Source) Reply(ctx context.Context, item model.Item, body string) error {
	if strings.TrimSpace(item.ReplyTo) == "" {
		return errNoRecipient
	}
	subject := item.Subject
	if subject == "" {
		subject = item.Title
	}
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	args := map[string]any{
		"to":      []string{item.ReplyTo},
		"subject": subject,
		"body":    body,
	}
	if len(item.CC) > 0 {
		args["cc"] = item.CC
	}
	if item.ThreadRef != "" {
		args["replyThreadId"] = item.ThreadRef
	}
	_, err := s.Client.Call(ctx, s.Names.GmailSend, args)
	return err
}

// SetStatus archives on completed (remove INBOX and UNREAD) and puts every
// other state back in the inbox. needs-revision stays in the inbox; the
// precise state is the local overlay. Label ids are the Gmail system ids.
func (s *Source) SetStatus(ctx context.Context, item model.Item, status model.Status) error {
	ids := item.MessageIDs
	if len(ids) == 0 {
		return fmt.Errorf("gmail thread %s has no messages to label", item.NativeID)
	}
	for _, id := range ids {
		args := map[string]any{"messageId": id}
		if status == model.StatusCompleted {
			args["removeLabelIds"] = []string{"INBOX", "UNREAD"}
		} else {
			args["addLabelIds"] = []string{"INBOX"}
		}
		if _, err := s.Client.Call(ctx, s.Names.GmailLabels, args); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) self(ctx context.Context) string {
	if strings.TrimSpace(s.Me) != "" || s.Client == nil {
		return strings.ToLower(strings.TrimSpace(s.Me))
	}
	id, err := s.Client.WhoAmI(ctx, s.Names.WhoAmI)
	if err != nil {
		return ""
	}
	s.Me = id.Email
	return strings.ToLower(strings.TrimSpace(s.Me))
}

// threadItem keys the item by the Gmail thread so a new message does not
// drop a saved triage or status. The reply goes to the latest sender who is
// not the signed-in user, and keeps that message's CC.
func (s *Source) threadItem(ctx context.Context, threadID string, msgs []map[string]any, url string) model.Item {
	me := s.self(ctx)
	var notes []model.Note
	var ids []string
	var last model.Item
	var reply model.Item
	var replyMsg map[string]any
	for _, m := range msgs {
		it := messageItem(m)
		if it.NativeID != "" {
			ids = append(ids, it.NativeID)
		}
		notes = append(notes, noteFrom(m))
		last = it
		if it.ReplyTo != "" && !sameEmail(it.ReplyTo, me) {
			reply = it
			replyMsg = m
		}
	}
	base := last
	if reply.NativeID != "" {
		base = reply
	} else if len(msgs) > 0 {
		replyMsg = msgs[len(msgs)-1]
	}
	if threadID == "" {
		threadID = base.ThreadRef
	}
	if threadID == "" {
		threadID = base.NativeID
	}
	base.ID = model.ID("gmail", threadID)
	base.NativeID = threadID
	base.ThreadRef = threadID
	base.Thread = notes
	base.MessageIDs = ids
	base.CC = ccList(replyMsg, me, base.ReplyTo)
	if url != "" {
		base.URL = url
	}
	if last.NativeID != "" {
		base.Status = last.Status
		base.NativeStatus = last.NativeStatus
	}
	return base
}

type noRecipientError struct{}

func (noRecipientError) Error() string { return "gmail message has no reply address" }

var errNoRecipient = noRecipientError{}

func messageItem(m map[string]any) model.Item {
	id := messageID(m)
	thread := coerce.String(m["threadId"])
	if thread == "" {
		thread = coerce.String(m["thread_id"])
	}
	subject := coerce.String(m["subject"])
	if subject == "" {
		subject = header(m, "Subject")
	}
	who, email := party(m["sender"])
	if email == "" && who == "" {
		from := coerce.String(m["from"])
		if from == "" {
			from = header(m, "From")
		}
		who, email = coerce.DisplayName(from), coerce.Email(from)
	}
	labels := coerce.Strings(m["labelIds"])
	if len(labels) == 0 {
		labels = coerce.Strings(m["labels"])
	}
	body := coerce.String(m["plaintextBody"])
	if body == "" {
		body = bodyText(m)
	}
	if body == "" {
		body = coerce.String(m["snippet"])
	}
	when := coerce.Time(m["internalDate"])
	if when.IsZero() {
		when = coerce.Time(m["date"])
	}
	if when.IsZero() {
		when = coerce.Time(header(m, "Date"))
	}
	if who == "" {
		who = email
	}
	if who == "" {
		who = "unknown"
	}
	url := coerce.String(m["viewUrl"])
	return model.Item{
		ID:           model.ID("gmail", id),
		Source:       "gmail",
		NativeID:     id,
		Title:        subject,
		Requester:    who,
		CreatedAt:    when,
		Status:       MapLabels(labels),
		NativeStatus: strings.Join(labels, ","),
		Body:         body,
		URL:          url,
		ReplyTo:      email,
		ThreadRef:    thread,
		Subject:      subject,
	}
}

func party(v any) (name, email string) {
	if m := coerce.Map(v); m != nil {
		name = coerce.String(m["displayName"])
		if name == "" {
			name = coerce.String(m["name"])
		}
		email = coerce.String(m["email"])
		if email == "" {
			email = coerce.String(m["address"])
		}
		return name, email
	}
	s := coerce.String(v)
	return coerce.DisplayName(s), coerce.Email(s)
}

func messageID(m map[string]any) string {
	for _, k := range []string{"id", "messageId", "message_id"} {
		if s := coerce.String(m[k]); s != "" {
			return s
		}
	}
	return ""
}

func header(m map[string]any, name string) string {
	payload := coerce.Map(m["payload"])
	headers, _ := payload["headers"].([]any)
	if headers == nil {
		headers, _ = m["headers"].([]any)
	}
	for _, h := range headers {
		hm := coerce.Map(h)
		if strings.EqualFold(coerce.String(hm["name"]), name) {
			return coerce.String(hm["value"])
		}
	}
	return ""
}

func bodyText(m map[string]any) string {
	if _, isObj := m["body"].(map[string]any); !isObj {
		if s := coerce.String(m["body"]); s != "" {
			return s
		}
	}
	payload := coerce.Map(m["payload"])
	if payload == nil {
		payload = m
	}
	if plain := partText(payload, "text/plain"); plain != "" {
		return plain
	}
	if any := partText(payload, ""); any != "" {
		return any
	}
	return decode64(coerce.String(coerce.Map(payload["body"])["data"]))
}

func partText(m map[string]any, mime string) string {
	if mime == "" || strings.EqualFold(coerce.String(m["mimeType"]), mime) {
		if data := coerce.String(coerce.Map(m["body"])["data"]); data != "" {
			if text := decode64(data); text != "" {
				return text
			}
		}
	}
	parts, _ := m["parts"].([]any)
	for _, p := range parts {
		if text := partText(coerce.Map(p), mime); text != "" {
			return text
		}
	}
	return ""
}

func decode64(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding} {
		b, err := enc.DecodeString(s)
		if err == nil {
			return string(b)
		}
	}
	return ""
}

func noteFrom(m map[string]any) model.Note {
	it := messageItem(m)
	return model.Note{Author: it.Requester, At: it.CreatedAt, Body: it.Body}
}

func emailStub(threadID string) model.Item {
	return model.Item{
		ID:        model.ID("gmail", threadID),
		Source:    "gmail",
		NativeID:  threadID,
		ThreadRef: threadID,
		Title:     "Email",
		Requester: "unknown",
		Status:    model.StatusPending,
	}
}

func bareThread(m map[string]any) bool {
	if coerce.String(m["id"]) == "" {
		return false
	}
	for _, key := range []string{"subject", "snippet", "from", "sender", "plaintextBody"} {
		if coerce.String(m[key]) != "" || coerce.Map(m[key]) != nil {
			return false
		}
	}
	return header(m, "Subject") == "" && header(m, "From") == ""
}

func hasMessage(ids []string, id string) bool {
	for _, each := range ids {
		if each == id {
			return true
		}
	}
	return false
}

func sameEmail(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	return a != "" && a == b
}

func ccList(m map[string]any, me, to string) []string {
	if m == nil {
		return nil
	}
	var raw []string
	switch cc := m["cc"].(type) {
	case []any:
		for _, e := range cc {
			_, email := party(e)
			raw = append(raw, email)
		}
	case string:
		for _, part := range strings.Split(cc, ",") {
			raw = append(raw, coerce.Email(part))
		}
	default:
		if cc != nil {
			_, email := party(cc)
			raw = append(raw, email)
		}
	}
	if h := header(m, "Cc"); h != "" {
		for _, part := range strings.Split(h, ",") {
			raw = append(raw, coerce.Email(part))
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, e := range raw {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || sameEmail(e, me) || sameEmail(e, to) || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}
