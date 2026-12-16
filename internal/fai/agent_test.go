package fai

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestAgentChatDown(t *testing.T) {
	raw := errors.New(`fai: Error executing tool agent_ask: 502 Bad Gateway - {"code":"job_failed","message":"docker_max_total_sandboxes reached (20/20) - refusing to spawn chat sandbox"}`)
	if !AgentChatDown(raw) {
		t.Fatal("sandbox refusal")
	}
	if !AgentChatDown(errors.New("Error executing tool agent_ask: 503 Service Unavailable")) {
		t.Fatal("503")
	}
	if AgentChatDown(errors.New("jira is not connected")) {
		t.Fatal("unrelated error")
	}
	if AgentChatDown(nil) {
		t.Fatal("nil")
	}
	if !AgentChatDown(errors.New("fai: HTTP 500 from other_ai")) {
		t.Fatal("500")
	}
	if !AgentChatDown(context.DeadlineExceeded) {
		t.Fatal("deadline")
	}
	if !AgentChatDown(errors.New("agent job has no answer yet")) {
		t.Fatal("empty job")
	}
	if AgentChatDown(errors.New("HTTP 404")) {
		t.Fatal("404 is not an outage")
	}
}

func TestSandboxBusyRetries(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	n := 0
	mock.Handle = func(name string, args map[string]any) (any, error) {
		if name != "agent_ask" {
			return nil, errors.New(name)
		}
		n++
		if n < 3 {
			return nil, errors.New(`502 Bad Gateway - {"code":"job_failed","message":"docker_max_total_sandboxes reached (20/20) - refusing to spawn chat sandbox"}`)
		}
		return map[string]any{"answer": "VPN is enabled."}, nil
	}
	c, err := Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := (Completer{Client: c, SandboxWait: time.Millisecond, SandboxTries: 5, TimeoutS: 5}).Complete(context.Background(), "draft")
	if err != nil {
		t.Fatal(err)
	}
	if got != "VPN is enabled." || n != 3 {
		t.Fatalf("got %q calls %d", got, n)
	}
}

func TestSandboxBusyDoesNotRetryOtherFailures(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	n := 0
	mock.Handle = func(name string, args map[string]any) (any, error) {
		n++
		return nil, errors.New("502 job_failed: chat_disabled")
	}
	c, err := Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = (Completer{Client: c, SandboxWait: time.Millisecond, SandboxTries: 5, TimeoutS: 5}).Complete(context.Background(), "draft")
	if err == nil || n != 1 {
		t.Fatalf("err %v calls %d", err, n)
	}
	if SandboxBusy(err) {
		t.Fatal("unrelated 502 was treated as a full sandbox pool")
	}
}

func TestAnswerOfIgnoresRawJSON(t *testing.T) {
	answer, job := answerOf(json.RawMessage(`{"status":"pending","echo":1}`))
	if answer != "" || job != "" {
		t.Fatalf("answer %q job %q", answer, job)
	}
	answer, job = answerOf(json.RawMessage(`{"job_id":"job-9","status":"running"}`))
	if answer != "" || job != "job-9" {
		t.Fatalf("answer %q job %q", answer, job)
	}
	answer, _ = answerOf(json.RawMessage(`"plain reply"`))
	if answer != "plain reply" {
		t.Fatal(answer)
	}
}

func TestCompletePollsUntilAnswer(t *testing.T) {
	const token = "anvil-test-token"
	mock := NewMock(token)
	defer mock.Close()
	n := 0
	mock.Handle = func(name string, args map[string]any) (any, error) {
		switch name {
		case "other_ai":
			return map[string]any{"job_id": "job-2"}, nil
		case "agent_job_get":
			n++
			if n == 1 {
				return map[string]any{"status": "running"}, nil
			}
			return map[string]any{"answer": "done"}, nil
		default:
			return nil, errors.New(name)
		}
	}
	c, err := Dial(context.Background(), mock.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.http.Timeout <= 0 {
		t.Fatal("http client has no timeout")
	}
	got, err := (Completer{Client: c, Tool: "other_ai", PollWait: time.Millisecond, Polls: 3}).Complete(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if got != "done" || n < 2 {
		t.Fatalf("got %q polls %d", got, n)
	}
}
