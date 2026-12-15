package fai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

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
