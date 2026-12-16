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
	if SandboxBusy(err) || strings.Contains(s, "refusing to spawn") || strings.Contains(s, "job_failed") {
		return true
	}
	if strings.Contains(s, "bad gateway") || strings.Contains(s, "service unavailable") || strings.Contains(s, "gateway timeout") || strings.Contains(s, "internal server error") {
		return true
	}
	return http5xx.MatchString(s)
}

// SandboxBusy is the FoundryAI pool cap. The server keeps at most 20 chat
// sandboxes. A finished run still occupies one for about a minute, and a call
// is refused when every slot is running or none of the paused ones can be
// freed. That 502 is intermittent: the same call a few seconds later can work.
// Retry only this error. Other failures are not the pool.
func SandboxBusy(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "docker_max_total_sandboxes")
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
	// SandboxWait is the first pause when the sandbox pool is full.
	// Zero means 10 seconds, then 20, 40, and 80.
	SandboxWait time.Duration
	// SandboxTries is how many times to call agent_ask. Zero means 5.
	SandboxTries int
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
	tries := c.SandboxTries
	if tries <= 0 {
		tries = 5
	}
	wait := c.SandboxWait
	if wait <= 0 {
		wait = 10 * time.Second
	}
	// The pauses are 10+20+40+80 seconds. The deadline has to cover them
	// plus one agent run.
	budget := time.Duration(timeout)*time.Second + 160*time.Second
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var last error
	for attempt := 0; attempt < tries; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return "", ctx.Err()
			case <-timer.C:
			}
			wait *= 2
		}
		text, err := c.once(ctx, tool, arg, timeout, prompt)
		if err == nil {
			return text, nil
		}
		last = err
		if !SandboxBusy(err) {
			return "", err
		}
	}
	if last == nil {
		last = errors.New("AI tool returned no answer")
	}
	return "", last
}

func (c Completer) once(ctx context.Context, tool, arg string, timeout int, prompt string) (string, error) {
	args := map[string]any{arg: prompt}
	if tool == "agent_ask" {
		args["timeout_s"] = timeout
		if c.Slug != "" {
			args["slug"] = c.Slug
		}
	}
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
