package connect

import (
	"errors"
	"strings"
	"testing"
)

func TestFormatAtlassian(t *testing.T) {
	err := errors.New("fai: You are not connected to 'atlassian'. Open https://foundryai.groupondev.com/settings/connections?source=36a79b3c-230f-43d8-8ea3-dbd75af25a0a, choose \"Connect with atlassian\" to sign in with your own account, then try again.")
	got := Format("jira", err)
	if !strings.Contains(got, "Jira is not connected") {
		t.Fatal(got)
	}
	const url = "https://foundryai.groupondev.com/settings/connections?source=36a79b3c-230f-43d8-8ea3-dbd75af25a0a"
	if !strings.Contains(got, url) {
		t.Fatal(got)
	}
	if strings.Contains(got, "...") {
		t.Fatal("url was truncated")
	}
}
