// Package app wires FoundryAI, the source adapters, and the local store.
package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/connect"
	"github.com/eddy-moreno/anvil-cli/internal/cursor"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/redact"
	"github.com/eddy-moreno/anvil-cli/internal/secrets"
	"github.com/eddy-moreno/anvil-cli/internal/sources"
	"github.com/eddy-moreno/anvil-cli/internal/sources/asana"
	"github.com/eddy-moreno/anvil-cli/internal/sources/gchat"
	"github.com/eddy-moreno/anvil-cli/internal/sources/gmail"
	"github.com/eddy-moreno/anvil-cli/internal/sources/jira"
	"github.com/eddy-moreno/anvil-cli/internal/store"
	"github.com/eddy-moreno/anvil-cli/internal/triage"
)

// App is the operations inbox. Writes are refused while DryRun is set.
type App struct {
	Config    config.Config
	Store     *store.Store
	Ring      secrets.Ring
	In        io.Reader
	Out       io.Writer
	Err       io.Writer
	Editor    func(path string) error
	Now       func() time.Time
	DryRun    bool
	AssumeYes bool

	// CursorRun drafts one reply. Tests set it. Nil runs the Cursor CLI.
	CursorRun func(ctx context.Context, prompt string) (string, error)

	fc          *fai.Client
	tokenSource string
	aiDown      bool
	aiDownAt    time.Time
	selfName    string
	selfEmail   string
	selfOK      bool
	mu          sync.Mutex
}

// aiDownFor is how long a failed agent chat stays skipped before anvil tries again.
const aiDownFor = 3 * time.Minute

func markPeople(it *model.Item, name, email string) {
	it.Mine = model.FromMe(*it, name, email)
	for i := range it.Thread {
		it.Thread[i].Mine = model.FromAuthor(it.Thread[i].Author, name, email)
	}
}

func (a *App) identity(ctx context.Context, c *fai.Client) (string, string) {
	a.mu.Lock()
	if a.selfOK {
		name, email := a.selfName, a.selfEmail
		a.mu.Unlock()
		return name, email
	}
	a.mu.Unlock()
	if c == nil {
		return "", ""
	}
	id, err := c.WhoAmI(ctx, a.Config.Tools.WhoAmI)
	if err != nil || (strings.TrimSpace(id.Name) == "" && strings.TrimSpace(id.Email) == "") {
		return "", ""
	}
	a.mu.Lock()
	a.selfName, a.selfEmail, a.selfOK = id.Name, id.Email, true
	name, email := a.selfName, a.selfEmail
	a.mu.Unlock()
	return name, email
}

func (a *App) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *App) in() io.Reader {
	if a.In != nil {
		return a.In
	}
	return os.Stdin
}

func (a *App) out() io.Writer {
	if a.Out != nil {
		return a.Out
	}
	return os.Stdout
}

func (a *App) errw() io.Writer {
	if a.Err != nil {
		return a.Err
	}
	return os.Stderr
}

func (a *App) ring() secrets.Ring {
	if a.Ring != nil {
		return a.Ring
	}
	return secrets.OS{}
}

func (a *App) client(ctx context.Context) (*fai.Client, string, error) {
	a.mu.Lock()
	if a.fc != nil {
		c, src := a.fc, a.tokenSource
		a.mu.Unlock()
		return c, src, nil
	}
	a.mu.Unlock()
	tok, src, err := secrets.Resolve(a.ring())
	if err != nil {
		return nil, "", err
	}
	c, err := fai.Dial(ctx, a.Config.FAIBaseURL, tok, a.Config.Protocol)
	if err != nil {
		return nil, src, fmt.Errorf("%s", redact.Secret(tok, err.Error()))
	}
	a.mu.Lock()
	if a.fc == nil {
		a.fc = c
		a.tokenSource = src
	} else {
		c = a.fc
		src = a.tokenSource
	}
	a.mu.Unlock()
	return c, src, nil
}

// sessionRejected is an MCP session FoundryAI no longer accepts.
func sessionRejected(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	if strings.Contains(s, "HTTP 404") {
		return true
	}
	return strings.Contains(s, "HTTP 400") && strings.Contains(strings.ToLower(s), "mcp-session-id")
}

// invoke runs fn and, once, dials again when FoundryAI rejects the session.
func (a *App) invoke(ctx context.Context, fn func(*fai.Client) error) error {
	c, _, err := a.client(ctx)
	if err != nil {
		return err
	}
	err = fn(c)
	if !sessionRejected(err) {
		return err
	}
	a.mu.Lock()
	a.fc = nil
	a.mu.Unlock()
	c, _, err = a.client(ctx)
	if err != nil {
		return err
	}
	return fn(c)
}

func (a *App) agentDown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.aiDown {
		return false
	}
	if !a.aiDownAt.IsZero() && a.now().Sub(a.aiDownAt) >= aiDownFor {
		a.aiDown = false
		return false
	}
	return true
}

func (a *App) markAIDown() {
	a.mu.Lock()
	a.aiDown = true
	a.aiDownAt = a.now()
	a.mu.Unlock()
}

func (a *App) adapters(c *fai.Client) []sources.Source {
	var out []sources.Source
	n := a.Config.Tools
	if a.Config.SourceOn("jira") {
		out = append(out, jira.New(c, n, a.Config.CloudID, a.Config.Jira))
	}
	if a.Config.SourceOn("asana") {
		out = append(out, asana.New(c, n, a.Config.Asana))
	}
	if a.Config.SourceOn("gmail") {
		out = append(out, gmail.New(c, n, a.Config.Gmail))
	}
	if a.Config.SourceOn("gchat") {
		out = append(out, gchat.New(c, n, a.Config.GChat))
	}
	return out
}

func (a *App) adapter(c *fai.Client, name string) (sources.Source, error) {
	for _, s := range a.adapters(c) {
		if s.Name() == name {
			return s, nil
		}
	}
	return nil, fmt.Errorf("source %s is disabled", name)
}

// List loads every enabled source, applies local overlays, and filters.
// A source that fails is reported in warnings. The error is set only when
// every source failed or the token is missing.
func (a *App) List(ctx context.Context, f model.Filter) ([]model.Item, []string, error) {
	var items []model.Item
	var warns []string
	err := a.invoke(ctx, func(c *fai.Client) error {
		items = nil
		warns = nil
		srcs := a.adapters(c)
		type one struct {
			items []model.Item
			warn  string
			fatal error
		}
		out := make([]one, len(srcs))
		var wg sync.WaitGroup
		for i, s := range srcs {
			wg.Add(1)
			go func(i int, s sources.Source) {
				defer wg.Done()
				got, err := s.List(ctx)
				if err != nil {
					if sessionRejected(err) {
						out[i].fatal = err
						return
					}
					out[i].warn = connect.Format(s.Name(), err)
					return
				}
				out[i].items = got
			}(i, s)
		}
		wg.Wait()
		ok := 0
		for _, part := range out {
			if part.fatal != nil {
				return part.fatal
			}
			if part.warn != "" {
				warns = append(warns, part.warn)
				continue
			}
			ok++
			for _, it := range part.items {
				it.SourceStatus = it.Status
				a.Store.Apply(&it)
				if f.Match(it) {
					items = append(items, it)
				}
			}
		}
		if ok == 0 && len(warns) > 0 {
			return errors.New(strings.Join(warns, "; "))
		}
		name, email := a.identity(ctx, c)
		for i := range items {
			markPeople(&items[i], name, email)
		}
		return nil
	})
	model.Sort(items)
	return items, warns, err
}

// Get loads one item and applies the local overlay.
func (a *App) Get(ctx context.Context, id string) (model.Item, error) {
	source, native, err := model.SplitID(id)
	if err != nil {
		return model.Item{}, err
	}
	var it model.Item
	err = a.invoke(ctx, func(c *fai.Client) error {
		s, err := a.adapter(c, source)
		if err != nil {
			return err
		}
		got, err := s.Get(ctx, native)
		if err != nil {
			return err
		}
		it = got
		name, email := a.identity(ctx, c)
		markPeople(&it, name, email)
		return nil
	})
	if err != nil {
		return model.Item{}, err
	}
	it.SourceStatus = it.Status
	a.Store.Apply(&it)
	return it, nil
}

// Suggest asks FoundryAI for a priority and category.
// When agent chat is down, it returns ErrAgentChat and does not call again.
func (a *App) Suggest(ctx context.Context, it model.Item) (model.Suggestion, error) {
	if a.agentDown() {
		return model.Suggestion{}, model.ErrAgentChat
	}
	var sug model.Suggestion
	err := a.invoke(ctx, func(c *fai.Client) error {
		var err error
		sug, err = triage.Suggest(ctx, a.completer(c), it)
		return err
	})
	if fai.AgentChatDown(err) {
		a.markAIDown()
		return model.Suggestion{}, model.ErrAgentChat
	}
	return sug, err
}

// Draft writes a reply. The default asks the Cursor CLI and does not call
// FoundryAI. draft_with "fai" uses agent_ask instead. A failure still
// returns a starter the user can edit.
func (a *App) Draft(ctx context.Context, it model.Item) (string, error) {
	if model.LastCommentIsMine(it) {
		return "", model.ErrNothingNew
	}
	if a.usesCursor() {
		return a.draftCursor(ctx, it)
	}
	if a.agentDown() {
		return triage.Holding(it), model.ErrAgentChat
	}
	var text string
	err := a.invoke(ctx, func(c *fai.Client) error {
		var err error
		text, err = triage.Draft(ctx, a.completer(c), it)
		return err
	})
	if fai.AgentChatDown(err) {
		a.markAIDown()
		return triage.Holding(it), model.ErrAgentChat
	}
	return text, err
}

func (a *App) usesCursor() bool {
	return !strings.EqualFold(strings.TrimSpace(a.Config.DraftWith), "fai")
}

func (a *App) draftCursor(ctx context.Context, it model.Item) (string, error) {
	complete := a.CursorRun
	if complete == nil {
		complete = cursor.Run
	}
	text, err := triage.Draft(ctx, completerFunc(complete), it)
	if err != nil {
		if errors.Is(err, model.ErrCursor) {
			return triage.Holding(it), err
		}
		return triage.Holding(it), fmt.Errorf("%w: %s", model.ErrCursor, err.Error())
	}
	if strings.TrimSpace(text) == "" {
		return triage.Holding(it), fmt.Errorf("%w: Cursor returned an empty reply", model.ErrCursor)
	}
	return text, nil
}

type completerFunc func(context.Context, string) (string, error)

func (f completerFunc) Complete(ctx context.Context, prompt string) (string, error) {
	return f(ctx, prompt)
}

func (a *App) completer(c *fai.Client) fai.Completer {
	return fai.Completer{
		Client:    c,
		Tool:      a.Config.AITool,
		PromptArg: a.Config.AIPromptArg,
		JobTool:   a.Config.Tools.AIJob,
		Slug:      a.Config.AISlug,
		TimeoutS:  a.Config.AITimeoutS,
	}
}

// SaveTriage stores an accepted suggestion. Dry-run stores nothing.
func (a *App) SaveTriage(ctx context.Context, id string, sug model.Suggestion) error {
	if a.DryRun {
		return model.ErrDryRun
	}
	sug = model.NormalizeSuggestion(sug)
	if err := model.ValidateSuggestion(sug); err != nil {
		return err
	}
	return a.Store.SaveTriage(id, sug, a.now())
}

// Send posts a reply through FoundryAI after the caller has confirmed.
func (a *App) Send(ctx context.Context, it model.Item, body string) error {
	if a.DryRun {
		return model.ErrDryRun
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("reply is empty")
	}
	if triage.IsStarter(it, body) {
		return errors.New("reply is still the placeholder greeting")
	}
	return a.invoke(ctx, func(c *fai.Client) error {
		s, err := a.adapter(c, it.Source)
		if err != nil {
			return err
		}
		return s.Reply(ctx, it, body)
	})
}

// SetStatus stores the local status and, when remote is set, updates the source.
func (a *App) SetStatus(ctx context.Context, it model.Item, st model.Status, remote bool) error {
	if a.DryRun {
		return model.ErrDryRun
	}
	if err := a.Store.SetStatus(it.ID, st, it.SourceStatus); err != nil {
		return err
	}
	if !remote {
		return nil
	}
	err := a.invoke(ctx, func(c *fai.Client) error {
		s, err := a.adapter(c, it.Source)
		if err != nil {
			return err
		}
		return s.SetStatus(ctx, it, st)
	})
	if err != nil {
		if errors.Is(err, sources.ErrRemoteUnsupported) {
			return sources.ErrRemoteUnsupported
		}
		return fmt.Errorf("saved locally; source update failed: %w", err)
	}
	return nil
}

// SaveToken stores the FoundryAI token in the OS credential store.
func (a *App) SaveToken(token string) error {
	if a.DryRun {
		return model.ErrDryRun
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("token is empty")
	}
	if err := a.ring().Set(secrets.Service, secrets.Account, token); err != nil {
		return fmt.Errorf("credential store: %s", redact.Secret(token, err.Error()))
	}
	a.mu.Lock()
	a.fc = nil
	a.mu.Unlock()
	return nil
}

// DeleteToken removes the token from the OS credential store.
func (a *App) DeleteToken() error {
	if a.DryRun {
		return model.ErrDryRun
	}
	err := a.ring().Delete(secrets.Service, secrets.Account)
	a.mu.Lock()
	a.fc = nil
	a.mu.Unlock()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	return nil
}

// Ask sends a general question to the Cursor CLI. It does not read or change
// Jira, Asana, Gmail, or Chat.
func (a *App) Ask(ctx context.Context, question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", errors.New("question is empty")
	}
	prompt := fmt.Sprintf(`Answer this question for Eddy Moreno, IT Operations at Groupon.
The question is complete. Do not ask for a file, a folder, or for the question again.
Plain text. No preamble.

%s`, question)
	complete := a.CursorRun
	if complete == nil {
		complete = cursor.Run
	}
	return complete(ctx, prompt)
}

// Doctor checks the token, whoami, and tools/list.
func (a *App) Doctor(ctx context.Context) (string, error) {
	var b strings.Builder
	a.writeDraftStatus(&b)
	fmt.Fprintf(&b, "FoundryAI\n")
	fmt.Fprintf(&b, "  url:        %s\n", a.Config.FAIBaseURL)
	tok, src, err := secrets.Resolve(a.ring())
	if err != nil {
		fmt.Fprintf(&b, "  token:      missing\n")
		return b.String(), err
	}
	fmt.Fprintf(&b, "  token:      present (%s)\n", src)
	c, dialErr := fai.Dial(ctx, a.Config.FAIBaseURL, tok, a.Config.Protocol)
	if dialErr != nil {
		fmt.Fprintf(&b, "  connect:    failed\n")
		return b.String(), fmt.Errorf("%s", redact.Secret(tok, dialErr.Error()))
	}
	a.mu.Lock()
	a.fc = c
	a.tokenSource = src
	a.mu.Unlock()
	fmt.Fprintf(&b, "  protocol:   %s\n", c.Protocol())
	id, err := c.WhoAmI(ctx, a.Config.Tools.WhoAmI)
	if err != nil {
		fmt.Fprintf(&b, "  whoami:     failed\n")
		return b.String(), fmt.Errorf("%s", redact.Secret(tok, err.Error()))
	}
	fmt.Fprintf(&b, "  name:       %s\n", id.Name)
	fmt.Fprintf(&b, "  email:      %s\n", id.Email)
	fmt.Fprintf(&b, "  credential: %s\n", id.Credential)
	if note := credentialNote(id.Credential); note != "" {
		b.WriteString(note)
	}
	tools, err := c.ListTools(ctx)
	if err != nil {
		return b.String(), fmt.Errorf("%s", redact.Secret(tok, err.Error()))
	}
	have := map[string]bool{}
	for _, tool := range tools {
		have[tool.Name] = true
	}
	fmt.Fprintf(&b, "  tools:      %d advertised\n", len(tools))
	for _, name := range a.Config.Tools.Expected() {
		mark := "ok"
		if !have[name] {
			mark = "MISSING"
		}
		fmt.Fprintf(&b, "    %-32s %s\n", name, mark)
	}
	ai := a.Config.AITool
	if ai == "" {
		ai = a.Config.Tools.AI
	}
	state := "MISSING"
	if have[ai] {
		state = "ok"
	}
	fmt.Fprintf(&b, "  ai:         %s (%s)\n", ai, state)
	return b.String(), nil
}

func (a *App) writeDraftStatus(b *strings.Builder) {
	via := "cursor"
	if !a.usesCursor() {
		via = "fai"
	}
	fmt.Fprintf(b, "  draft:      %s\n", via)
	if via != "cursor" {
		return
	}
	if bin := cursor.Bin(); bin != "" {
		fmt.Fprintf(b, "  cursor cli: %s\n", bin)
		return
	}
	fmt.Fprintf(b, "  cursor cli: not on PATH. %s\n", cursor.InstallHint())
}

// credentialNote warns only when whoami reports a credential that is not a
// personal access token. user_pat is a user token; stack_pat is a stack token.
func credentialNote(kind string) string {
	switch kind {
	case "", "user_pat", "stack_pat":
		return ""
	default:
		return fmt.Sprintf("  warning:    credential is %q, expected user_pat or stack_pat\n", kind)
	}
}

// Confirm asks a y/N question. Enter and anything other than y/yes is no.
func (a *App) Confirm(prompt string) (bool, error) {
	if a.AssumeYes {
		fmt.Fprintln(a.out(), prompt+"y")
		return true, nil
	}
	fmt.Fprint(a.out(), prompt)
	line, err := readLine(a.in())
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func readLine(r io.Reader) (string, error) {
	br := bufio.NewReader(r)
	s, err := br.ReadString('\n')
	if err != nil && s == "" {
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		return "", err
	}
	return s, nil
}
