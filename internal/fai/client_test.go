package fai

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHandshakeListAndCall(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	mock.PageSize = 1
	mock.Tools = []Tool{{Name: "whoami"}, {Name: "agent_ask"}}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		if name != "whoami" {
			return nil, errors.New("unexpected " + name)
		}
		return map[string]any{
			"name":       "Eddy Esequiel Moreno",
			"email":      "emoreno@groupon.com",
			"credential": "stack_pat",
			"instance":   map[string]any{"web_url": "https://foundryai.groupondev.com"},
		}, nil
	}
	var log bytes.Buffer
	c := newClient(mock.URL, token, "2025-03-26")
	c.logf = func(format string, args ...any) {
		log.WriteString(format)
	}
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Protocol() != "2025-03-26" {
		t.Fatal(c.Protocol())
	}
	tools, err := c.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 2 || tools[0].Name != "whoami" || tools[1].Name != "agent_ask" {
		t.Fatalf("%+v", tools)
	}
	id, err := c.WhoAmI(ctx, "whoami")
	if err != nil {
		t.Fatal(err)
	}
	if id.Credential != "stack_pat" || id.Email != "emoreno@groupon.com" {
		t.Fatalf("%+v", id)
	}
	if !mock.AuthOK() {
		t.Fatal("authorization header was not the bearer token")
	}
	if strings.Contains(log.String(), token) {
		t.Fatal("log contains the token")
	}
}

func TestSSEInitialize(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	mock.SSE = true
	mock.Tools = []Tool{{Name: "whoami"}}
	c, err := Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Protocol() != "2025-03-26" {
		t.Fatal(c.Protocol())
	}
}

func TestErrorScrubsToken(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	mock.EchoTokenInError = true
	_, err := Dial(context.Background(), mock.URL, token, "")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error leaked the token: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error %s", err.Error())
	}
}

func TestAgentAskAndJob(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	mock.Tools = []Tool{{Name: "agent_ask"}, {Name: "agent_job_get"}}
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "agent_ask":
			if args["prompt"] == "" {
				t.Errorf("missing prompt")
			}
			return map[string]any{"job_id": "job-1"}, nil
		case "agent_job_get":
			if args["job_id"] != "job-1" {
				t.Errorf("job id %v", args["job_id"])
			}
			return map[string]any{"status": "completed", "result": map[string]any{"answer": "P2 access"}}, nil
		default:
			return nil, errors.New(name)
		}
	}
	c, err := Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := (Completer{Client: c, TimeoutS: 5}).Complete(context.Background(), "triage this")
	if err != nil {
		t.Fatal(err)
	}
	if got != "P2 access" {
		t.Fatal(got)
	}
}
