// Package coerce reads the loosely shaped JSON that FoundryAI tools return.
package coerce

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Object unmarshals a JSON object.
func Object(raw json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	err := json.Unmarshal(raw, &m)
	return m, err
}

// Items finds the first array under keys, or the raw value if it is itself an array.
func Items(raw json.RawMessage, keys ...string) ([]any, map[string]any, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return nil, map[string]any{}, nil
	}
	if raw[0] == '[' {
		var a []any
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, nil, err
		}
		return a, map[string]any{}, nil
	}
	m, err := Object(raw)
	if err != nil {
		return nil, nil, err
	}
	for _, k := range keys {
		if s, ok := m[k].([]any); ok {
			return s, m, nil
		}
	}
	return nil, m, nil
}

// Map converts v to a string map when it is one.
func Map(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// String renders a scalar as text. Objects and arrays are empty.
func String(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case json.Number:
		return t.String()
	default:
		return ""
	}
}

// Bool reads a JSON boolean.
func Bool(v any) bool {
	b, _ := v.(bool)
	return b
}

// Strings reads an array of strings.
func Strings(v any) []string {
	a, ok := v.([]any)
	if !ok {
		if s := String(v); s != "" {
			return []string{s}
		}
		return nil
	}
	out := make([]string, 0, len(a))
	for _, e := range a {
		if s := String(e); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Text flattens a string, an Atlassian document, or a list of those into text.
func Text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64, bool, json.Number:
		return String(t)
	case map[string]any:
		if c, ok := t["content"]; ok {
			body := Text(c)
			if s, ok := t["text"].(string); ok && s != "" && !strings.Contains(body, s) {
				if body == "" {
					return s
				}
				return s + "\n" + body
			}
			return strings.TrimSpace(body)
		}
		if s, ok := t["text"].(string); ok {
			return s
		}
		if s, ok := t["name"].(string); ok {
			return s
		}
		return ""
	case []any:
		var b strings.Builder
		for _, e := range t {
			s := strings.TrimSpace(Text(e))
			if s == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(s)
		}
		return b.String()
	default:
		return ""
	}
}

// Time parses the timestamps Jira, Asana, Gmail, and Chat send.
func Time(v any) time.Time {
	switch t := v.(type) {
	case float64:
		return epoch(int64(t))
	case json.Number:
		n, err := t.Int64()
		if err != nil {
			return time.Time{}
		}
		return epoch(n)
	}
	s := strings.TrimSpace(String(v))
	if s == "" {
		s = strings.TrimSpace(Text(v))
	}
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.000-0700",
		"2006-01-02T15:04:05.000Z0700",
		"2006-01-02T15:04:05-0700",
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed.UTC()
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return epoch(n)
	}
	return time.Time{}
}

func epoch(n int64) time.Time {
	if n > 1e12 {
		return time.UnixMilli(n).UTC()
	}
	if n > 1e9 {
		return time.Unix(n, 0).UTC()
	}
	return time.Time{}
}

// Email pulls an address out of "Name <a@b.c>" or returns s when it is already one.
func Email(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i:], '>'); j > 1 {
			return strings.TrimSpace(s[i+1 : i+j])
		}
	}
	if strings.Contains(s, "@") {
		return s
	}
	return ""
}

// DisplayName is the name portion of a mailbox header.
func DisplayName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '<'); i > 0 {
		return strings.Trim(strings.TrimSpace(s[:i]), `"`)
	}
	if strings.Contains(s, "@") {
		return s
	}
	return s
}
