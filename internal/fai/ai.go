package fai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// AgentChatDown reports the FoundryAI bug where agent_ask is routed to a
// server that does not run agent chats (502/503, or the sandbox pool refusal).
func AgentChatDown(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "docker_max_total_sandboxes") || strings.Contains(s, "refusing to spawn") || strings.Contains(s, "job_failed") {
		return true
	}
	if strings.Contains(s, "agent_ask") && (strings.Contains(s, "502") || strings.Contains(s, "503") || strings.Contains(s, "bad gateway")) {
		return true
	}
	return false
}

// Completer asks a FoundryAI agent tool for text. agent_ask is the default.
type Completer struct {
	Client    *Client
	Tool      string
	PromptArg string
	JobTool   string
	Slug      string
	TimeoutS  int
}

// Complete sends prompt and returns the agent's answer.
func (c Completer) Complete(ctx context.Context, prompt string) (string, error) {
	if c.Client == nil {
		return "", errors.New("AI client is not connected")
	}
	tool := c.Tool
	if tool == "" {
		tool = "agent_ask"
	}
	arg := c.PromptArg
	if arg == "" {
		arg = "prompt"
	}
	timeout := c.TimeoutS
	if timeout <= 0 {
		timeout = 120
	}
	args := map[string]any{arg: prompt}
	if tool == "agent_ask" {
		args["timeout_s"] = timeout
		if c.Slug != "" {
			args["slug"] = c.Slug
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout+30)*time.Second)
	defer cancel()
	raw, err := c.Client.Call(ctx, tool, args)
	if err != nil {
		return "", err
	}
	answer, job := answerOf(raw)
	if answer != "" {
		return answer, nil
	}
	jobTool := c.JobTool
	if jobTool == "" {
		jobTool = "agent_job_get"
	}
	if job == "" {
		return "", errors.New("AI tool returned no answer")
	}
	raw, err = c.Client.Call(ctx, jobTool, map[string]any{"job_id": job})
	if err != nil {
		return "", err
	}
	answer, _ = answerOf(raw)
	if answer == "" {
		return "", errors.New("agent job has no answer yet")
	}
	return answer, nil
}

func answerOf(raw json.RawMessage) (answer, job string) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s, ""
		}
		return strings.TrimSpace(string(raw)), ""
	}
	if a, _ := m["answer"].(string); strings.TrimSpace(a) != "" {
		return a, ""
	}
	if res, ok := m["result"].(map[string]any); ok {
		if a, _ := res["answer"].(string); strings.TrimSpace(a) != "" {
			return a, ""
		}
	}
	if id, _ := m["job_id"].(string); id != "" {
		return "", id
	}
	if t, _ := m["text"].(string); strings.TrimSpace(t) != "" && len(m) == 1 {
		return t, ""
	}
	return strings.TrimSpace(string(raw)), ""
}
