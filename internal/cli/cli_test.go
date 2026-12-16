package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eddy-moreno/anvil-cli/internal/app"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/secrets"
)

func TestListSolveDoctorAndAuth(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	mock.Tools = []fai.Tool{{Name: "whoami"}, {Name: "searchJiraIssuesUsingJql"}, {Name: "getJiraIssue"}, {Name: "listJiraIssueComments"}, {Name: "addOrEditJiraIssueComment"}, {Name: "agent_ask"}, {Name: "get_my_tasks"}, {Name: "list_messages"}, {Name: "search_messages"}}
	issue := map[string]any{
		"key": "OPS-1",
		"fields": map[string]any{
			"summary": "VPN access", "description": "Please enable VPN",
			"status":   map[string]any{"name": "Waiting for support"},
			"reporter": map[string]any{"displayName": "Ada Lovelace", "emailAddress": "ada@groupon.com"},
			"created":  "2026-12-01T15:04:05.000+0000",
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "whoami":
			return map[string]any{"name": "Eddy Esequiel Moreno", "email": "emoreno@groupon.com", "credential": "stack_pat"}, nil
		case "searchJiraIssuesUsingJql":
			return map[string]any{"issues": []any{issue}, "isLast": true}, nil
		case "getJiraIssue":
			return issue, nil
		case "listJiraIssueComments":
			return map[string]any{"comments": []any{}}, nil
		case "agent_ask":
			if _, ok := args["prompt"]; !ok {
				t.Errorf("agent_ask args %#v", args)
			}
			return map[string]any{"answer": "VPN is enabled."}, nil
		case "addOrEditJiraIssueComment":
			return map[string]any{"ok": true}, nil
		default:
			return map[string]any{"data": []any{}, "messages": []any{}}, nil
		}
	}

	dir := t.TempDir()
	t.Setenv("ANVIL_CONFIG_DIR", dir)
	t.Setenv("ANVIL_FAI_URL", mock.URL)
	t.Setenv("ANVIL_DRAFT", "fai")
	t.Setenv(secrets.EnvVar, token)
	ring := &secrets.Mem{}

	var out, errb bytes.Buffer
	err := Execute([]string{"list"}, Options{Out: &out, Err: &errb, Ring: ring})
	if err != nil {
		t.Fatal(err, errb.String())
	}
	for _, col := range []string{"id", "source", "title", "requester", "age", "priority", "category", "status", "jira:OPS-1", "VPN access", "Ada Lovelace"} {
		if !strings.Contains(out.String(), col) {
			t.Errorf("list missing %q\n%s", col, out.String())
		}
	}
	if strings.Contains(out.String(), token) || strings.Contains(errb.String(), token) {
		t.Fatal("token leaked in list output")
	}

	out.Reset()
	err = Execute([]string{"solve", "jira:OPS-1", "--dry-run"}, Options{Out: &out, Err: &errb, Ring: ring})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "VPN is enabled.") {
		t.Fatalf("dry-run draft:\n%s", out.String())
	}
	if commented(mock) {
		t.Fatal("dry-run sent a comment")
	}

	out.Reset()
	err = Execute([]string{"solve", "jira:OPS-1"}, Options{
		Out: &out, Err: &errb, Ring: ring,
		In: strings.NewReader("n\n"),
		Editor: func(path string) error {
			return osWrite(path, "Edited reply")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if commented(mock) {
		t.Fatal("declined solve sent a comment")
	}

	out.Reset()
	err = Execute([]string{"solve", "jira:OPS-1"}, Options{
		Out: &out, Err: &errb, Ring: ring,
		In:     strings.NewReader("y\n"),
		Editor: func(path string) error { return osWrite(path, "Edited reply") },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !commented(mock) {
		t.Fatal("confirmed solve did not comment")
	}
	bodyAt := strings.LastIndex(out.String(), "Edited reply")
	askAt := strings.LastIndex(out.String(), "Send this reply?")
	if bodyAt < 0 || askAt < bodyAt {
		t.Fatalf("reply was not printed before confirm:\n%s", out.String())
	}

	out.Reset()
	err = Execute([]string{"doctor"}, Options{Out: &out, Err: &errb, Ring: ring})
	if err != nil {
		t.Fatal(err, out.String())
	}
	if !strings.Contains(out.String(), "stack_pat") || !strings.Contains(out.String(), "present") {
		t.Fatalf("doctor:\n%s", out.String())
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("doctor printed the token")
	}

	out.Reset()
	err = Execute([]string{"auth", "login"}, Options{
		Out: &out, Err: &errb, Ring: ring,
		Password: func() (string, error) { return token, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("login printed the token")
	}
	t.Setenv(secrets.EnvVar, "")
	got, src, err := secrets.Resolve(ring)
	if err != nil || src != "credential store" || got != token {
		t.Fatalf("resolve %q %s %v", got, src, err)
	}

	opened := false
	err = Execute(nil, Options{
		Out: &out, Err: &errb, Ring: ring,
		RunTUI: func(a *app.App) error {
			opened = true
			if a.Config.FAIBaseURL != mock.URL {
				t.Errorf("url %s", a.Config.FAIBaseURL)
			}
			return nil
		},
	})
	if err != nil || !opened {
		t.Fatal(err, opened)
	}
}

func TestSolveWillNotSendUnseenText(t *testing.T) {
	const token = "anvil-test-token"
	mock := fai.NewMock(token)
	defer mock.Close()
	issue := map[string]any{
		"key": "OPS-1",
		"fields": map[string]any{
			"summary": "VPN access", "description": "Please enable VPN",
			"status":   map[string]any{"name": "To Do"},
			"reporter": map[string]any{"displayName": "Ada Lovelace"},
			"created":  "2026-12-01T15:04:05.000+0000",
		},
	}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "whoami":
			return map[string]any{"name": "Eddy", "credential": "user_pat"}, nil
		case "searchJiraIssuesUsingJql":
			return map[string]any{"issues": []any{issue}, "isLast": true}, nil
		case "getJiraIssue":
			return issue, nil
		case "listJiraIssueComments":
			return map[string]any{"comments": []any{}}, nil
		case "agent_ask":
			return map[string]any{"answer": "VPN is enabled."}, nil
		case "addOrEditJiraIssueComment":
			return map[string]any{"ok": true}, nil
		default:
			return map[string]any{}, nil
		}
	}
	dir := t.TempDir()
	t.Setenv("ANVIL_CONFIG_DIR", dir)
	t.Setenv("ANVIL_FAI_URL", mock.URL)
	t.Setenv("ANVIL_DRAFT", "fai")
	t.Setenv(secrets.EnvVar, token)
	ring := &secrets.Mem{}
	var out, errb bytes.Buffer
	err := Execute([]string{"solve", "jira:OPS-1", "--yes"}, Options{
		Out: &out, Err: &errb, Ring: ring, In: strings.NewReader(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	if commented(mock) || !strings.Contains(out.String(), "Not sent") || !strings.Contains(out.String(), "VPN is enabled.") {
		t.Fatalf("unseen send\n%s", out.String())
	}
	body := filepathJoin(t, "reply.txt", "Hello from the file.\n")
	out.Reset()
	err = Execute([]string{"solve", "jira:OPS-1", "--yes", "--body-file", body}, Options{
		Out: &out, Err: &errb, Ring: ring, In: strings.NewReader(""),
	})
	if err != nil {
		t.Fatal(err, out.String())
	}
	if !commented(mock) {
		t.Fatal("body file was not sent")
	}
	if !strings.Contains(out.String(), "Hello from the file.") {
		t.Fatalf("file text missing\n%s", out.String())
	}
	if isTerminal(strings.NewReader("y\n")) {
		t.Fatal("a pipe must not count as a terminal")
	}
}

func filepathJoin(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func commented(m *fai.Mock) bool {
	for _, call := range m.Calls {
		if call.Name == "addOrEditJiraIssueComment" {
			return true
		}
	}
	return false
}

func osWrite(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o600)
}
