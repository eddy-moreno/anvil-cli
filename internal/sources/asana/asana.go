// Package asana adapts FoundryAI's Asana tools.
// Argument names match get_my_tasks, get_task, get_task_stories,
// update_tasks, and add_comment.
package asana

import (
	"context"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/coerce"
	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

const optFields = "gid,name,notes,html_notes,completed,completed_at,created_at,permalink_url,assignee.name,created_by.name,due_on,approval_status"

// Source reads and updates Asana tasks through FoundryAI.
type Source struct {
	Client *fai.Client
	Names  fai.Names
	Cfg    config.Asana
}

// New builds an Asana source.
func New(c *fai.Client, names fai.Names, cfg config.Asana) *Source {
	return &Source{Client: c, Names: names, Cfg: cfg}
}

func (s *Source) Name() string { return "asana" }

// MapStatus maps completion and approval_status onto anvil's states.
// changes_requested wins over completed, because that is the closest native
// signal for "needs revision".
func MapStatus(completed bool, approval string) model.Status {
	switch strings.ToLower(strings.TrimSpace(approval)) {
	case "changes_requested":
		return model.StatusNeedsRevision
	}
	if completed {
		return model.StatusCompleted
	}
	return model.StatusPending
}

func (s *Source) List(ctx context.Context) ([]model.Item, error) {
	limit := config.Limit(s.Cfg.Limit, 50, 100)
	var all []model.Item
	offset := ""
	for page := 0; page < 3; page++ {
		args := map[string]any{
			"limit":      limit,
			"opt_fields": optFields,
		}
		if s.Cfg.CompletedSince != "" && s.Cfg.CompletedSince != "all" {
			args["completed_since"] = s.Cfg.CompletedSince
		}
		if offset != "" {
			args["offset"] = offset
		}
		raw, err := s.Client.Call(ctx, s.Names.AsanaMyTasks, args)
		if err != nil {
			return nil, err
		}
		items, root, err := coerce.Items(raw, "data", "tasks")
		if err != nil {
			return nil, err
		}
		for _, e := range items {
			if m := coerce.Map(e); m != nil {
				all = append(all, taskItem(m))
			}
		}
		if len(all) >= limit {
			return all[:limit], nil
		}
		next := coerce.Map(root["next_page"])
		offset = coerce.String(next["offset"])
		if offset == "" {
			break
		}
	}
	return all, nil
}

func (s *Source) Get(ctx context.Context, nativeID string) (model.Item, error) {
	raw, err := s.Client.Call(ctx, s.Names.AsanaGet, map[string]any{
		"task_id":          nativeID,
		"opt_fields":       optFields,
		"include_comments": true,
		"comment_limit":    20,
	})
	if err != nil {
		return model.Item{}, err
	}
	m, err := objectOrData(raw)
	if err != nil {
		return model.Item{}, err
	}
	it := taskItem(m)
	if it.NativeID == "" {
		it.NativeID = nativeID
		it.ID = model.ID("asana", nativeID)
		it.Source = "asana"
	}
	stories, err := s.Client.Call(ctx, s.Names.AsanaStories, map[string]any{
		"task_id":          nativeID,
		"resource_subtype": "comment_added",
		"limit":            50,
	})
	if err != nil {
		return it, nil
	}
	if notes := parseStories(stories); len(notes) > 0 {
		it.Thread = notes
	}
	return it, nil
}

func (s *Source) Reply(ctx context.Context, item model.Item, body string) error {
	_, err := s.Client.Call(ctx, s.Names.AsanaComment, map[string]any{
		"task_id": item.NativeID,
		"text":    body,
	})
	return err
}

// SetStatus sets completed. needs-revision is not a native Asana state for
// ordinary tasks, so it is stored as incomplete and kept precisely in the
// local overlay.
func (s *Source) SetStatus(ctx context.Context, item model.Item, status model.Status) error {
	_, err := s.Client.Call(ctx, s.Names.AsanaUpdate, map[string]any{
		"tasks": []any{map[string]any{
			"task":      item.NativeID,
			"completed": status == model.StatusCompleted,
		}},
	})
	return err
}

func objectOrData(raw []byte) (map[string]any, error) {
	m, err := coerce.Object(raw)
	if err != nil {
		return nil, err
	}
	if d := coerce.Map(m["data"]); d != nil {
		return d, nil
	}
	return m, nil
}

func taskItem(m map[string]any) model.Item {
	gid := coerce.String(m["gid"])
	createdBy := coerce.Map(m["created_by"])
	name := coerce.String(createdBy["name"])
	if name == "" {
		name = "unknown"
	}
	approval := coerce.String(m["approval_status"])
	return model.Item{
		ID:           model.ID("asana", gid),
		Source:       "asana",
		NativeID:     gid,
		Title:        coerce.String(m["name"]),
		Requester:    name,
		CreatedAt:    coerce.Time(m["created_at"]),
		Status:       MapStatus(coerce.Bool(m["completed"]), approval),
		NativeStatus: nativeAsana(coerce.Bool(m["completed"]), approval),
		Body:         taskBody(m),
		URL:          taskURL(m, gid),
		Subject:      coerce.String(m["name"]),
	}
}

func taskURL(m map[string]any, gid string) string {
	for _, key := range []string{"permalink_url", "permalinkUrl", "url"} {
		if u := strings.TrimSpace(coerce.String(m[key])); u != "" {
			return u
		}
	}
	if gid == "" {
		return ""
	}
	return "https://app.asana.com/0/0/" + gid
}

func taskBody(m map[string]any) string {
	if body := strings.TrimSpace(coerce.Text(m["notes"])); body != "" {
		return body
	}
	return stripTags(coerce.String(m["html_notes"]))
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func nativeAsana(completed bool, approval string) string {
	if approval != "" {
		return approval
	}
	if completed {
		return "completed"
	}
	return "incomplete"
}

func parseStories(raw []byte) []model.Note {
	items, _, err := coerce.Items(raw, "stories", "data")
	if err != nil {
		return nil
	}
	var out []model.Note
	for _, e := range items {
		m := coerce.Map(e)
		if m == nil {
			continue
		}
		text := coerce.String(m["text"])
		if strings.TrimSpace(text) == "" {
			text = stripTags(coerce.String(m["html_text"]))
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		by := coerce.Map(m["created_by"])
		name := coerce.String(by["name"])
		if name == "" {
			name = "unknown"
		}
		out = append(out, model.Note{Author: name, At: coerce.Time(m["created_at"]), Body: text})
	}
	return out
}
