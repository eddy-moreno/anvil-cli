// Package fai is the FoundryAI MCP client and the single place tool names live.
package fai

import "strings"

// Names are the FoundryAI tool names anvil calls. Override any of them in
// config.json under "tools" when a name changes. Empty fields keep the default.
type Names struct {
	WhoAmI         string `json:"whoami,omitempty"`
	ToolDocs       string `json:"tool_docs,omitempty"`
	JiraSearch     string `json:"jira_search,omitempty"`
	JiraGet        string `json:"jira_get,omitempty"`
	JiraComments   string `json:"jira_comments,omitempty"`
	JiraComment    string `json:"jira_comment,omitempty"`
	JiraTransition string `json:"jira_transition,omitempty"`
	JiraEdit       string `json:"jira_edit,omitempty"`
	AsanaMyTasks   string `json:"asana_my_tasks,omitempty"`
	AsanaGet       string `json:"asana_get,omitempty"`
	AsanaStories   string `json:"asana_stories,omitempty"`
	AsanaSearch    string `json:"asana_search,omitempty"`
	AsanaUpdate    string `json:"asana_update,omitempty"`
	AsanaComment   string `json:"asana_comment,omitempty"`
	GmailList      string `json:"gmail_list,omitempty"`
	GmailGet       string `json:"gmail_get,omitempty"`
	GmailLabel     string `json:"gmail_label,omitempty"`
	GmailLabels    string `json:"gmail_labels,omitempty"`
	GmailSend      string `json:"gmail_send,omitempty"`
	GChatSearch    string `json:"gchat_search,omitempty"`
	GChatSend      string `json:"gchat_send,omitempty"`
	GChatList      string `json:"gchat_list,omitempty"`
	AI             string `json:"ai,omitempty"`
	AIJob          string `json:"ai_job,omitempty"`
}

// DefaultNames are the tool names seen on Eddy's FoundryAI account.
// Gmail list defaults to list_messages, as Eddy named it. search_messages is
// the Chat search. If tools/list shows those names belong to the other
// product, set gmail_list and gchat_list in config.
func DefaultNames() Names {
	return Names{
		WhoAmI:         "whoami",
		ToolDocs:       "tool_docs",
		JiraSearch:     "searchJiraIssuesUsingJql",
		JiraGet:        "getJiraIssue",
		JiraComments:   "listJiraIssueComments",
		JiraComment:    "addOrEditJiraIssueComment",
		JiraTransition: "transitionJiraIssue",
		JiraEdit:       "editJiraIssue",
		AsanaMyTasks:   "get_my_tasks",
		AsanaGet:       "get_task",
		AsanaStories:   "get_task_stories",
		AsanaSearch:    "search_tasks",
		AsanaUpdate:    "update_tasks",
		AsanaComment:   "add_comment",
		GmailList:      "search_threads",
		GmailGet:       "get_message",
		GmailLabel:     "label_message",
		GmailLabels:    "update_message_labels",
		GmailSend:      "gmail_send_message",
		GChatSearch:    "search_messages",
		GChatSend:      "send_message",
		AI:             "agent_ask",
		AIJob:          "agent_job_get",
	}
}

// Overlay copies non-empty fields from over onto n.
func (n Names) Overlay(over Names) Names {
	set := func(dst *string, v string) {
		if strings.TrimSpace(v) != "" {
			*dst = v
		}
	}
	set(&n.WhoAmI, over.WhoAmI)
	set(&n.ToolDocs, over.ToolDocs)
	set(&n.JiraSearch, over.JiraSearch)
	set(&n.JiraGet, over.JiraGet)
	set(&n.JiraComments, over.JiraComments)
	set(&n.JiraComment, over.JiraComment)
	set(&n.JiraTransition, over.JiraTransition)
	set(&n.JiraEdit, over.JiraEdit)
	set(&n.AsanaMyTasks, over.AsanaMyTasks)
	set(&n.AsanaGet, over.AsanaGet)
	set(&n.AsanaStories, over.AsanaStories)
	set(&n.AsanaSearch, over.AsanaSearch)
	set(&n.AsanaUpdate, over.AsanaUpdate)
	set(&n.AsanaComment, over.AsanaComment)
	set(&n.GmailList, over.GmailList)
	set(&n.GmailGet, over.GmailGet)
	set(&n.GmailLabel, over.GmailLabel)
	set(&n.GmailLabels, over.GmailLabels)
	set(&n.GmailSend, over.GmailSend)
	set(&n.GChatSearch, over.GChatSearch)
	set(&n.GChatSend, over.GChatSend)
	set(&n.GChatList, over.GChatList)
	set(&n.AI, over.AI)
	set(&n.AIJob, over.AIJob)
	return n
}

// Expected is the tool names doctor should look for. GChatList is included
// only when it has been configured.
func (n Names) Expected() []string {
	all := []string{
		n.WhoAmI, n.ToolDocs,
		n.JiraSearch, n.JiraGet, n.JiraComments, n.JiraComment, n.JiraTransition, n.JiraEdit,
		n.AsanaMyTasks, n.AsanaGet, n.AsanaStories, n.AsanaSearch, n.AsanaUpdate, n.AsanaComment,
		n.GmailList, n.GmailGet, n.GmailLabel, n.GmailLabels, n.GmailSend,
		n.GChatSearch, n.GChatSend, n.GChatList,
		n.AI, n.AIJob,
	}
	var out []string
	seen := map[string]bool{}
	for _, name := range all {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
