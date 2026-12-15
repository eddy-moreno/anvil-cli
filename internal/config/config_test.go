package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirUsesUserConfig(t *testing.T) {
	t.Setenv("ANVIL_CONFIG_DIR", "")
	os.Unsetenv("ANVIL_CONFIG_DIR")
	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(base, "anvil") {
		t.Fatalf("got %s", got)
	}
}

func TestLoadEnvAndFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ANVIL_CONFIG_DIR", dir)
	t.Setenv("ANVIL_FAI_URL", "http://127.0.0.1:9/mcp")
	body := []byte(`{"tools":{"gmail_list":"search_threads"},"jira":{"jql":"project = OPS"}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FAIBaseURL != "http://127.0.0.1:9/mcp" {
		t.Fatalf("url %s", cfg.FAIBaseURL)
	}
	if cfg.Tools.GmailList != "search_threads" {
		t.Fatalf("tool %s", cfg.Tools.GmailList)
	}
	if cfg.Tools.JiraSearch == "" {
		t.Fatal("default jira tool was cleared")
	}
	if cfg.Jira.JQL != "project = OPS" {
		t.Fatalf("jql %s", cfg.Jira.JQL)
	}
	if cfg.Jira.StatusNames["completed"] != "Done" {
		t.Fatalf("status names %+v", cfg.Jira.StatusNames)
	}
	if cfg.DraftWith != "cursor" {
		t.Fatalf("draft %s", cfg.DraftWith)
	}
	if _, err := os.ReadFile(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestDraftWith(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ANVIL_DRAFT", "fai")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DraftWith != "fai" {
		t.Fatalf("draft %s", cfg.DraftWith)
	}
	t.Setenv("ANVIL_DRAFT", "nope")
	if _, err := Load(dir); err == nil {
		t.Fatal("expected an error for an unknown draft_with")
	}
}

func TestBaseURLMustBeHTTPS(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"fai_base_url":"http://example.com/mcp"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected http to be rejected")
	}
	t.Setenv("ANVIL_FAI_URL", "https://other.example/mcp")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.URLWarning == "" || cfg.FAIBaseURL != "https://other.example/mcp" {
		t.Fatalf("%+v", cfg.URLWarning)
	}
}

func TestMissingFile(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FAIBaseURL != DefaultBaseURL {
		t.Fatal(cfg.FAIBaseURL)
	}
	if !strings.Contains(cfg.Jira.JQL, "reporter = currentUser()") {
		t.Fatal(cfg.Jira.JQL)
	}
	if !cfg.SourceOn("jira") || !cfg.SourceOn("gchat") {
		t.Fatal("defaults should enable every source")
	}
}
