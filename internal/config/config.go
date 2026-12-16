// Package config loads anvil's settings from the user config directory.
// The directory is os.UserConfigDir()/anvil, which is %AppData%\anvil on Windows.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/fai"
)

// DefaultBaseURL is the streamable HTTP MCP endpoint documented by FoundryAI.
const DefaultBaseURL = "https://foundryai.groupondev.com/api/mcp/http"

// DefaultCloudID is the Atlassian cloud id on Eddy's account.
const DefaultCloudID = "d22269b5-12fa-4277-9276-734d96c6467d"

// DefaultProtocol is the MCP protocol version anvil offers during initialize.
const DefaultProtocol = "2025-03-26"

// Config is the on-disk configuration. It never contains a token.
type Config struct {
	FAIBaseURL  string `json:"fai_base_url"`
	Protocol    string `json:"fai_protocol"`
	CloudID     string `json:"atlassian_cloud_id"`
	AITool      string `json:"ai_tool"`
	AIPromptArg string `json:"ai_prompt_arg"`
	AITimeoutS  int    `json:"ai_timeout_s"`
	AISlug      string `json:"ai_slug"`
	// DraftWith is "cursor" (the Cursor CLI writes the reply) or "fai"
	// (FoundryAI agent_ask). Empty means cursor.
	DraftWith string    `json:"draft_with,omitempty"`
	Jira      Jira      `json:"jira"`
	Asana     Asana     `json:"asana"`
	Gmail     Gmail     `json:"gmail"`
	GChat     GChat     `json:"gchat"`
	Tools     fai.Names `json:"tools"`
	Sources   []string  `json:"sources,omitempty"`
	// URLWarning is set when the host is not FoundryAI's. It is not saved.
	URLWarning string `json:"-"`
}

// Jira holds the search anvil runs and the status names used when transitioning.
type Jira struct {
	JQL         string            `json:"jql"`
	MaxResults  int               `json:"max_results"`
	StatusNames map[string]string `json:"status_names"`
	// Site is the Jira web host. Ticket links are
	// Site/jira/servicedesk/projects/PROJECT/issue/KEY.
	Site string `json:"site"`
}

// Asana holds the get_my_tasks query.
type Asana struct {
	CompletedSince string `json:"completed_since"`
	Limit          int    `json:"limit"`
}

// Gmail holds the list query. Argument names are documented in the README.
type Gmail struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
}

// GChat holds the search used until a dedicated list tool is confirmed.
type GChat struct {
	Query    string `json:"query"`
	PageSize int    `json:"page_size"`
}

// Dir is the config directory: ANVIL_CONFIG_DIR, otherwise UserConfigDir()/anvil.
func Dir() (string, error) {
	if d := strings.TrimSpace(os.Getenv("ANVIL_CONFIG_DIR")); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "anvil"), nil
}

// Default is the configuration used when no file is present.
func Default() Config {
	return Config{
		FAIBaseURL:  DefaultBaseURL,
		Protocol:    DefaultProtocol,
		CloudID:     DefaultCloudID,
		AITool:      "agent_ask",
		AIPromptArg: "prompt",
		AITimeoutS:  120,
		DraftWith:   "cursor",
		Tools:       fai.DefaultNames(),
		Jira: Jira{
			JQL:        `(assignee = currentUser() OR reporter = currentUser()) AND statusCategory != Done ORDER BY updated DESC`,
			MaxResults: 50,
			StatusNames: map[string]string{
				"pending":        "To Do",
				"needs-revision": "Needs Revision",
				"completed":      "Done",
			},
			Site: "https://groupondev.atlassian.net",
		},
		Asana: Asana{CompletedSince: "now", Limit: 50},
		Gmail: Gmail{Query: "in:inbox newer_than:90d", MaxResults: 20},
		GChat: GChat{PageSize: 25},
	}
}

// Load reads dir/config.json when it exists. ANVIL_FAI_URL overrides the base URL.
// An empty dir uses Dir().
func Load(dir string) (Config, error) {
	cfg := Default()
	if dir == "" {
		var err error
		dir, err = Dir()
		if err != nil {
			return cfg, err
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	if err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return cfg, err
		}
	}
	if u := strings.TrimSpace(os.Getenv("ANVIL_FAI_URL")); u != "" {
		cfg.FAIBaseURL = u
	}
	if cfg.FAIBaseURL == "" {
		cfg.FAIBaseURL = DefaultBaseURL
	}
	if cfg.Protocol == "" {
		cfg.Protocol = DefaultProtocol
	}
	if cfg.CloudID == "" {
		cfg.CloudID = DefaultCloudID
	}
	if cfg.AITool == "" {
		cfg.AITool = "agent_ask"
	}
	if cfg.AIPromptArg == "" {
		cfg.AIPromptArg = "prompt"
	}
	if cfg.AITimeoutS <= 0 {
		cfg.AITimeoutS = 120
	}
	if v := strings.TrimSpace(os.Getenv("ANVIL_DRAFT")); v != "" {
		cfg.DraftWith = v
	}
	switch strings.ToLower(strings.TrimSpace(cfg.DraftWith)) {
	case "", "cursor":
		cfg.DraftWith = "cursor"
	case "fai":
		cfg.DraftWith = "fai"
	default:
		return cfg, fmt.Errorf("draft_with must be cursor or fai")
	}
	cfg.Tools = fai.DefaultNames().Overlay(cfg.Tools)
	if err := checkBaseURL(&cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func checkBaseURL(cfg *Config) error {
	u, err := url.Parse(strings.TrimSpace(cfg.FAIBaseURL))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("fai_base_url must be an https URL")
	}
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !loopback {
		return fmt.Errorf("fai_base_url must be https")
	}
	if host != "foundryai.groupondev.com" {
		cfg.URLWarning = fmt.Sprintf("warning: fai_base_url host is %s, expected foundryai.groupondev.com", host)
	}
	return nil
}

// SourceOn reports whether name is enabled. An empty list enables every source.
func (c Config) SourceOn(name string) bool {
	if len(c.Sources) == 0 {
		return true
	}
	for _, s := range c.Sources {
		if strings.EqualFold(strings.TrimSpace(s), name) {
			return true
		}
	}
	return false
}

// Limit clamps a positive page size.
func Limit(n, fallback, max int) int {
	if n <= 0 {
		n = fallback
	}
	if n > max {
		return max
	}
	return n
}
