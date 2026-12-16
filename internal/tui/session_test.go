package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

func TestHomeSnapshot(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := New(nil, false, Options{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	got := m.View()
	for _, line := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
		if runeLen(stripANSI(line)) > 80 {
			t.Errorf("line is %d columns: %s", runeLen(stripANSI(line)), stripANSI(line))
		}
	}
	if !strings.Contains(got, option("[1] list")) || !strings.Contains(got, option("[q] quit")) {
		t.Fatal("home choices are not marked as options")
	}
	art := strings.Split(HomeArt(), "\n")[0]
	pad := strings.Repeat(" ", (80-runeLen(art))/2)
	if !strings.Contains(got, pad+art) {
		t.Fatal("anvil is not centered in the window")
	}
	plain := stripANSI(got)
	show := "[3] show"
	if i := strings.Index(plain, show); i < 0 {
		t.Fatal("show choice missing")
	} else {
		lineStart := strings.LastIndex(plain[:i], "\n") + 1
		indent := i - lineStart
		want := (80 - len("[3] show              [4] solve              [5] status")) / 2
		if indent != want {
			t.Fatalf("text under the anvil starts at column %d, want %d", indent, want)
		}
	}
	for _, line := range strings.Split(HomeArt(), "\n") {
		if strings.Contains(line, "\x1b") {
			t.Fatal("anvil art must stay unstyled")
		}
	}
	for _, line := range strings.Split(HomeArt(), "\n") {
		if runeLen(line) != 30 {
			t.Errorf("anvil line is %d runes, want 30: %s", runeLen(line), line)
		}
		if !strings.Contains(got, line) {
			t.Errorf("home screen is missing an anvil line")
		}
		for _, r := range line {
			if r < 0x2800 || r > 0x28FF {
				t.Errorf("anvil line has non-braille %#U", r)
			}
		}
	}
	for _, line := range strings.Split(HomeScreen(), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.Contains(HomeArt(), trim) {
			continue
		}
		for _, r := range line {
			if r > unicode.MaxASCII {
				t.Errorf("option line is not ASCII: %s", line)
			}
		}
	}
	path := filepath.Join("testdata", "home.golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lf(got) != lf(string(want)) {
		t.Fatalf("home screen snapshot mismatch\n--- got ---\n%s", got)
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(HomeArt(), "\n") {
		if !strings.Contains(string(readme), line) {
			t.Fatalf("README is missing an anvil line: %s", line)
		}
	}
}

func TestAskCursor(t *testing.T) {
	f := &fakeAPI{answer: "The guest network is Groupon-Guest."}
	m := newSess(t, f)
	m = press(t, m, "k", "v", "p", "n", "enter")
	if m.screen != scrAsk {
		t.Fatalf("screen %d", m.screen)
	}
	view := stripANSI(m.View())
	if !strings.Contains(view, "Groupon-Guest") || !strings.Contains(view, "vpn") {
		t.Fatalf("answer\n%s", view)
	}
	if len(f.asked) != 1 || f.asked[0] != "vpn" {
		t.Fatalf("asked %#v", f.asked)
	}
	if !strings.Contains(m.note, "Nothing was sent") {
		t.Fatalf("note %q", m.note)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q should quit once an answer is showing")
	}
}

func TestCSetsCategoryOnTheItem(t *testing.T) {
	f := &fakeAPI{items: sampleItems()}
	m := newSess(t, f)
	m = press(t, m, "1", "c")
	if m.filter.Category != "" {
		t.Fatalf("c changed the filter to %q", m.filter.Category)
	}
	if len(f.saved) != 1 || f.saved[0].Category == "" {
		t.Fatalf("saved %#v", f.saved)
	}
	if !strings.Contains(stripANSI(m.View()), f.saved[0].Category) {
		t.Fatalf("category not on the row\n%s", m.View())
	}
}

func TestFilterByPriorityAndCategory(t *testing.T) {
	items := sampleItems()
	items[0].Priority = "P1"
	items[0].Category = "access"
	items[1].Priority = "P3"
	items[1].Category = "hardware"
	f := &fakeAPI{items: items}
	m := newSess(t, f)
	m = press(t, m, "1", "f", "left", "down")
	view := stripANSI(m.View())
	if !strings.Contains(view, "VPN access") || strings.Contains(view, "New laptop") || !strings.Contains(view, "P1") {
		t.Fatalf("priority\n%s", view)
	}
	m = press(t, m, "up", "right", "down", "down", "down")
	view = stripANSI(m.View())
	if !strings.Contains(view, "New laptop") || strings.Contains(view, "VPN access") || !strings.Contains(view, "hardware") {
		t.Fatalf("category\n%s", view)
	}
}

func TestTriageWalksAsanaAndJira(t *testing.T) {
	items := sampleItems()
	items[1].Priority = ""
	items[1].Category = ""
	items = append(items, model.Item{
		ID: "gmail:1", Source: "gmail", Title: "Hello from mail", Status: model.StatusPending,
	})
	f := &fakeAPI{items: items}
	m := newSess(t, f)
	m = press(t, m, "1", "t")
	view := stripANSI(m.View())
	if !strings.Contains(view, "VPN access") || strings.Contains(view, "Hello from mail") {
		t.Fatalf("first\n%s", view)
	}
	m = press(t, m, "n")
	view = stripANSI(m.View())
	if !strings.Contains(view, "New laptop") {
		t.Fatalf("second\n%s", view)
	}
	m = press(t, m, "n")
	if m.screen == scrTriage {
		t.Fatalf("mail was triaged\n%s", m.View())
	}
}

func TestFinishCompletesInTheSource(t *testing.T) {
	items := sampleItems()
	items[1].Source = "asana"
	f := &fakeAPI{items: items}
	m := newSess(t, f)
	m = press(t, m, "1", "down", "d")
	if !strings.Contains(m.note, "completed in asana") {
		t.Fatalf("note %q", m.note)
	}
	m = press(t, m, "y")
	if len(f.status) != 1 || !f.status[0].remote || f.status[0].status != model.StatusCompleted || f.status[0].id != "asana:9001" {
		t.Fatalf("status %#v", f.status)
	}
	if !strings.Contains(m.note, "Completed in asana") {
		t.Fatalf("note %q", m.note)
	}
	m = press(t, m, "d", "y")
	if len(f.status) != 2 || !f.status[1].remote || f.status[1].status != model.StatusPending {
		t.Fatalf("reopen %#v", f.status)
	}
	if !strings.Contains(m.note, "Opened again") {
		t.Fatalf("note %q", m.note)
	}
}

func TestNoReplyToOwnComment(t *testing.T) {
	items := sampleItems()
	items[0].Thread = []model.Note{
		{Author: "Ada Lovelace", Body: "Please enable VPN"},
		{Author: "Eddy Moreno", Body: "VPN is enabled.", Mine: true},
	}
	f := &fakeAPI{items: items, draft: "replying to myself"}
	m := newSess(t, f)
	m = press(t, m, "1", "s")
	if strings.Contains(m.draft, "replying to myself") || !strings.Contains(m.note, "last comment is yours") {
		t.Fatalf("draft %q note %q", m.draft, m.note)
	}
}

func TestOpenTaskShowsAsanaLink(t *testing.T) {
	items := sampleItems()
	items[1].URL = "https://app.asana.com/0/1/9001"
	f := &fakeAPI{items: items, bareGet: true}
	m := newSess(t, f)
	m = press(t, m, "1", "down", "o")
	if !strings.Contains(stripANSI(m.View()), "https://app.asana.com/0/1/9001") {
		t.Fatalf("detail dropped the link\n%s", m.View())
	}
	m = press(t, m, "esc", "s")
	if !strings.Contains(stripANSI(m.View()), "https://app.asana.com/0/1/9001") {
		t.Fatalf("reply dropped the link\n%s", m.View())
	}
}

func TestClearTask(t *testing.T) {
	f := &fakeAPI{items: sampleItems()}
	m := newSess(t, f)
	m = press(t, m, "1", "x")
	view := stripANSI(m.View())
	if strings.Contains(view, "jira:OPS-1") {
		t.Fatalf("cleared task still listed\n%s", view)
	}
	if !strings.Contains(view, "New laptop") {
		t.Fatalf("other task dropped\n%s", view)
	}
	if len(f.status) != 1 || f.status[0].status != model.StatusCompleted || f.status[0].remote {
		t.Fatalf("status %#v", f.status)
	}
	if !strings.Contains(m.note, "source was not changed") {
		t.Fatalf("note %q", m.note)
	}
}

func TestTextAutoReplyAndOwnMessage(t *testing.T) {
	items := sampleItems()
	items[0].Source = "gchat"
	items[0].ID = "gchat:spaces/x/messages/1"
	items[1].Mine = true
	items[1].Requester = "Eddy Moreno"
	items[1].Source = "gchat"
	items[1].ID = "gchat:spaces/x/messages/2"
	f := &fakeAPI{items: items, draft: "Hi Ada, your VPN is reset. Try connecting again."}
	m := newSess(t, f)
	m = press(t, m, "1")
	if !strings.Contains(stripANSI(m.View()), "auto reply ready") {
		t.Fatalf("list\n%s", m.View())
	}
	m = press(t, m, "s")
	if m.screen != scrSolve || !strings.Contains(m.draft, "VPN is reset") || strings.Contains(m.draft, "I got your message") {
		t.Fatalf("draft %q", m.draft)
	}
	if !strings.Contains(m.note, "based on their message") {
		t.Fatalf("note %q", m.note)
	}
	m = press(t, m, "esc", "down", "s")
	view := stripANSI(m.View())
	if m.screen != scrList || !strings.Contains(m.note, "from you") || !strings.Contains(view, "Eddy") {
		t.Fatalf("note %q\n%s", m.note, view)
	}
}

func TestJiraOpensEvenWhenYouReportedIt(t *testing.T) {
	items := sampleItems()
	items[0].Mine = true
	items[0].Requester = "Eddy Moreno"
	f := &fakeAPI{items: items, draft: "I will take the ticket."}
	m := newSess(t, f)
	m = press(t, m, "1")
	if !strings.Contains(stripANSI(m.View()), "Eddy") {
		t.Fatalf("who\n%s", m.View())
	}
	m = press(t, m, "s")
	if m.screen != scrSolve || !strings.Contains(m.draft, "take the ticket") {
		t.Fatalf("screen %d draft %q", m.screen, m.draft)
	}
}

func TestRestoreClearedTask(t *testing.T) {
	f := &fakeAPI{items: sampleItems()}
	m := newSess(t, f)
	m = press(t, m, "1", "x", "x", "z")
	view := stripANSI(m.View())
	if strings.Contains(view, "jira:OPS-1") {
		t.Fatalf("older clear came back first\n%s", view)
	}
	if !strings.Contains(view, "asana:9001") {
		t.Fatalf("last cleared task was not restored\n%s", view)
	}
	m = press(t, m, "z")
	view = stripANSI(m.View())
	if !strings.Contains(view, "jira:OPS-1") || !strings.Contains(view, "asana:9001") {
		t.Fatalf("both tasks should be back\n%s", view)
	}
	if len(f.status) != 4 {
		t.Fatalf("status %#v", f.status)
	}
	for _, call := range f.status {
		if call.remote {
			t.Fatalf("source was updated: %#v", f.status)
		}
	}
	if f.status[2].id != "asana:9001" || f.status[2].status != model.StatusPending {
		t.Fatalf("restore status %#v", f.status)
	}
	if f.status[3].id != "jira:OPS-1" || f.status[3].status != model.StatusPending {
		t.Fatalf("restore status %#v", f.status)
	}
	m = press(t, m, "z")
	if m.note != "Nothing to restore." {
		t.Fatalf("note %q", m.note)
	}
}

func TestArrangeByDateCategoryStatus(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	items := sampleItems()
	items = append(items, model.Item{
		ID: "gmail:1", Source: "gmail", Title: "Badge done",
		CreatedAt: now.Add(-2 * time.Hour), Status: model.StatusCompleted, Category: "access",
	})
	f := &fakeAPI{items: items}
	m := newSess(t, f)
	m = press(t, m, "1", "g")
	view := stripANSI(m.View())
	if !strings.Contains(view, "by date") || strings.Index(view, "Badge done") > strings.Index(view, "New laptop") {
		t.Fatalf("not newest first\n%s", view)
	}
	if strings.Index(view, "yesterday") > strings.Index(view, "2026-12-12") {
		t.Fatalf("date groups out of order\n%s", view)
	}
	m = press(t, m, "g")
	view = stripANSI(m.View())
	access := lineNo(view, "access")
	hardware := lineNo(view, "hardware")
	unset := lineNo(view, "unset")
	if !strings.Contains(view, "by category") || access < 0 || hardware < 0 || access > hardware || hardware > unset {
		t.Fatalf("not by category\n%s", view)
	}
	m = press(t, m, "g")
	view = stripANSI(m.View())
	if !strings.Contains(view, "by status") || lineNo(view, "pending") > lineNo(view, "completed") || lineNo(view, "pending") < 0 {
		t.Fatalf("not by status\n%s", view)
	}
	m = press(t, m, "g")
	if strings.Contains(stripANSI(m.View()), "by status") || m.arrange != arrangeWork {
		t.Fatalf("did not return to the normal list\n%s", m.View())
	}
}

func TestListPriorityIsImmediate(t *testing.T) {
	f := &fakeAPI{items: sampleItems()}
	m := newSess(t, f)
	m = press(t, m, "1", "1")
	if len(f.saved) != 1 || f.saved[0].Priority != "P1" || f.saved[0].Category != "access" {
		t.Fatalf("saved %#v", f.saved)
	}
	view := stripANSI(m.View())
	if !strings.Contains(view, "P1") || m.screen != scrList {
		t.Fatalf("left the list\n%s", view)
	}
}

func TestWideListShowsTitleAndBody(t *testing.T) {
	items := sampleItems()
	items[0].Title = "Madrid, Spain office badge request for Eddy"
	items[0].Body = "Need a badge before Friday for the Madrid visit"
	items[0].Requester = "Malgorzata Kowalska"
	items[0].Category = "onboarding/offboarding"
	items[0].Priority = "P1"
	f := &fakeAPI{items: items}
	m := newSess(t, f)
	m.width = 80
	m = press(t, m, "1")
	view := stripANSI(m.View())
	for _, want := range []string{
		"Madrid, Spain office badge request for Eddy",
		"Malgorzata",
		"Kowalska",
		"priority P1",
		"category onboarding/offboarding",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("list missing %q\n%s", want, view)
		}
	}
}

func TestFilterKeysUseTheSameBlue(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := New(nil, false, Options{})
	m.width = 80
	m.screen = scrList
	line := styleHelp(m.helpLine())
	for _, key := range []string{"c", "p", "f", "d", "enter", "esc"} {
		if !strings.Contains(line, ansiOption+key+ansiReset) {
			t.Errorf("%s is not highlighted\n%s", key, line)
		}
	}
}

func TestHelpBarsFit(t *testing.T) {
	m := New(nil, false, Options{})
	m.width = 80
	screens := []screen{scrHome, scrList, scrDetail, scrTriage, scrSolve, scrStatus, scrDoctor, scrAuth, scrAsk, scrHelp}
	for _, s := range screens {
		m.screen = s
		m.filterOn = false
		m.override = false
		for step := 0; step <= 2; step++ {
			m.statusStep = step
			line := m.helpLine()
			if runeLen(stripANSI(line)) > 80 {
				t.Errorf("help %d step %d is %d: %s", s, step, runeLen(stripANSI(line)), stripANSI(line))
			}
			for _, r := range line {
				if r > unicode.MaxASCII {
					t.Errorf("help has non-ASCII %#U", r)
				}
			}
		}
	}
}

type fakeAPI struct {
	items     []model.Item
	sug       model.Suggestion
	sugErr    error
	draft     string
	draftErr  error
	sent      []string
	hold      func()
	bareGet   bool
	getBody   string
	status    []statusCall
	saved     []model.Suggestion
	token     string
	doctor    string
	asked     []string
	answer    string
	answerErr error
}

type statusCall struct {
	id     string
	status model.Status
	remote bool
}

func (f *fakeAPI) List(context.Context, model.Filter) ([]model.Item, []string, error) {
	return f.items, nil, nil
}
func (f *fakeAPI) Get(_ context.Context, id string) (model.Item, error) {
	if f.bareGet {
		return model.Item{ID: id, Source: "jira", Title: "reloaded", Body: f.getBody}, nil
	}
	for _, it := range f.items {
		if it.ID == id {
			return it, nil
		}
	}
	return model.Item{}, errors.New("missing")
}
func (f *fakeAPI) Suggest(context.Context, model.Item) (model.Suggestion, error) {
	if f.sugErr != nil {
		return model.Suggestion{}, f.sugErr
	}
	return f.sug, nil
}
func (f *fakeAPI) SaveTriage(_ context.Context, _ string, sug model.Suggestion) error {
	f.saved = append(f.saved, sug)
	return nil
}
func (f *fakeAPI) Draft(context.Context, model.Item) (string, error) {
	if f.draftErr != nil {
		return f.draft, f.draftErr
	}
	return f.draft, nil
}
func (f *fakeAPI) Send(_ context.Context, it model.Item, body string) error {
	if f.hold != nil {
		f.hold()
	}
	f.sent = append(f.sent, it.ID+"\n"+body)
	return nil
}
func (f *fakeAPI) SetStatus(_ context.Context, it model.Item, st model.Status, remote bool) error {
	f.status = append(f.status, statusCall{it.ID, st, remote})
	return nil
}
func (f *fakeAPI) Doctor(context.Context) (string, error) { return f.doctor, nil }
func (f *fakeAPI) Ask(_ context.Context, question string) (string, error) {
	f.asked = append(f.asked, question)
	if f.answerErr != nil {
		return "", f.answerErr
	}
	if f.answer != "" {
		return f.answer, nil
	}
	return "Use the guest network.", nil
}
func (f *fakeAPI) SaveToken(token string) error {
	f.token = token
	return nil
}

func press(t *testing.T, m *Model, keys ...string) *Model {
	t.Helper()
	for _, k := range keys {
		var msg tea.Msg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, cmd := m.Update(msg)
		m = next.(*Model)
		for i := 0; cmd != nil && i < 20; i++ {
			out := cmd()
			if _, ok := out.(tea.QuitMsg); ok {
				t.Fatalf("unexpected quit on %q", k)
			}
			next, cmd = m.Update(out)
			m = next.(*Model)
		}
	}
	return m
}

func sampleItems() []model.Item {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	return []model.Item{
		{
			ID: "jira:OPS-1", Source: "jira", NativeID: "OPS-1", Title: "VPN access",
			Requester: "Ada Lovelace", CreatedAt: now.Add(-72 * time.Hour),
			Status: model.StatusPending, Body: "Please enable VPN",
			Thread: []model.Note{{Author: "Ada Lovelace", Body: "Any update?"}},
		},
		{
			ID: "asana:9001", Source: "asana", NativeID: "9001", Title: "New laptop",
			Requester: "Grace Hopper", CreatedAt: now.Add(-24 * time.Hour),
			Priority: "P3", Category: "hardware", Status: model.StatusPending, Body: "14 inch",
		},
	}
}

func newSess(t *testing.T, f *fakeAPI) *Model {
	t.Helper()
	m := New(f, false, Options{Now: func() time.Time {
		return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	}})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	return m
}

func TestSessionListDetailSolveAndStatus(t *testing.T) {
	f := &fakeAPI{
		items: sampleItems(),
		sug:   model.Suggestion{Priority: "P2", Category: "access", Reason: "vpn"},
		draft: "VPN is enabled.",
	}
	m := newSess(t, f)
	m = press(t, m, "1")
	if m.screen != scrList {
		t.Fatalf("screen %d", m.screen)
	}
	view := m.View()
	for _, want := range []string{"jira:OPS-1", "VPN access", "Ada L", "3d", "pending", "asana:9001", "jira 1", "asana 1", "gmail 0"} {
		if !strings.Contains(view, want) {
			t.Errorf("list missing %q\n%s", want, view)
		}
	}
	m = press(t, m, "o")
	if m.screen != scrDetail || !strings.Contains(m.View(), "Any update?") {
		t.Fatalf("detail\n%s", m.View())
	}
	m = press(t, m, "s", "n")
	if len(f.sent) != 0 {
		t.Fatalf("n sent %#v", f.sent)
	}
	if m.screen != scrDetail {
		t.Fatalf("back to detail, screen %d", m.screen)
	}
	m = press(t, m, "s", "y")
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "VPN is enabled.") {
		t.Fatalf("sent %#v", f.sent)
	}

	m = press(t, m, "u", "1", "n")
	if len(f.status) != 0 {
		t.Fatalf("cancelled status wrote %#v", f.status)
	}
	m = press(t, m, "u", "2", "y", "n")
	if len(f.status) != 1 || f.status[0].remote || f.status[0].status != model.StatusNeedsRevision {
		t.Fatalf("local status %#v", f.status)
	}
	m = press(t, m, "u", "3", "y", "y")
	if len(f.status) != 2 || !f.status[1].remote || f.status[1].status != model.StatusCompleted {
		t.Fatalf("remote status %#v", f.status)
	}
}

func TestDryRunDoesNotSend(t *testing.T) {
	f := &fakeAPI{items: sampleItems(), draft: "hi"}
	m := New(f, true, Options{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View(), "DRY-RUN") {
		t.Fatal(m.View())
	}
	m = press(t, m, "1", "s", "y")
	if len(f.sent) != 0 {
		t.Fatal("dry-run sent")
	}
}

func TestTriageAcceptAndFilter(t *testing.T) {
	f := &fakeAPI{
		items: sampleItems(),
		sug:   model.Suggestion{Priority: "P2", Category: "access", Reason: "vpn"},
	}
	m := newSess(t, f)
	m = press(t, m, "2", "a")
	if len(f.saved) != 1 || f.saved[0].Priority != "P2" {
		t.Fatalf("saved %#v", f.saved)
	}
	if m.screen != scrHome {
		t.Fatalf("screen %d", m.screen)
	}
	m = press(t, m, "1", "/", "down", "esc")
	view := m.View()
	if strings.Contains(view, "asana:9001") {
		t.Fatalf("filter kept asana\n%s", view)
	}
	if !strings.Contains(view, "jira:OPS-1") {
		t.Fatalf("filter dropped jira\n%s", view)
	}
}

func TestOverrideAndEdit(t *testing.T) {
	f := &fakeAPI{
		items: sampleItems()[:1],
		sug:   model.Suggestion{Priority: "P4", Category: "other", Reason: "maybe"},
		draft: "original",
	}
	m := newSess(t, f)
	m.edit = func(path string) tea.Cmd {
		return func() tea.Msg {
			if err := os.WriteFile(path, []byte("Hello from Eddy\r\n"), 0o600); err != nil {
				return editedMsg{path: path, err: err}
			}
			return editedMsg{path: path}
		}
	}
	m = press(t, m, "1", "t", "o", "left", "enter")
	if len(f.saved) != 1 || f.saved[0].Priority != "P1" || f.saved[0].Reason != "override" {
		t.Fatalf("override %#v", f.saved)
	}
	m = press(t, m, "1", "s", "e", "y")
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "Hello from Eddy") {
		t.Fatalf("edited send %#v", f.sent)
	}
}

func TestAuthHidesToken(t *testing.T) {
	f := &fakeAPI{}
	m := newSess(t, f)
	const secret = "super-secret-token"
	m = press(t, m, "a")
	for _, r := range secret {
		m = press(t, m, string(r))
		if strings.Contains(m.View(), secret) {
			t.Fatal("token is on screen")
		}
	}
	if !strings.Contains(m.View(), strings.Repeat("*", len(secret))) {
		t.Fatalf("stars missing\n%s", m.View())
	}
	m = press(t, m, "enter")
	if f.token != secret {
		t.Fatalf("stored %q", f.token)
	}
	if strings.Contains(m.View(), secret) {
		t.Fatal("token leaked after save")
	}
}

func TestConnectWarningShowsURL(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := New(&fakeAPI{}, false, Options{})
	m.screen = scrList
	m.warnings = []string{"Jira is not connected. Open this link, choose Connect, sign in, then press r to refresh:\nhttps://foundryai.groupondev.com/settings/connections?source=36a79b3c-230f-43d8-8ea3-dbd75af25a0a"}
	view := m.View()
	const url = "https://foundryai.groupondev.com/settings/connections?source=36a79b3c-230f-43d8-8ea3-dbd75af25a0a"
	if !strings.Contains(view, url) {
		t.Fatalf("url missing\n%s", view)
	}
	if !strings.Contains(view, option("source all")) && !strings.Contains(stripANSI(view), "source all") {
		t.Fatal("filters are not marked")
	}
}

func TestAgentChatDownStillEdits(t *testing.T) {
	f := &fakeAPI{
		items:    sampleItems()[:1],
		draft:    "Hi Ada,\n\n",
		draftErr: model.ErrAgentChat,
		sugErr:   model.ErrAgentChat,
	}
	m := newSess(t, f)
	m = press(t, m, "1", "s")
	view := m.View()
	if strings.Contains(view, "docker_max_total_sandboxes") || strings.Contains(view, "502") {
		t.Fatalf("raw agent error leaked\n%s", view)
	}
	if !strings.Contains(view, "Hi Ada") || !strings.Contains(view, "Automatic draft") {
		t.Fatalf("starter missing\n%s", view)
	}
	m = press(t, m, "esc", "t")
	if !strings.Contains(m.View(), "suggested") {
		t.Fatalf("manual triage missing\n%s", m.View())
	}
}

func TestSolveKeepsListCopy(t *testing.T) {
	f := &fakeAPI{items: sampleItems(), draft: "VPN is enabled.", bareGet: true}
	m := newSess(t, f)
	m = press(t, m, "1", "s")
	if len(m.detail.Thread) == 0 || m.detail.Thread[0].Body != "Any update?" {
		t.Fatalf("list copy dropped: %+v", m.detail)
	}
	if m.detail.Title != "reloaded" {
		t.Fatalf("reload title dropped: %+v", m.detail.Title)
	}
}

func TestSolveKeepsTaskText(t *testing.T) {
	items := sampleItems()
	items[0].Body = ""
	f := &fakeAPI{items: items, draft: "VPN is enabled.", bareGet: true}
	f.getBody = "Please enable VPN for Ada"
	m := newSess(t, f)
	m = press(t, m, "1", "s")
	if m.detail.Body != "Please enable VPN for Ada" {
		t.Fatalf("task text dropped: %+v", m.detail)
	}
	if len(m.detail.Thread) == 0 {
		t.Fatal("list thread dropped")
	}
}

func TestSendIgnoresQuitUntilItFinishes(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	f := &fakeAPI{
		items: sampleItems(),
		draft: "VPN is enabled.",
		hold: func() {
			close(started)
			<-release
		},
	}
	m := newSess(t, f)
	m = press(t, m, "1", "s")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(*Model)
	if cmd == nil {
		t.Fatal("expected a send")
	}
	var msg tea.Msg
	ready := make(chan struct{})
	go func() {
		msg = cmd()
		close(ready)
	}()
	<-started
	kept, quit := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if quit != nil {
		t.Fatal("q quit while sending")
	}
	keptM := kept.(*Model)
	esc, escCmd := keptM.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if escCmd != nil || !strings.Contains(esc.(*Model).View(), "Sending") {
		t.Fatalf("esc hid the send\n%s", esc.(*Model).View())
	}
	close(release)
	<-ready
	final, _ := esc.(*Model).Update(msg)
	view := final.(*Model).View()
	if !strings.Contains(view, "Reply sent") || len(f.sent) != 1 {
		t.Fatalf("sent %#v\n%s", f.sent, view)
	}
}

func TestQuit(t *testing.T) {
	m := New(&fakeAPI{}, false, Options{})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("expected quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("%T", cmd())
	}
}

func lineNo(view, label string) int {
	for i, line := range strings.Split(view, "\n") {
		if strings.TrimSpace(line) == label {
			return i
		}
	}
	return -1
}

// lf ignores the CRLF conversion Windows git applies to the golden file.
func lf(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
