package fai

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

var http5xx = regexp.MustCompile(`\b5\d\d\b`)

// AgentChatDown reports that the configured AI tool cannot answer right now:
// any HTTP 5xx, a timeout, a sandbox refusal, or a job that still has no answer.
func AgentChatDown(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "timeout") || strings.Contains(s, "deadline") || strings.Contains(s, "client.timeout") {
		return true
	}
	if strings.Contains(s, "agent job has no answer yet") {
		return true
	}
	if strings.Contains(s, "docker_max_total_sandboxes") || strings.Contains(s, "refusing to spawn") || strings.Contains(s, "job_failed") {
		return true
	}
	if strings.Contains(s, "bad gateway") || strings.Contains(s, "service unavailable") || strings.Contains(s, "gateway timeout") || strings.Contains(s, "internal server error") {
		return true
	}
	return http5xx.MatchString(s)
}

// Completer asks a FoundryAI agent tool for text. agent_ask is the default.
type Completer struct {
	Client    *Client
	Tool      string
	PromptArg string
	JobTool   string
	Slug      string
	TimeoutS  int
	// PollWait is the first pause between agent_job_get calls. Zero means 300ms.
	PollWait time.Duration
	// Polls is how many times to read the job. Zero means 4.
	Polls int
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
	wait := c.PollWait
	if wait <= 0 {
		wait = 300 * time.Millisecond
	}
	attempts := c.Polls
	if attempts <= 0 {
		attempts = 4
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return "", ctx.Err()
			case <-timer.C:
			}
			if wait < 2*time.Second {
				wait *= 2
			}
		}
		raw, err = c.Client.Call(ctx, jobTool, map[string]any{"job_id": job})
		if err != nil {
			lastErr = err
			if AgentChatDown(err) {
				return "", err
			}
			continue
		}
		answer, _ = answerOf(raw)
		if answer != "" {
			return answer, nil
		}
		lastErr = errors.New("agent job has no answer yet")
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("agent job has no answer yet")
}

func answerOf(raw json.RawMessage) (answer, job string) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			s = strings.TrimSpace(s)
			if s != "" && !strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "[") {
				return s, ""
			}
		}
		return "", ""
	}
	if a, _ := m["answer"].(string); strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a), ""
	}
	if res, ok := m["result"].(map[string]any); ok {
		if a, _ := res["answer"].(string); strings.TrimSpace(a) != "" {
			return strings.TrimSpace(a), ""
		}
	}
	if id, _ := m["job_id"].(string); id != "" {
		return "", id
	}
	if t, _ := m["text"].(string); strings.TrimSpace(t) != "" && len(m) == 1 {
		return strings.TrimSpace(t), ""
	}
	return "", ""
}
