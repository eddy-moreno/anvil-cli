package fai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
)

// Call is one tools/call the mock observed.
type Call struct {
	Name string
	Args map[string]any
}

// Mock is an MCP streamable-HTTP server for tests.
type Mock struct {
	URL   string
	Token string
	Tools []Tool
	// PageSize paginates tools/list when greater than zero.
	PageSize int
	// SSE makes initialize respond with an event stream.
	SSE bool
	// EchoTokenInError puts the bearer token in a 400 body.
	EchoTokenInError bool
	// RejectSession answers the next N tools/call requests with HTTP 400 and
	// a body that names Mcp-Session-Id.
	RejectSession int
	Handle        func(name string, args map[string]any) (any, error)

	mu    sync.Mutex
	Calls []Call
	srv   *httptest.Server
	seen  []string
}

// NewMock starts a server that requires Authorization: Bearer token.
func NewMock(token string) *Mock {
	m := &Mock{Token: token}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	m.URL = m.srv.URL
	return m
}

// Close shuts the server down.
func (m *Mock) Close() { m.srv.Close() }

// SeenHeaders returns Authorization values observed, for tests that check the
// header was sent without printing it.
func (m *Mock) AuthOK() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := "Bearer " + m.Token
	if len(m.seen) == 0 {
		return false
	}
	for _, h := range m.seen {
		if h != want {
			return false
		}
	}
	return true
}

func (m *Mock) serve(w http.ResponseWriter, r *http.Request) {
	if m.EchoTokenInError {
		http.Error(w, r.Header.Get("Authorization"), http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	m.seen = append(m.seen, r.Header.Get("Authorization"))
	m.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+m.Token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var req struct {
		ID     any            `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	_ = json.Unmarshal(body, &req)
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "sess-test")
		payload := map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "mock", "version": "0"},
			},
		}
		if m.SSE {
			w.Header().Set("Content-Type", "text/event-stream")
			b, _ := json.Marshal(payload)
			_, _ = w.Write([]byte("event: message\ndata: " + string(b) + "\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "tools/list":
		tools := append([]Tool(nil), m.Tools...)
		cursor, _ := req.Params["cursor"].(string)
		next := ""
		if m.PageSize > 0 {
			start := 0
			if cursor != "" {
				for i, tool := range tools {
					if tool.Name == cursor {
						start = i + 1
						break
					}
				}
			}
			end := start + m.PageSize
			if end > len(tools) {
				end = len(tools)
			}
			if end < len(tools) && end > start {
				next = tools[end-1].Name
			}
			if start > len(tools) {
				start = len(tools)
			}
			tools = tools[start:end]
		}
		writeResult(w, req.ID, map[string]any{"tools": tools, "nextCursor": next})
	case "tools/call":
		m.mu.Lock()
		if m.RejectSession > 0 {
			m.RejectSession--
			m.mu.Unlock()
			http.Error(w, "unknown Mcp-Session-Id", http.StatusBadRequest)
			return
		}
		m.mu.Unlock()
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		m.mu.Lock()
		m.Calls = append(m.Calls, Call{Name: name, Args: args})
		handle := m.Handle
		m.mu.Unlock()
		if handle == nil {
			writeResult(w, req.ID, mcpText(`{}`))
			return
		}
		out, err := handle(name, args)
		if err != nil {
			writeResult(w, req.ID, map[string]any{
				"content": []any{map[string]any{"type": "text", "text": err.Error()}},
				"isError": true,
			})
			return
		}
		b, _ := json.Marshal(out)
		writeResult(w, req.ID, mcpText(string(b)))
	default:
		writeErr(w, req.ID, "unknown method")
	}
}

func mcpText(text string) map[string]any {
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}},
	}
}

func writeResult(w http.ResponseWriter, id any, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func writeErr(w http.ResponseWriter, id any, message string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": -32601, "message": message},
	})
}
