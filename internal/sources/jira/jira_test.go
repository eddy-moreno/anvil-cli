package jira

import (
	"context"
	"strings"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestJiraBrowseLink(t *testing.T) {
	fromSelf := issueItem(map[string]any{
		"key":  "OPS-3",
		"self": "https://jira.example.net/rest/api/3/issue/100",
		"fields": map[string]any{
			"summary": "VPN",
			"status":  map[string]any{"name": "To Do"},
		},
	})
	if fromSelf.URL != "https://jira.example.net/browse/OPS-3" {
		t.Fatal(fromSelf.URL)
	}
	src := New(nil, fai.DefaultNames(), config.DefaultCloudID, config.Default().Jira)
	linked := src.withLink(model.Item{Source: "jira", NativeID: "IT-18123", URL: "https://groupon.atlassian.net/browse/IT-18123"})
	const want = "https://groupondev.atlassian.net/jira/servicedesk/projects/IT/issue/IT-18123"
	if linked.URL != want {
		t.Fatal(linked.URL)
	}
}

func TestIssueWho(t *testing.T) {
	named := issueItem(map[string]any{
		"key": "OPS-1",
		"fields": map[string]any{
			"summary":  "VPN",
			"reporter": map[string]any{"name": "Ada Lovelace"},
			"status":   map[string]any{"name": "To Do"},
		},
	})
	if named.Requester != "Ada Lovelace" {
		t.Fatal(named.Requester)
	}
	reported := issueItem(map[string]any{
		"key": "OPS-2",
		"fields": map[string]any{
			"summary":  "Badge",
			"reporter": map[string]any{"displayName": "Ada Lovelace", "emailAddress": "ada@groupon.com"},
			"assignee": map[string]any{"displayName": "Eddy Moreno", "emailAddress": "emoreno@groupon.com"},
			"status":   map[string]any{"name": "To Do"},
		},
	})
	if reported.Requester != "Ada Lovelace" || reported.ReplyTo != "ada@groupon.com" {
		t.Fatalf("reporter %s %s", reported.Requester, reported.ReplyTo)
	}
	pascal := issueItem(map[string]any{
		"key": "OPS-3",
		"renderedFields": map[string]any{
			"reporter": map[string]any{"DisplayName": "Grace Hopper"},
		},
		"fields": map[string]any{
			"summary":  "Badge",
			"reporter": map[string]any{"accountId": "5b10ac8d82e05b22cc7d4ef5"},
			"status":   map[string]any{"name": "To Do"},
		},
	})
	if pascal.Requester != "Grace Hopper" {
		t.Fatal(pascal.Requester)
	}
}

func TestMapStatus(t *testing.T) {
	if MapStatus("Waiting for support", "indeterminate") != model.StatusPending {
		t.Fatal("pending")
	}
	if MapStatus("Reopened", "") != model.StatusNeedsRevision {
		t.Fatal("revision")
	}
	if MapStatus("In Progress", "done") != model.StatusCompleted {
		t.Fatal("category done")
	}
	if MapStatus("Done", "") != model.StatusCompleted {
		t.Fatal("done")
	}
}

func TestListGetReplyTransition(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Tools = []fai.Tool{{Name: "searchJiraIssuesUsingJql"}, {Name: "getJiraIssue"}, {Name: "listJiraIssueComments"}, {Name: "addOrEditJiraIssueComment"}, {Name: "transitionJiraIssue"}}
	issue := map[string]any{
		"key": "OPS-1",
		"fields": map[string]any{
			"summary":     "VPN access for a new hire",
			"description": "Please enable VPN for Ada.",
			"status":      map[string]any{"name": "Waiting for support", "statusCategory": map[string]any{"key": "indeterminate"}},
			"reporter":    map[string]any{"displayName": "Ada Lovelace", "emailAddress": "ada@groupon.com"},
			"created":     "2026-12-01T15:04:05.000+0000",
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "searchJiraIssuesUsingJql":
			if args["cloudId"] != config.DefaultCloudID || args["jql"] == "" {
				t.Errorf("search args %#v", args)
			}
			return map[string]any{"issues": []any{issue}, "isLast": true}, nil
		case "getJiraIssue":
			return issue, nil
		case "listJiraIssueComments":
			return map[string]any{"comments": []any{
				map[string]any{
					"author":  map[string]any{"displayName": "Ada Lovelace"},
					"body":    "Any update?",
					"created": "2026-12-02T10:00:00.000+0000",
				},
			}}, nil
		case "addOrEditJiraIssueComment", "transitionJiraIssue":
			return map[string]any{"ok": true}, nil
		default:
			t.Errorf("unexpected %s", name)
			return nil, nil
		}
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.DefaultCloudID, config.Default().Jira)
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "jira:OPS-1" || items[0].Requester != "Ada Lovelace" || items[0].Status != model.StatusPending {
		t.Fatalf("%+v", items)
	}
	got, err := src.Get(context.Background(), "OPS-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Thread) != 1 || got.Thread[0].Body != "Any update?" {
		t.Fatalf("%+v", got.Thread)
	}
	if err := src.Reply(context.Background(), got, "VPN is enabled."); err != nil {
		t.Fatal(err)
	}
	if err := src.SetStatus(context.Background(), got, model.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	var sawComment, sawTransition bool
	for _, call := range calls(mock) {
		if call.Name == "addOrEditJiraIssueComment" && call.Args["commentBody"] == "VPN is enabled." {
			sawComment = true
		}
		if call.Name == "transitionJiraIssue" {
			ts, _ := call.Args["targetStatus"].(map[string]any)
			if ts["name"] == "Done" {
				sawTransition = true
			}
		}
	}
	if !sawComment || !sawTransition {
		t.Fatalf("comment %v transition %v", sawComment, sawTransition)
	}
}

func TestListUsesFallbackAndNestedIssues(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	issue := map[string]any{
		"key": "OPS-9",
		"fields": map[string]any{
			"summary":  "Badge",
			"status":   map[string]any{"name": "To Do"},
			"reporter": map[string]any{"displayName": "Ada Lovelace"},
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		if name != "searchJiraIssuesUsingJql" {
			return map[string]any{}, nil
		}
		jql, _ := args["jql"].(string)
		if strings.Contains(jql, "statusCategory") {
			return nil, context.DeadlineExceeded
		}
		return map[string]any{"data": map[string]any{"issues": []any{issue}}}, nil
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.DefaultCloudID, config.Default().Jira)
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "jira:OPS-9" {
		t.Fatalf("%+v", items)
	}
}

func TestGetKeepsIssueWhenCommentsFail(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	issue := map[string]any{
		"key": "OPS-2",
		"fields": map[string]any{
			"summary": "Laptop",
			"status":  map[string]any{"name": "To Do"},
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "getJiraIssue":
			return issue, nil
		case "listJiraIssueComments":
			return nil, context.DeadlineExceeded
		default:
			return nil, nil
		}
	}
	client, err := fai.Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	src := New(client, fai.DefaultNames(), config.DefaultCloudID, config.Default().Jira)
	got, err := src.Get(context.Background(), "OPS-2")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Laptop" || len(got.Thread) != 0 {
		t.Fatalf("%+v", got)
	}
}

func calls(m *fai.Mock) []fai.Call {
	// Calls is guarded; tests run on one goroutine after requests finish.
	return append([]fai.Call(nil), m.Calls...)
}
