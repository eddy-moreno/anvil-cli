# anvil

`anvil` is the inbox for Eddy Moreno, IT Operations at Groupon. It pulls requests from Jira, Asana, Gmail, and Google Chat into one place, suggests a priority and a category, and drafts a reply.

Reads, writes, and priority suggestions go through FoundryAI (FAI) at <https://foundryai.groupondev.com>. anvil does not call Jira, Asana, or Google itself. Reply drafts go through the Cursor CLI on this computer, because FoundryAI's agent sandbox pool is often full. The reply is still edited and confirmed here before anything is sent.

Running `anvil` with no arguments opens a session and stays there. `anvil menu` does the same thing. The subcommands (`list`, `triage`, `show`, `solve`, `status`, `doctor`, `auth`) are shortcuts for scripts.

## The home screen

The anvil is the one Eddy supplied. It is drawn with Braille patterns only (no emoji, no box-drawing). The labels around it are plain ASCII, so the menu is still readable when a font has no Braille glyphs. Windows Terminal and conhost on Windows 10 or later, with Consolas or Cascadia Mono, show the picture. The whole screen stays inside 80 columns.

```
⠀⠀⠀⠀⠀⠀⠀⢰⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⣶⡄⠀⠀⠀⠀⠀
⠀⠹⣿⣿⣿⣿⡇⢸⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⡇⢠⣄⡀⠀⠀
⠀⠀⠙⢿⣿⣿⡇⢸⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⡇⢸⣿⣿⡶⠀
⠀⠀⠀⠀⠉⠛⠇⢸⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⡇⠸⠟⠋⠀⠀
⠀⠀⠀⠀⠀⠀⠀⠸⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠿⠇⠀⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⢠⣶⣶⣶⣶⣶⣶⣶⣶⡀⠀⠀⠀⠀⠀⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⢀⣾⣿⣿⣿⣿⣿⣿⣿⣿⣷⡀⠀⠀⠀⠀⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⠀⠀⠀⣠⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣄⠀⠀⠀⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⣀⣀⣈⣉⣉⣉⣉⣉⣉⣉⣉⣉⣉⣉⣉⣉⣉⣁⣀⣀⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⡿⠀⠀⠀⠀
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀
```

Around that picture:

| Key | Action |
| --- | --- |
| 1 | Request list. Scroll with the arrow keys. |
| 2 | Triage untriaged requests. |
| 3 | Open the list, then a request. |
| 4 | Pick a request and draft a reply. |
| 5 | Pick a request and change its status. |
| d | Check the FoundryAI connection. |
| a | Save a personal access token. |
| ? | Help. |
| q | Quit. esc goes back one screen. |

In the list, `/` cycles source, status, priority, and category. `t` triages the selected request, `s` drafts a reply, `u` changes status. A reply is sent only after `y`. Status is saved only after `y`, and the source is updated only after a second `y`. `n` or esc leaves it unchanged.

`$EDITOR` opens the draft. On Windows, when `EDITOR` is unset, that is notepad.

`--dry-run` on the session, or on any subcommand, does not write, send, or transition anything.

## Install on Windows (PowerShell 5.1)

If PowerShell says `go` is not recognized, Go is not installed or this window was opened before the installer updated PATH. Install it, then close PowerShell and open a new window:

```powershell
winget install --id GoLang.Go -e
```

In the new window, `go version` should print a version. If `winget` is not available, install the Windows MSI from https://go.dev/dl/ and open a new PowerShell window after it finishes. Go's installer adds `C:\Program Files\Go\bin` to PATH only for new windows.

Then:

```powershell
go install github.com/eddy-moreno/anvil-cli/cmd/anvil@latest
anvil auth login
anvil doctor
```

`anvil auth login` asks for a FoundryAI personal access token and does not echo it. The token is stored in Windows Credential Manager as the generic credential `anvil:fai-token`. It is not printed and it is not written into the config folder.

`anvil doctor` calls FAI `whoami` and `tools/list`. A personal access token reports credential `user_pat` or `stack_pat`. It also checks that the Cursor CLI is on PATH, which is what drafts the reply.

Install the Cursor CLI, then sign it in, in a window where `agent` is recognized:

```powershell
irm 'https://cursor.com/install?win32=true' | iex
agent login
```

The install command is the one on <https://cursor.com/docs/cli/overview>. Close PowerShell and open a new window if `agent` is not recognized. `ANVIL_CURSOR` can point at the `agent` or `cursor-agent` program if it is not on PATH.

`go install` above uses the default branch. To build this checkout:

```powershell
git clone https://github.com/eddy-moreno/anvil-cli.git
cd anvil-cli
go build -o anvil.exe .\cmd\anvil
.\anvil.exe auth login
.\anvil.exe doctor
.\anvil.exe
```

PowerShell 5.1 has no `&&`. Run each line on its own.

For one PowerShell session, the environment variable is used even when a token is already saved:

```powershell
$env:ANVIL_FAI_TOKEN = "paste-once"
anvil doctor
```

Prefer `anvil auth login`. When `ANVIL_FAI_TOKEN` is set, that value is the one anvil uses for the process. Remove a stored token with `anvil auth logout`, or delete `anvil:fai-token` in Credential Manager. `anvil auth login --dry-run` and `anvil auth logout --dry-run` do not change the credential store.

## macOS and Linux

```sh
go install github.com/eddy-moreno/anvil-cli/cmd/anvil@latest
anvil auth login
anvil doctor
```

Or `go build -o anvil ./cmd/anvil`. The token goes in the macOS Keychain or the Linux Secret Service (same service `anvil`, account `fai-token`). `ANVIL_FAI_TOKEN` overrides the saved token for that process. `$EDITOR` falls back to `vi`.

## Config

Settings live in the user config directory from `os.UserConfigDir`, in a folder named `anvil`:

| OS | Path |
| --- | --- |
| Windows | `%AppData%\anvil\config.json` |
| Linux | `$XDG_CONFIG_HOME/anvil` or `~/.config/anvil` |
| macOS | `~/Library/Application Support/anvil` |

`state.json` in that folder stores triage results and status overrides. It has no secrets. `ANVIL_CONFIG_DIR` overrides the directory. `ANVIL_FAI_URL` overrides the endpoint. The URL has to be `https`. A host other than `foundryai.groupondev.com` prints a warning. `http://127.0.0.1` is accepted only for a local mock.

```json
{
  "fai_base_url": "https://foundryai.groupondev.com/api/mcp/http",
  "fai_protocol": "2025-03-26",
  "atlassian_cloud_id": "d22269b5-12fa-4277-9276-734d96c6467d",
  "ai_tool": "agent_ask",
  "ai_prompt_arg": "prompt",
  "jira": {
    "jql": "assignee = currentUser() AND resolution = Unresolved ORDER BY updated DESC",
    "status_names": {
      "pending": "To Do",
      "needs-revision": "Needs Revision",
      "completed": "Done"
    }
  },
  "tools": {
    "gmail_list": "list_messages",
    "gchat_search": "search_messages"
  }
}
```

Tool names are only in that mapping (and the defaults in `internal/fai/names.go`). When FAI renames a tool, change `tools` and leave the rest of anvil alone.

## Commands

```powershell
anvil
anvil list --source jira --status pending --priority P2 --category access
anvil triage --dry-run
anvil triage --yes
anvil show jira:OPS-1
anvil solve jira:OPS-1
anvil solve gmail:18abc --dry-run
anvil status asana:9001 completed
anvil doctor
```

`anvil solve` prints the full reply, then asks `Send this reply? [y/N]`. Enter means no. From a pipe, including Git Bash mintty, anvil does not send an unseen draft. A script sends with `--body-file reply.txt --yes`. `anvil status` saves the local status, then asks before it touches the source. `--yes` is the explicit confirmation for a script. A saved status stops overriding the source once that source's status changes.

Statuses are only `pending`, `needs-revision`, and `completed`. A local override wins over the source. Jira maps Done, Closed, Resolved, and status category `done` to completed, and reopened, needs revision, or waiting-for-customer style names to needs-revision. Asana maps `changes_requested` to needs-revision and a completed task to completed. Gmail maps INBOX or UNREAD to pending. Google Chat has no status; the local value is the one anvil keeps.

The list is ordered with pending first, then P1 through P4, then oldest first.

## What was checked, and what is assumed

This environment can reach FAI's documentation and `whoami` (credential `stack_pat`, web URL `https://foundryai.groupondev.com`). It cannot exercise Eddy's Jira, Asana, Gmail, or Chat tools from the VM, so `go test` uses a mock MCP server. Confirm the live names with `anvil doctor`.

**Endpoint.** FoundryAI's "Connecting your AI tools" page gives the streamable HTTP URL `https://foundryai.groupondev.com/api/mcp/http`. That is the default. The older SSE URL is `https://foundryai.groupondev.com/api/mcp/sse`; anvil speaks streamable HTTP (JSON-RPC `initialize`, `notifications/initialized`, `tools/list`, `tools/call`), including JSON and `text/event-stream` responses and the `Mcp-Session-Id` header. Override it with `ANVIL_FAI_URL` or `fai_base_url`.

**Auth.** `Authorization: Bearer` plus the personal access token. `whoami` returns `credential` as `user_pat` for a user token or `stack_pat` for a stack token. Both are accepted.

**Jira and Asana arguments.** These match the current Atlassian and Asana MCP tools of the same names, which is how they show up through FAI:

- `searchJiraIssuesUsingJql`: `cloudId`, `jql`, `maxResults`, `fields`, `nextPageToken`, `responseContentFormat`
- `getJiraIssue`: `cloudId`, `issueIdOrKey`, `fields`, `responseContentFormat`
- `listJiraIssueComments`: `cloudId`, `issueIdOrKey`, `maxResults`, `orderBy`, `responseContentFormat`
- `addOrEditJiraIssueComment`: `cloudId`, `issueIdOrKey`, `commentBody`
- `transitionJiraIssue`: `cloudId`, `issueIdOrKey`, `targetStatus` as `{"name":"Done"}` (names are configurable)
- `get_my_tasks`: `completed_since` (`now` means incomplete), `limit`, `offset`, `opt_fields`
- `get_task`: `task_id`, `include_comments`, `comment_limit`, `opt_fields`
- `get_task_stories`: `task_id`, `resource_subtype` `comment_added`
- `update_tasks`: `tasks` as `[{"task":"<gid>","completed":true}]`
- `add_comment`: `task_id`, `text`

`editJiraIssue` and `search_tasks` are checked by doctor and are not required for the default flow. Asana has no ordinary "needs revision" state, so that status is stored locally and the task is left incomplete. The default Jira status names (`To Do`, `Needs Revision`, `Done`) have to match the workflow; change `jira.status_names` if they do not.

**Connectors.** Jira is an Atlassian sign-in inside FoundryAI. If it is not connected, the list shows the full Settings link (`/settings/connections?source=...`). Choose Connect, sign in, then press `r`. Asana's `get_my_tasks` works with the account that is already signed in. Gmail lists with `search_threads` and sends with `gmail_send_message` (`to` is a list of addresses, `replyThreadId` threads the reply). Google Chat lists with `search_messages` (`searchParameters`, empty for recent messages) and sends with `send_message` (`conversationId`, `messageText`). `list_messages` is Chat and needs a `conversationId`, so it is not the inbox.

**Gmail fields.** `search_threads` takes `query`, `pageSize`, and `view`. `get_message` takes `messageId` and `messageFormat`. `update_message_labels` takes `messageId` plus `addLabelIds` or `removeLabelIds` (`INBOX` and `UNREAD` are the system ids). `label_message` is checked by doctor and is not called. Chat has no remote status.

**Replies.** `anvil solve` sends the task text to the Cursor CLI and asks for the reply. The command is `agent --print --output-format text --trust`, run in a temporary directory so it does not read or edit a project. The task is in the prompt. anvil removes `ANVIL_FAI_TOKEN` from that process. Nothing is sent until the `y/N` confirmation, and the send still goes through FoundryAI. If the CLI is missing, not logged in, or asks for the task again, anvil leaves a greeting you can finish by hand.

Set `draft_with` to `fai`, or `ANVIL_DRAFT=fai`, to draft with FoundryAI `agent_ask` instead. That call uses `prompt`, `timeout_s`, and an empty slug (the default agent). If it comes back with `job_id` and no `answer`, anvil polls `agent_job_get`. The server keeps at most 20 chat sandboxes, shared by everyone. A finished run still holds its sandbox for about a minute, and a call is refused when all 20 are busy. anvil retries that `docker_max_total_sandboxes` error five times, waiting 10, 20, 40, then 80 seconds. Other failures are not retried. Priority suggestions in the app are local and do not call `agent_ask`.

**Priority.** Triage still asks FoundryAI. When that call fails, pick the priority and category by hand.

## Development

```powershell
go test ./...
go vet ./...
go build -o anvil.exe .\cmd\anvil
```

On macOS or Linux, `make ci` runs vet, test, and build. GitHub Actions runs build, vet, and test on `ubuntu-latest` and `windows-latest`.
