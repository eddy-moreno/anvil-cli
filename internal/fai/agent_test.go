package fai

import (
	"errors"
	"testing"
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
}
