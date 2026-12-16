// Package jira adapts FoundryAI's Jira tools.
// Argument names match the Atlassian MCP tools FAI exposes:
// searchJiraIssuesUsingJql, getJiraIssue, listJiraIssueComments,
// addOrEditJiraIssueComment, transitionJiraIssue.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/coerce"
	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// Source reads and updates Jira issues through FoundryAI.
type Source struct {
	Client *fai.Client
	Names  fai.Names
	Cloud  string
	Cfg    config.Jira
}

// New builds a Jira source.
func New(c *fai.Client, names fai.Names, cloud string, cfg config.Jira) *Source {
	return &Source{Client: c, Names: names, Cloud: cloud, Cfg: cfg}
}

func (s *Source) Name() string { return "jira" }

// MapStatus maps a Jira status name and statusCategory key onto anvil's states.
func MapStatus(name, categoryKey string) model.Status {
	if strings.EqualFold(categoryKey, "done") {
		return model.StatusCompleted
	}
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case n == "done" || n == "closed" || n == "resolved" || n == "complete" || n == "completed" || n == "cancelled" || n == "canceled" || strings.Contains(n, "won't") || strings.Contains(n, "wont do"):
		return model.StatusCompleted
	case strings.Contains(n, "needs revision") || strings.Contains(n, "reopen") || strings.Contains(n, "changes requested") || strings.Contains(n, "waiting for customer") || strings.Contains(n, "waiting for reporter") || strings.Contains(n, "needs info"):
		return model.StatusNeedsRevision
	default:
		return model.StatusPending
	}
}

func (s *Source) List(ctx context.Context) ([]model.Item, error) {
	items, err := s.search(ctx, s.Cfg.JQL)
	if err == nil && len(items) > 0 {
		return items, nil
	}
	// A narrow JQL, or one this Jira rejects, comes back empty or as an error.
	// The fallback is the signed-in user's own open and recent issues.
	alt := `assignee = currentUser() OR reporter = currentUser() ORDER BY updated DESC`
	if strings.TrimSpace(s.Cfg.JQL) == alt {
		return items, err
	}
	more, err2 := s.search(ctx, alt)
	if err2 != nil {
		if err != nil {
			return nil, err
		}
		return items, nil
	}
	if len(more) > 0 || err != nil {
		return more, nil
	}
	return items, nil
}

func (s *Source) search(ctx context.Context, jql string) ([]model.Item, error) {
	max := config.Limit(s.Cfg.MaxResults, 50, 100)
	var all []model.Item
	pageToken := ""
	for page := 0; page < 5; page++ {
		args := map[string]any{
			"cloudId":               s.Cloud,
			"jql":                   jql,
			"maxResults":            max,
			"fields":                jiraFieldList,
			"responseContentFormat": "markdown",
		}
		if pageToken != "" {
			args["nextPageToken"] = pageToken
		}
		raw, err := s.Client.Call(ctx, s.Names.JiraSearch, args)
		if err != nil && page == 0 && pageToken == "" {
			// Some Jira tools reject the fields list. Ask again with just the query.
			raw, err = s.Client.Call(ctx, s.Names.JiraSearch, map[string]any{
				"cloudId":    s.Cloud,
				"jql":        jql,
				"maxResults": max,
			})
		}
		if err != nil {
			return nil, err
		}
		batch, next, last, err := parseIssues(raw)
		if err != nil {
			return nil, err
		}
		for i := range batch {
			batch[i] = s.withLink(batch[i])
		}
		all = append(all, batch...)
		if len(all) >= max {
			return all[:max], nil
		}
		if last || next == "" {
			break
		}
		pageToken = next
	}
	return all, nil
}

func (s *Source) Get(ctx context.Context, nativeID string) (model.Item, error) {
	raw, err := s.Client.Call(ctx, s.Names.JiraGet, map[string]any{
		"cloudId":               s.Cloud,
		"issueIdOrKey":          nativeID,
		"fields":                jiraFieldList,
		"responseContentFormat": "markdown",
	})
	if err != nil {
		return model.Item{}, err
	}
	items, _, _, err := parseIssues(raw)
	if err != nil {
		return model.Item{}, err
	}
	var it model.Item
	if len(items) == 0 {
		// A single issue object rather than an issues array.
		m, err := coerce.Object(raw)
		if err != nil {
			return model.Item{}, err
		}
		it = issueItem(m)
	} else {
		it = items[0]
	}
	if it.NativeID == "" {
		it.NativeID = nativeID
		it.ID = model.ID("jira", nativeID)
		it.Source = "jira"
	}
	comments, err := s.Client.Call(ctx, s.Names.JiraComments, map[string]any{
		"cloudId":               s.Cloud,
		"issueIdOrKey":          nativeID,
		"maxResults":            50,
		"orderBy":               "created",
		"responseContentFormat": "markdown",
	})
	if err != nil {
		return it, nil
	}
	it.Thread = parseComments(comments)
	return s.withLink(it), nil
}

func (s *Source) withLink(it model.Item) model.Item {
	if it.NativeID == "" {
		return it
	}
	if strings.Contains(it.URL, "/jira/servicedesk/projects/") {
		return it
	}
	site := strings.TrimRight(strings.TrimSpace(s.Cfg.Site), "/")
	if site == "" {
		return it
	}
	project, _, ok := strings.Cut(it.NativeID, "-")
	if !ok || project == "" {
		return it
	}
	it.URL = site + "/jira/servicedesk/projects/" + project + "/issue/" + it.NativeID
	return it
}

func (s *Source) Reply(ctx context.Context, item model.Item, body string) error {
	_, err := s.Client.Call(ctx, s.Names.JiraComment, map[string]any{
		"cloudId":      s.Cloud,
		"issueIdOrKey": item.NativeID,
		"commentBody":  body,
	})
	return err
}

func (s *Source) SetStatus(ctx context.Context, item model.Item, status model.Status) error {
	name := s.Cfg.StatusNames[string(status)]
	if name == "" {
		return fmt.Errorf("no Jira status name configured for %s", status)
	}
	_, err := s.Client.Call(ctx, s.Names.JiraTransition, map[string]any{
		"cloudId":      s.Cloud,
		"issueIdOrKey": item.NativeID,
		"targetStatus": map[string]string{"name": name},
	})
	return err
}

func parseIssues(raw json.RawMessage) ([]model.Item, string, bool, error) {
	items, root, err := coerce.Items(raw, "issues", "data", "values", "results")
	if err != nil {
		return nil, "", false, err
	}
	if len(items) == 0 {
		for _, key := range []string{"data", "result", "results"} {
			nested := coerce.Map(root[key])
			if nested == nil {
				continue
			}
			if s, ok := nested["issues"].([]any); ok {
				items = s
				break
			}
			if s, ok := nested["values"].([]any); ok {
				items = s
				break
			}
		}
	}
	if items == nil {
		if _, ok := root["key"]; ok {
			return []model.Item{issueItem(root)}, "", true, nil
		}
		if fields := coerce.Map(root["fields"]); fields != nil && coerce.String(root["key"]) == "" {
			if coerce.String(root["issueKey"]) != "" || coerce.String(fields["summary"]) != "" {
				return []model.Item{issueItem(root)}, "", true, nil
			}
		}
	}
	out := make([]model.Item, 0, len(items))
	for _, e := range items {
		if m := coerce.Map(e); m != nil {
			out = append(out, issueItem(m))
		}
	}
	return out, coerce.String(root["nextPageToken"]), coerce.Bool(root["isLast"]), nil
}

func issueItem(m map[string]any) model.Item {
	fields := coerce.Map(m["fields"])
	if fields == nil {
		fields = m
	}
	key := coerce.String(m["key"])
	if key == "" {
		key = coerce.String(m["issueKey"])
	}
	status := coerce.Map(fields["status"])
	if status == nil {
		status = coerce.Map(m["status"])
	}
	cat := coerce.Map(status["statusCategory"])
	name, email := reporterOf(m)
	if name == "" {
		name = "unknown"
	}
	stName := coerce.String(status["name"])
	it := model.Item{
		ID:           model.ID("jira", key),
		Source:       "jira",
		NativeID:     key,
		Title:        firstString(fields, "summary"),
		Requester:    name,
		CreatedAt:    coerce.Time(fields["created"]),
		Status:       MapStatus(stName, coerce.String(cat["key"])),
		NativeStatus: stName,
		Body:         coerce.Text(fields["description"]),
		ReplyTo:      email,
		Subject:      firstString(fields, "summary"),
	}
	it.URL = jiraLink(m, key)
	return it
}

// jiraLink is the browse URL. A self link like
// https://host/rest/api/3/issue/1 becomes https://host/browse/KEY.
func jiraLink(m map[string]any, key string) string {
	for _, k := range []string{"url", "browseUrl"} {
		if u := strings.TrimSpace(coerce.String(m[k])); u != "" {
			return u
		}
	}
	self := coerce.String(m["self"])
	if self == "" {
		self = coerce.String(coerce.Map(m["fields"])["self"])
	}
	if key != "" && self != "" {
		if i := strings.Index(self, "/rest/"); i > 0 && strings.HasPrefix(self, "https://") && !strings.Contains(self[:i], "api.atlassian.com") {
			return strings.TrimRight(self[:i], "/") + "/browse/" + key
		}
	}
	return ""
}

const jiraFieldList = "summary,description,status,reporter,creator,assignee,created,priority,updated"

func reporterOf(issue map[string]any) (name, email string) {
	fields := coerce.Map(issue["fields"])
	rendered := coerce.Map(issue["renderedFields"])
	if rendered == nil && fields != nil {
		rendered = coerce.Map(fields["renderedFields"])
	}
	for _, src := range []map[string]any{fields, issue, rendered} {
		if src == nil {
			continue
		}
		for _, key := range []string{"reporter", "Reporter", "creator", "Creator"} {
			if n, e := person(src[key]); n != "" && !accountID(n) {
				return n, e
			}
		}
	}
	return "", ""
}

func accountID(s string) bool {
	if strings.ContainsAny(s, " @") {
		return false
	}
	return len(s) >= 20
}

func person(v any) (name, email string) {
	if list, ok := v.([]any); ok {
		for _, one := range list {
			if n, e := person(one); n != "" {
				return n, e
			}
		}
		return "", ""
	}
	if m := coerce.Map(v); m != nil {
		if nested := coerce.Map(m["user"]); nested != nil {
			if n, e := person(nested); n != "" {
				return n, e
			}
		}
		name = firstNonEmpty(
			coerce.String(m["displayName"]),
			coerce.String(m["DisplayName"]),
			coerce.String(m["publicName"]),
			coerce.String(m["name"]),
			coerce.String(m["display_name"]),
		)
		email = firstNonEmpty(coerce.String(m["emailAddress"]), coerce.String(m["email"]), coerce.String(m["EmailAddress"]))
		if name == "" {
			name = email
		}
		return name, email
	}
	return strings.TrimSpace(coerce.String(v)), ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstString(m map[string]any, key string) string {
	return strings.TrimSpace(coerce.String(m[key]))
}

func parseComments(raw json.RawMessage) []model.Note {
	items, _, err := coerce.Items(raw, "comments", "values")
	if err != nil {
		return nil
	}
	var out []model.Note
	for _, e := range items {
		m := coerce.Map(e)
		if m == nil {
			continue
		}
		author := coerce.Map(m["author"])
		name := coerce.String(author["displayName"])
		if name == "" {
			name = "unknown"
		}
		body := coerce.Text(m["body"])
		if body == "" {
			continue
		}
		out = append(out, model.Note{Author: name, At: coerce.Time(m["created"]), Body: body})
	}
	return out
}
