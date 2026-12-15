package fai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/build"
	"github.com/eddy-moreno/anvil-cli/internal/redact"
)

// Tool is one entry from tools/list.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Identity is the useful part of whoami.
type Identity struct {
	Name       string
	Email      string
	Credential string
	WebURL     string
}

// Client speaks MCP streamable HTTP: initialize, notifications/initialized,
// tools/list, and tools/call. The token is sent as a bearer header and is
// scrubbed from every error.
type Client struct {
	baseURL  string
	token    string
	protocol string
	want     string
	http     *http.Client
	logf     func(string, ...any)

	mu        sync.Mutex
	sessionID string
	nextID    int
	ready     bool
}

func newClient(baseURL, token, protocol string) *Client {
	if protocol == "" {
		protocol = "2025-03-26"
	}
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		token:    token,
		want:     protocol,
		protocol: protocol,
		http:     &http.Client{Timeout: 3 * time.Minute},
	}
}

// ConnectDeadline is the limit for initialize and tools/list when the caller
// did not set one.
const ConnectDeadline = 20 * time.Second

func bound(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// Dial connects and performs the MCP initialize handshake.
func Dial(ctx context.Context, baseURL, token, protocol string) (*Client, error) {
	ctx, cancel := bound(ctx, ConnectDeadline)
	defer cancel()
	c := newClient(baseURL, token, protocol)
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

// Connect runs initialize and the initialized notification.
func (c *Client) Connect(ctx context.Context) error {
	raw, err := c.rpc(ctx, "initialize", map[string]any{
		"protocolVersion": c.want,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "anvil", "version": build.Version},
	}, false)
	if err != nil {
		return err
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(raw, &init)
	if init.ProtocolVersion != "" {
		c.mu.Lock()
		c.protocol = init.ProtocolVersion
		c.mu.Unlock()
	}
	if _, err := c.rpc(ctx, "notifications/initialized", map[string]any{}, true); err != nil {
		return err
	}
	c.mu.Lock()
	c.ready = true
	c.mu.Unlock()
	return nil
}

// Protocol is the negotiated protocol version.
func (c *Client) Protocol() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.protocol
}

// Call invokes tools/call and returns the tool payload as JSON.
func (c *Client) Call(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	if args == nil {
		args = map[string]any{}
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
	}
	raw, err := c.rpc(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	}, false)
	if err != nil {
		return nil, err
	}
	return unwrap(raw)
}

// ListTools returns every tool, following nextCursor.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	ctx, cancel := bound(ctx, ConnectDeadline)
	defer cancel()
	var all []Tool
	cursor := ""
	for page := 0; page < 50; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.rpc(ctx, "tools/list", params, false)
		if err != nil {
			return nil, err
		}
		var body struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("fai: tools/list: %s", c.scrub(err.Error()))
		}
		all = append(all, body.Tools...)
		if body.NextCursor == "" || body.NextCursor == cursor {
			break
		}
		cursor = body.NextCursor
	}
	return all, nil
}

// WhoAmI calls the configured whoami tool.
func (c *Client) WhoAmI(ctx context.Context, tool string) (Identity, error) {
	if tool == "" {
		tool = "whoami"
	}
	raw, err := c.Call(ctx, tool, map[string]any{})
	if err != nil {
		return Identity{}, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return Identity{}, fmt.Errorf("fai: whoami: %s", c.scrub(err.Error()))
	}
	id := Identity{
		Name:       str(m["name"]),
		Email:      str(m["email"]),
		Credential: credentialOf(m["credential"]),
	}
	if inst, ok := m["instance"].(map[string]any); ok {
		id.WebURL = str(inst["web_url"])
	}
	return id, nil
}

func credentialOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		for _, k := range []string{"type", "kind", "name"} {
			if s := str(t[k]); s != "" {
				return s
			}
		}
	}
	return ""
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func (c *Client) rpc(ctx context.Context, method string, params any, notify bool) (json.RawMessage, error) {
	c.mu.Lock()
	var id int
	if !notify {
		c.nextID++
		id = c.nextID
	}
	session := c.sessionID
	proto := c.protocol
	c.mu.Unlock()

	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		req["params"] = params
	}
	if !notify {
		req["id"] = id
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if c.logf != nil {
		c.logf("rpc %s", method)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(err.Error()))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	httpReq.Header.Set("User-Agent", "anvil/"+build.Version)
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	if session != "" {
		httpReq.Header.Set("Mcp-Session-Id", session)
	}
	if proto != "" && method != "initialize" {
		httpReq.Header.Set("MCP-Protocol-Version", proto)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(err.Error()))
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(err.Error()))
	}
	if resp.StatusCode == http.StatusAccepted && len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	if resp.StatusCode >= 400 {
		snippet := c.scrub(string(raw))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		if snippet == "" {
			return nil, fmt.Errorf("fai: HTTP %d from %s", resp.StatusCode, c.baseURL)
		}
		return nil, fmt.Errorf("fai: HTTP %d: %s", resp.StatusCode, snippet)
	}
	if notify {
		return nil, nil
	}
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "text/event-stream") {
		return c.sseResult(raw, id)
	}
	return c.jsonResult(raw, id)
}

func (c *Client) jsonResult(raw []byte, id int) (json.RawMessage, error) {
	msg, err := decodeRPC(raw)
	if err != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(err.Error()))
	}
	if msg.Error != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(msg.Error.Message))
	}
	if !matchID(msg.ID, id) {
		return nil, fmt.Errorf("fai: response id mismatch")
	}
	return msg.Result, nil
}

func (c *Client) sseResult(raw []byte, id int) (json.RawMessage, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	var data strings.Builder
	flush := func() (json.RawMessage, bool, error) {
		if data.Len() == 0 {
			return nil, false, nil
		}
		msg, err := decodeRPC([]byte(data.String()))
		data.Reset()
		if err != nil {
			return nil, false, err
		}
		if !matchID(msg.ID, id) {
			return nil, false, nil
		}
		if msg.Error != nil {
			return nil, true, fmt.Errorf("fai: %s", c.scrub(msg.Error.Message))
		}
		return msg.Result, true, nil
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if res, ok, err := flush(); ok || err != nil {
				return res, err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			payload := strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(payload)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("fai: %s", c.scrub(err.Error()))
	}
	if res, ok, err := flush(); ok || err != nil {
		return res, err
	}
	return nil, fmt.Errorf("fai: empty event stream")
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeRPC(raw []byte) (rpcMessage, error) {
	var msg rpcMessage
	err := json.Unmarshal(raw, &msg)
	return msg, err
}

func matchID(raw json.RawMessage, id int) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var n int
	if json.Unmarshal(raw, &n) == nil && n == id {
		return true
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil && int(f) == id {
		return true
	}
	return false
}

func unwrap(raw json.RawMessage) (json.RawMessage, error) {
	var env struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	if json.Unmarshal(raw, &env) == nil && (len(env.Content) > 0 || len(env.Structured) > 0 || env.IsError) {
		if env.IsError {
			var b strings.Builder
			for _, c := range env.Content {
				if c.Text != "" {
					if b.Len() > 0 {
						b.WriteByte('\n')
					}
					b.WriteString(c.Text)
				}
			}
			if b.Len() == 0 {
				b.WriteString("tool error")
			}
			return nil, fmt.Errorf("fai: %s", b.String())
		}
		if len(env.Structured) > 0 && string(env.Structured) != "null" {
			return env.Structured, nil
		}
		var b strings.Builder
		for _, c := range env.Content {
			if c.Type == "text" || c.Type == "" {
				b.WriteString(c.Text)
			}
		}
		return jsonFromText(b.String()), nil
	}
	return raw, nil
}

func jsonFromText(text string) json.RawMessage {
	trim := strings.TrimSpace(text)
	if trim == "" {
		return json.RawMessage(`{"text":""}`)
	}
	if json.Valid([]byte(trim)) {
		return json.RawMessage(trim)
	}
	b, _ := json.Marshal(map[string]string{"text": text})
	return b
}

func (c *Client) scrub(s string) string {
	return redact.Secret(c.token, s)
}
