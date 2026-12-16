package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/eddy-moreno/anvil-cli/internal/cursor"
	"github.com/eddy-moreno/anvil-cli/internal/editor"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/sources"
	"github.com/eddy-moreno/anvil-cli/internal/triage"
)

type screen int

const (
	scrHome screen = iota
	scrList
	scrDetail
	scrTriage
	scrSolve
	scrStatus
	scrDoctor
	scrAuth
	scrAsk
	scrHelp
)

type listMode int

const (
	modeBrowse listMode = iota
	modeSolve
	modeStatus
)

// arrangeMode is the list order. g cycles through these.
type arrangeMode int

const (
	arrangeWork arrangeMode = iota
	arrangeDate
	arrangeCategory
	arrangeStatus
)

// Options configures a session. Zero values are fine.
type Options struct {
	Now  func() time.Time
	Edit func(path string) tea.Cmd
}

// Model is the persistent anvil session.
type Model struct {
	api  API
	dry  bool
	now  func() time.Time
	edit func(path string) tea.Cmd

	width, height int
	screen        screen
	stack         []screen
	mode          listMode
	gen           int

	items        []model.Item
	cursor       int
	top          int
	warnings     []string
	filter       model.Filter
	filterOn     bool
	arrange      arrangeMode
	cleared      map[string]bool
	clearedLog   []model.Item
	finishID     string
	finishStatus model.Status
	field        int

	detail       model.Item
	detailScroll int

	queue       []model.Item
	qpos        int
	suggestion  model.Suggestion
	override    bool
	overrideRow int
	priIdx      int
	catIdx      int

	draft       string
	draftEdited bool
	readyDraft  string
	draftScroll int

	statusPick model.Status
	statusStep int

	doctor       string
	doctorScroll int
	helpText     string
	helpScroll   int
	helpFrom     screen

	authBuf   []rune
	askBuf    []rune
	askAnswer string
	askScroll int

	loading bool
	loadMsg string
	err     string
	note    string
}

// New starts on the home screen.
func New(api API, dry bool, opt Options) *Model {
	now := opt.Now
	if now == nil {
		now = time.Now
	}
	edit := opt.Edit
	if edit == nil {
		edit = defaultEdit
	}
	return &Model{
		api: api, dry: dry, now: now, edit: edit,
		width: 80, height: 24, screen: scrHome,
		helpText: helpText,
	}
}

// Run opens the session on the alternate screen.
func Run(api API, dry bool, opt Options) error {
	p := tea.NewProgram(New(api, dry, opt), tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) nowAt() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *Model) bump() int {
	m.gen++
	return m.gen
}

func (m *Model) push(s screen) {
	if s == m.screen {
		return
	}
	m.stack = append(m.stack, m.screen)
	m.screen = s
}

func (m *Model) pop() {
	m.loading = false
	m.override = false
	m.filterOn = false
	m.bump()
	if len(m.stack) == 0 {
		m.screen = scrHome
		return
	}
	m.screen = m.stack[len(m.stack)-1]
	m.stack = m.stack[:len(m.stack)-1]
}

type listMsg struct {
	gen      int
	dest     screen
	items    []model.Item
	warnings []string
	err      error
}
type detailMsg struct {
	gen  int
	item model.Item
	err  error
}
type savedMsg struct {
	gen  int
	id   string
	sug  model.Suggestion
	err  error
	stay bool
}
type draftMsg struct {
	gen  int
	item model.Item
	text string
	err  error
}
type sentMsg struct {
	gen int
	err error
}
type statusMsg struct {
	gen    int
	status model.Status
	err    error
}
type doctorMsg struct {
	gen  int
	text string
	err  error
}
type askMsg struct {
	gen    int
	answer string
	err    error
}
type tokenMsg struct {
	gen int
	err error
}
type finishMsg struct {
	gen    int
	id     string
	source string
	status model.Status
	err    error
}
type clearedMsg struct {
	id  string
	err error
}
type restoredMsg struct {
	item model.Item
	err  error
}
type editedMsg struct {
	path string
	err  error
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		return m, nil
	case tea.KeyMsg:
		return m.onKey(msg)
	case listMsg:
		return m.onList(msg)
	case detailMsg:
		return m.onDetail(msg)
	case savedMsg:
		return m.onSaved(msg)
	case draftMsg:
		return m.onDraft(msg)
	case sentMsg:
		return m.onSent(msg)
	case statusMsg:
		return m.onStatus(msg)
	case doctorMsg:
		return m.onDoctor(msg)
	case askMsg:
		return m.onAsk(msg)
	case tokenMsg:
		return m.onToken(msg)
	case clearedMsg:
		return m.onCleared(msg)
	case finishMsg:
		return m.onFinish(msg)
	case restoredMsg:
		return m.onRestored(msg)
	case editedMsg:
		return m.onEdited(msg)
	default:
		return m, nil
	}
}

func (m *Model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.screen == scrAuth {
		return m.authKey(msg)
	}
	if m.screen == scrAsk && m.askAnswer == "" && !m.loading {
		return m.askKey(msg)
	}
	if msg.Paste || (msg.Type == tea.KeyRunes && len(msg.Runes) > 1) {
		return m, nil
	}
	// A send or a status save is still in flight. Leaving now would hide
	// the result, and a second y could send again.
	if m.loading && (m.loadMsg == "Sending..." || m.loadMsg == "Saving status...") {
		return m, nil
	}
	if msg.String() == "x" && m.screen != scrAuth {
		if m.screen == scrList || m.screen == scrDetail || m.screen == scrSolve {
			return m.clearSelected()
		}
		m.warnings = nil
		m.err = ""
		m.note = ""
		return m, nil
	}
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "?":
		m.helpFrom = m.screen
		m.screen = scrHelp
		m.helpScroll = 0
		return m, nil
	}
	if m.loading {
		if msg.String() == "esc" {
			m.pop()
		}
		return m, nil
	}
	switch m.screen {
	case scrHome:
		return m.homeKey(msg.String())
	case scrList:
		return m.listKey(msg.String())
	case scrDetail:
		return m.detailKey(msg.String())
	case scrTriage:
		return m.triageKey(msg.String())
	case scrSolve:
		return m.solveKey(msg.String())
	case scrStatus:
		return m.statusKey(msg.String())
	case scrDoctor:
		return m.scrollKey(msg.String(), &m.doctorScroll, m.doctor)
	case scrAsk:
		return m.askAnswerKey(msg.String())
	case scrHelp:
		return m.scrollKey(msg.String(), &m.helpScroll, m.helpText)
	default:
		return m, nil
	}
}

func (m *Model) homeKey(k string) (tea.Model, tea.Cmd) {
	m.err, m.note = "", ""
	switch k {
	case "1":
		m.mode = modeBrowse
		return m.openList("Loading requests...")
	case "2":
		m.mode = modeBrowse
		return m.openTriageQueue()
	case "3":
		m.mode = modeBrowse
		m.note = "Enter opens a request."
		return m.openList("Loading requests...")
	case "4":
		m.mode = modeSolve
		m.note = "Enter drafts a reply."
		return m.openList("Loading requests...")
	case "5":
		m.mode = modeStatus
		m.note = "Enter changes status."
		return m.openList("Loading requests...")
	case "d":
		return m.openDoctor()
	case "k":
		m.askBuf = nil
		m.askAnswer = ""
		m.askScroll = 0
		m.push(scrAsk)
		return m, nil
	case "a":
		m.authBuf = nil
		m.push(scrAuth)
		return m, nil
	case "esc":
		return m, nil
	default:
		return m, nil
	}
}

func (m *Model) openList(msg string) (tea.Model, tea.Cmd) {
	m.push(scrList)
	m.err = ""
	if len(m.items) > 0 {
		m.loading = false
		m.note = "Refreshing..."
		return m, m.loadCmd(scrList)
	}
	m.loading = true
	m.loadMsg = msg
	return m, m.loadCmd(scrList)
}

func (m *Model) openTriageQueue() (tea.Model, tea.Cmd) {
	if len(m.items) > 0 {
		return m.startTriage(ticketQueue(m.items))
	}
	m.push(scrTriage)
	m.loading = true
	m.loadMsg = "Loading requests..."
	m.err = ""
	return m, m.loadCmd(scrTriage)
}

func (m *Model) startTriage(queue []model.Item) (tea.Model, tea.Cmd) {
	m.queue = queue
	m.qpos = 0
	m.override = false
	m.err = ""
	if len(queue) == 0 {
		m.note = "Nothing in Asana or Jira needs triage."
		if m.screen == scrTriage {
			m.pop()
		}
		return m, nil
	}
	m.suggestion = triage.Quick(queue[0])
	m.note = "Asana and Jira. From the title. a accepts, o changes it."
	m.loading = false
	if m.screen != scrTriage {
		m.push(scrTriage)
	}
	return m, nil
}

func (m *Model) openDoctor() (tea.Model, tea.Cmd) {
	m.push(scrDoctor)
	m.loading = true
	m.loadMsg = "Checking FoundryAI..."
	m.doctor = ""
	m.doctorScroll = 0
	gen := m.bump()
	return m, func() tea.Msg {
		text, err := m.api.Doctor(context.Background())
		return doctorMsg{gen: gen, text: text, err: err}
	}
}

func (m *Model) loadCmd(dest screen) tea.Cmd {
	gen := m.bump()
	return func() tea.Msg {
		items, warns, err := m.api.List(context.Background(), model.Filter{})
		return listMsg{gen: gen, dest: dest, items: items, warnings: warns, err: err}
	}
}

func (m *Model) onList(msg listMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		m.err = msg.err.Error()
		if msg.dest == scrTriage {
			m.pop()
		}
		return m, nil
	}
	keep := ""
	if len(m.items) > 0 {
		if it, ok := m.selected(); ok {
			keep = it.ID
		}
	}
	m.items = msg.items
	m.warnings = msg.warnings
	if keep == "" {
		m.cursor, m.top = 0, 0
	} else {
		m.cursor = 0
		for i, it := range m.visible() {
			if it.ID == keep {
				m.cursor = i
				break
			}
		}
		m.pivot()
	}
	if msg.dest == scrTriage {
		return m.startTriage(ticketQueue(msg.items))
	}
	if m.note == "Refreshing..." {
		m.note = ""
	}
	return m, nil
}

func (m *Model) listKey(k string) (tea.Model, tea.Cmd) {
	if m.filterOn {
		return m.filterKey(k)
	}
	switch k {
	case "up", "k":
		m.cursor--
		m.pivot()
	case "down", "j":
		m.cursor++
		m.pivot()
	case "pgup":
		m.cursor -= m.page()
		m.pivot()
	case "pgdown":
		m.cursor += m.page()
		m.pivot()
	case "1", "2", "3", "4":
		return m.assignQuick(k)
	case "c":
		return m.cycleCategory()
	case "z":
		return m.restoreCleared()
	case "d":
		return m.askFinish()
	case "f":
		m.filterOn = true
		m.field = 3
		m.note = "Filter. Left and right move between priority and category. Up and down change it."
	case "y":
		if m.finishID != "" {
			return m.confirmFinish()
		}
	case "n":
		if m.finishID != "" {
			m.finishID = ""
			m.note = "Left it open."
		}
	case "enter", "s":
		it, ok := m.selected()
		if !ok {
			return m, nil
		}
		if m.mode == modeStatus && k == "enter" {
			return m.openStatus(it)
		}
		return m.openSolve(it)
	case "o":
		it, ok := m.selected()
		if !ok {
			return m, nil
		}
		return m.openDetail(it)
	case "g":
		m.arrange = (m.arrange + 1) % (arrangeStatus + 1)
		m.cursor, m.top = 0, 0
		switch m.arrange {
		case arrangeDate:
			m.note = "Arranged by date, newest first. g for category."
		case arrangeCategory:
			m.note = "Arranged by category. g for status."
		case arrangeStatus:
			m.note = "Arranged by status. g for the normal list."
		default:
			m.note = "Arranged by priority. Pending work is first."
		}
	case "t":
		it, ok := m.selected()
		if !ok {
			return m, nil
		}
		return m.openTicketTriage(it)
	case "u":
		it, ok := m.selected()
		if !ok {
			return m, nil
		}
		return m.openStatus(it)
	case "p":
		m.field = 2
		m.cycleFilter(1)
		m.note = "Priority " + show(m.filter.Priority) + ". p for the next. c filters category."
	case "/":
		m.filterOn = true
		m.note = "Left and right pick priority or category. Up and down change it."
	case "r":
		m.loading = true
		m.loadMsg = "Refreshing..."
		return m, m.loadCmd(scrList)
	case "esc":
		m.pop()
	}
	return m, nil
}

func (m *Model) filterKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "left":
		m.field = (m.field + 3) % 4
	case "right":
		m.field = (m.field + 1) % 4
	case "up":
		m.cycleFilter(-1)
	case "down":
		m.cycleFilter(1)
	case "enter", "esc":
		m.filterOn = false
		m.pivot()
	}
	return m, nil
}

func (m *Model) cycleFilter(dir int) {
	switch m.field {
	case 0:
		m.filter.Source = cycle(sourceVals, m.filter.Source, dir)
	case 1:
		m.filter.Status = cycle(statusVals, m.filter.Status, dir)
	case 2:
		m.filter.Priority = cycle(priVals, m.filter.Priority, dir)
	default:
		m.filter.Category = cycle(catVals, m.filter.Category, dir)
	}
	m.cursor, m.top = 0, 0
}

func (m *Model) openDetail(it model.Item) (tea.Model, tea.Cmd) {
	m.detail = it
	m.detailScroll = 0
	m.push(scrDetail)
	m.loading = true
	m.loadMsg = "Loading request..."
	gen := m.bump()
	id := it.ID
	return m, func() tea.Msg {
		got, err := m.api.Get(context.Background(), id)
		return detailMsg{gen: gen, item: got, err: err}
	}
}

func (m *Model) onDetail(msg detailMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		if m.detail.Title == "" {
			m.err = msg.err.Error()
		} else {
			m.note = "Showing the list copy. " + msg.err.Error()
		}
		return m, nil
	}
	m.detail = mergeDetail(m.detail, msg.item)
	return m, nil
}

func (m *Model) detailKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		m.detailScroll--
		if m.detailScroll < 0 {
			m.detailScroll = 0
		}
	case "down", "j":
		m.detailScroll++
	case "t":
		return m.openTicketTriage(m.detail)
	case "s":
		return m.openSolve(m.detail)
	case "u":
		return m.openStatus(m.detail)
	case "d":
		return m.askFinish()
	case "z":
		return m.restoreCleared()
	case "f":
		m.pop()
		if m.screen == scrList {
			m.filterOn = true
			m.field = 3
			m.note = "Filter. Left and right move between priority and category. Up and down change it."
		}
	case "y":
		if m.finishID != "" {
			return m.confirmFinish()
		}
	case "n":
		if m.finishID != "" {
			m.finishID = ""
			m.note = "Left it open."
		}
	case "esc":
		m.finishID = ""
		m.pop()
	}
	return m, nil
}

func (m *Model) askFinish() (tea.Model, tea.Cmd) {
	var it model.Item
	var ok bool
	if m.screen == scrList {
		it, ok = m.selected()
	} else if m.detail.ID != "" {
		it, ok = m.detail, true
	}
	if !ok {
		return m, nil
	}
	m.finishID = it.ID
	m.detail = it
	title := it.Title
	if title == "" {
		title = it.ID
	}
	if it.Status == model.StatusCompleted {
		m.finishStatus = model.StatusPending
		m.note = "Open \"" + title + "\" again in " + it.Source + "? y confirms. n cancels."
		return m, nil
	}
	m.finishStatus = model.StatusCompleted
	m.note = "Mark \"" + title + "\" completed in " + it.Source + "? y confirms. n cancels."
	return m, nil
}

func (m *Model) confirmFinish() (tea.Model, tea.Cmd) {
	it := m.detail
	if it.ID != m.finishID {
		for _, row := range m.items {
			if row.ID == m.finishID {
				it = row
				break
			}
		}
	}
	m.finishID = ""
	if it.ID == "" {
		return m, nil
	}
	m.detail = it
	st := m.finishStatus
	if st == "" {
		st = model.StatusCompleted
	}
	if m.dry {
		m.note = "dry-run: " + it.Source + " was not changed"
		return m, nil
	}
	m.loading = true
	if st == model.StatusCompleted {
		m.loadMsg = "Completing in " + it.Source + "..."
	} else {
		m.loadMsg = "Opening again in " + it.Source + "..."
	}
	gen := m.bump()
	return m, func() tea.Msg {
		err := m.api.SetStatus(context.Background(), it, st, true)
		return finishMsg{gen: gen, id: it.ID, source: it.Source, status: st, err: err}
	}
}

func (m *Model) onFinish(msg finishMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		m.err = msg.err.Error()
		return m, nil
	}
	st := msg.status
	if st == "" {
		st = model.StatusCompleted
	}
	m.detail.ID = msg.id
	m.applyLocalStatus(st)
	if st == model.StatusCompleted {
		m.note = "Completed in " + msg.source + "."
	} else {
		m.note = "Opened again in " + msg.source + ". It is pending."
	}
	return m, nil
}

func (m *Model) assignQuick(pri string) (tea.Model, tea.Cmd) {
	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	sug := triage.Quick(it)
	sug.Priority = "P" + pri
	sug.Reason = "set from the list"
	if it.Category != "" {
		sug.Category = it.Category
	}
	sug = model.NormalizeSuggestion(sug)
	m.note = sug.Priority + "  " + sug.Category
	m.applyShown(it.ID, sug)
	return m, m.saveCmd(it.ID, sug, true)
}

func (m *Model) cycleCategory() (tea.Model, tea.Cmd) {
	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	cur := model.CanonicalCategory(it.Category)
	i := -1
	for n, name := range model.Categories {
		if name == cur {
			i = n
			break
		}
	}
	next := model.Categories[(i+1)%len(model.Categories)]
	pri := it.Priority
	if pri == "" {
		pri = triage.Quick(it).Priority
	}
	sug := model.NormalizeSuggestion(model.Suggestion{Priority: pri, Category: next, Reason: "set from the list"})
	m.note = sug.Priority + "  " + sug.Category
	m.applyShown(it.ID, sug)
	return m, m.saveCmd(it.ID, sug, true)
}

func (m *Model) applyShown(id string, sug model.Suggestion) {
	for i := range m.items {
		if m.items[i].ID == id {
			m.items[i].Priority = sug.Priority
			m.items[i].Category = sug.Category
		}
	}
	if m.detail.ID == id {
		m.detail.Priority = sug.Priority
		m.detail.Category = sug.Category
	}
}

func (m *Model) openTicketTriage(start model.Item) (tea.Model, tea.Cmd) {
	q := ticketQueue(m.items)
	if start.ID != "" {
		for i, it := range q {
			if it.ID == start.ID {
				q = append(append([]model.Item{}, q[i:]...), q[:i]...)
				break
			}
		}
	}
	if len(q) == 0 && start.ID != "" && (start.Source == "asana" || start.Source == "jira") {
		return m.openTriage(start)
	}
	return m.startTriage(q)
}

func (m *Model) openTriage(it model.Item) (tea.Model, tea.Cmd) {
	m.queue = []model.Item{it}
	m.qpos = 0
	m.override = false
	m.suggestion = triage.Quick(it)
	m.note = "From the title. a accepts, o changes it."
	m.err = ""
	m.loading = false
	m.push(scrTriage)
	return m, nil
}

func (m *Model) triageKey(k string) (tea.Model, tea.Cmd) {
	if m.qpos >= len(m.queue) {
		if k == "esc" {
			m.pop()
		}
		return m, nil
	}
	if m.override {
		return m.overrideKey(k)
	}
	switch k {
	case "a":
		return m, m.saveCmd(m.queue[m.qpos].ID, m.suggestion, false)
	case "o":
		m.override = true
		m.overrideRow = 0
		m.priIdx = indexOf(model.Priorities, m.suggestion.Priority)
		m.catIdx = indexOf(model.Categories, m.suggestion.Category)
	case "n":
		return m.afterDecision()
	case "esc":
		m.pop()
	}
	return m, nil
}

func (m *Model) overrideKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "left":
		m.nudgeOverride(-1)
	case "right":
		m.nudgeOverride(1)
	case "up", "down":
		m.overrideRow = 1 - m.overrideRow
	case "enter":
		s := model.Suggestion{
			Priority: model.Priorities[m.priIdx],
			Category: model.Categories[m.catIdx],
			Reason:   "override",
		}
		m.override = false
		return m, m.saveCmd(m.queue[m.qpos].ID, s, false)
	case "esc":
		m.override = false
	}
	return m, nil
}

func (m *Model) nudgeOverride(dir int) {
	if m.overrideRow == 0 {
		m.priIdx = wrap(m.priIdx+dir, len(model.Priorities))
		return
	}
	m.catIdx = wrap(m.catIdx+dir, len(model.Categories))
}

func (m *Model) saveCmd(id string, s model.Suggestion, stay bool) tea.Cmd {
	gen := m.bump()
	sug := s
	return func() tea.Msg {
		err := m.api.SaveTriage(context.Background(), id, sug)
		return savedMsg{gen: gen, id: id, sug: sug, err: err, stay: stay}
	}
}

func (m *Model) onSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		if errors.Is(msg.err, model.ErrDryRun) {
			m.note = "dry-run: suggestion was not saved"
			if msg.stay {
				return m, nil
			}
			return m.afterDecision()
		}
		m.err = msg.err.Error()
		return m, nil
	}
	for i := range m.items {
		if m.items[i].ID == msg.id {
			m.items[i].Priority = msg.sug.Priority
			m.items[i].Category = msg.sug.Category
		}
	}
	if m.detail.ID == msg.id {
		m.detail.Priority = msg.sug.Priority
		m.detail.Category = msg.sug.Category
	}
	m.note = "Saved " + msg.sug.Priority + " " + msg.sug.Category + "."
	if msg.stay {
		return m, nil
	}
	return m.afterDecision()
}

func (m *Model) afterDecision() (tea.Model, tea.Cmd) {
	m.qpos++
	m.override = false
	m.err = ""
	if m.qpos >= len(m.queue) {
		if m.note == "" {
			m.note = "Triage caught up."
		}
		m.pop()
		return m, nil
	}
	m.loading = false
	m.suggestion = triage.Quick(m.queue[m.qpos])
	m.note = "Asana and Jira. From the title. a accepts, o changes it."
	return m, nil
}

// mergeDetail keeps the list copy's thread and space when a reload omits
// them, and takes the description from the reload when the list did not
// have it. Asana tasks often have notes and no conversation id.
func mergeDetail(list, got model.Item) model.Item {
	if strings.TrimSpace(got.Title) != "" {
		list.Title = got.Title
	}
	if strings.TrimSpace(got.Body) != "" {
		list.Body = got.Body
	}
	if name := strings.TrimSpace(got.Requester); name != "" && !strings.EqualFold(name, "unknown") {
		list.Requester = name
	}
	if len(got.Thread) > 0 {
		list.Thread = got.Thread
	}
	if strings.TrimSpace(got.Space) != "" {
		list.Space = got.Space
	}
	if strings.TrimSpace(got.ThreadRef) != "" {
		list.ThreadRef = got.ThreadRef
	}
	if len(got.MessageIDs) > 0 {
		list.MessageIDs = got.MessageIDs
	}
	if strings.TrimSpace(got.ReplyTo) != "" {
		list.ReplyTo = got.ReplyTo
	}
	if len(got.CC) > 0 {
		list.CC = got.CC
	}
	if got.URL != "" {
		list.URL = got.URL
	}
	if strings.TrimSpace(got.Subject) != "" {
		list.Subject = got.Subject
	}
	if got.Status != "" {
		list.Status = got.Status
		list.SourceStatus = got.Status
	}
	return list
}

func (m *Model) openSolve(it model.Item) (tea.Model, tea.Cmd) {
	if it.Mine && triage.IsText(it) {
		m.note = "That message is from you. No reply was prepared."
		return m, nil
	}
	m.detail = it
	if triage.IsText(it) {
		m.draft = triage.Ack(it)
		m.note = "Reading their message..."
	} else {
		m.draft = triage.Ready(it)
		m.note = "Drafting from the task. You can edit now."
	}
	m.draftEdited = false
	m.draftScroll = 0
	m.err = ""
	m.loading = false
	m.push(scrSolve)
	gen := m.bump()
	return m, func() tea.Msg {
		full := it
		if got, err := m.api.Get(context.Background(), it.ID); err == nil {
			full = mergeDetail(it, got)
		}
		if model.LastCommentIsMine(full) {
			return draftMsg{gen: gen, item: full, err: model.ErrNothingNew}
		}
		text, err := m.api.Draft(context.Background(), full)
		return draftMsg{gen: gen, item: full, text: text, err: err}
	}
}

func (m *Model) onDraft(msg draftMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen || m.screen != scrSolve {
		return m, nil
	}
	m.loading = false
	m.detail = msg.item
	if errors.Is(msg.err, model.ErrNothingNew) {
		m.err = ""
		m.draft = ""
		m.note = "The last comment is yours, from " + msg.item.Thread[len(msg.item.Thread)-1].Author + ". Nothing new to reply to."
		return m, nil
	}
	if errors.Is(msg.err, model.ErrAgentChat) || errors.Is(msg.err, model.ErrCursor) {
		m.err = ""
		if errors.Is(msg.err, model.ErrCursor) {
			m.note = cursor.Notice(msg.err, true)
		} else {
			m.note = "Automatic draft isn't available. The greeting below is the reply. Press e to write it, then y to send."
		}
		if !m.draftEdited && !triage.IsText(msg.item) {
			m.draft = msg.text
			if strings.TrimSpace(m.draft) == "" {
				m.draft = "Hi,\n\n"
			}
		}
		if triage.IsText(msg.item) {
			m.note = "Couldn't read a fuller reply. The note below is ready. e edits it. y sends it."
		}
		return m, nil
	}
	if msg.err != nil {
		m.err = msg.err.Error()
		return m, nil
	}
	if m.draftEdited {
		m.note = "A draft is ready. Press d to use it."
		m.readyDraft = msg.text
		return m, nil
	}
	m.draft = msg.text
	if triage.IsText(msg.item) {
		m.note = "Reply is based on their message. e edits it. y sends it. Nothing is sent until you confirm."
	} else {
		m.note = ""
	}
	return m, nil
}

func (m *Model) solveKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if m.draftScroll > 0 {
			m.draftScroll--
		}
	case "down", "j":
		m.draftScroll++
	case "d":
		if strings.TrimSpace(m.readyDraft) == "" {
			return m, nil
		}
		m.draft = m.readyDraft
		m.readyDraft = ""
		m.draftEdited = false
		m.note = ""
	case "e":
		path, err := editor.WriteDraft(m.draft)
		if err != nil {
			m.err = err.Error()
			return m, nil
		}
		return m, m.edit(path)
	case "y":
		if strings.TrimSpace(m.draft) == "" {
			m.err = "reply is empty"
			return m, nil
		}
		if m.dry {
			m.note = "dry-run: reply was not sent"
			m.pop()
			return m, nil
		}
		m.loading = true
		m.loadMsg = "Sending..."
		gen := m.bump()
		it, body := m.detail, m.draft
		return m, func() tea.Msg {
			err := m.api.Send(context.Background(), it, body)
			return sentMsg{gen: gen, err: err}
		}
	case "n", "esc":
		m.note = "Not sent."
		m.pop()
	}
	return m, nil
}

func (m *Model) onSent(msg sentMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		if errors.Is(msg.err, model.ErrDryRun) {
			m.note = "dry-run: reply was not sent"
			m.pop()
			return m, nil
		}
		m.err = msg.err.Error()
		return m, nil
	}
	m.note = "Reply sent."
	m.pop()
	return m, nil
}

func (m *Model) onEdited(msg editedMsg) (tea.Model, tea.Cmd) {
	if msg.path != "" {
		if msg.err == nil {
			if body, err := editor.ReadDraft(msg.path); err == nil {
				m.draft = body
				m.draftEdited = true
			} else {
				m.err = err.Error()
			}
		} else {
			m.err = msg.err.Error()
		}
		_ = os.Remove(msg.path)
	}
	return m, nil
}

func (m *Model) openStatus(it model.Item) (tea.Model, tea.Cmd) {
	m.detail = it
	m.statusPick = ""
	m.statusStep = 0
	m.push(scrStatus)
	return m, nil
}

func (m *Model) statusKey(k string) (tea.Model, tea.Cmd) {
	switch m.statusStep {
	case 0:
		switch k {
		case "1":
			m.statusPick = model.StatusPending
			m.statusStep = 1
		case "2":
			m.statusPick = model.StatusNeedsRevision
			m.statusStep = 1
		case "3":
			m.statusPick = model.StatusCompleted
			m.statusStep = 1
		case "esc":
			m.pop()
		}
	case 1:
		switch k {
		case "y":
			m.statusStep = 2
		case "n", "esc":
			m.note = "Status unchanged."
			m.pop()
		}
	case 2:
		switch k {
		case "y", "n":
			return m.applyStatus(k == "y")
		case "esc":
			m.note = "Status unchanged."
			m.pop()
		}
	}
	return m, nil
}

func (m *Model) applyStatus(remote bool) (tea.Model, tea.Cmd) {
	if m.dry {
		m.note = "dry-run: status was not changed"
		m.pop()
		return m, nil
	}
	m.loading = true
	m.loadMsg = "Saving status..."
	gen := m.bump()
	it, st := m.detail, m.statusPick
	return m, func() tea.Msg {
		err := m.api.SetStatus(context.Background(), it, st, remote)
		return statusMsg{gen: gen, status: st, err: err}
	}
}

func (m *Model) onStatus(msg statusMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if errors.Is(msg.err, model.ErrDryRun) {
		m.note = "dry-run: status was not changed"
		m.pop()
		return m, nil
	}
	if msg.err != nil && !errors.Is(msg.err, sources.ErrRemoteUnsupported) {
		// Local state is already saved when the source update fails.
		m.applyLocalStatus(msg.status)
		m.err = msg.err.Error()
		m.pop()
		return m, nil
	}
	m.applyLocalStatus(msg.status)
	if errors.Is(msg.err, sources.ErrRemoteUnsupported) {
		m.note = "Status saved locally. This source has no remote status."
	} else {
		m.note = "Status saved."
	}
	m.pop()
	return m, nil
}

func (m *Model) applyLocalStatus(st model.Status) {
	m.detail.Status = st
	for i := range m.items {
		if m.items[i].ID == m.detail.ID {
			m.items[i].Status = st
		}
	}
}

func (m *Model) onDoctor(msg doctorMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	m.doctor = msg.text
	if msg.err != nil {
		m.err = msg.err.Error()
	}
	return m, nil
}

func (m *Model) scrollKey(k string, scroll *int, body string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if *scroll > 0 {
			*scroll--
		}
	case "down", "j":
		*scroll++
		max := len(strings.Split(body, "\n")) - m.page()
		if max < 0 {
			max = 0
		}
		if *scroll > max {
			*scroll = max
		}
	case "esc":
		if m.screen == scrHelp {
			m.screen = m.helpFrom
			return m, nil
		}
		m.pop()
	}
	return m, nil
}

func (m *Model) askKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		q := strings.TrimSpace(string(m.askBuf))
		if q == "" {
			m.err = "question is empty"
			return m, nil
		}
		m.err = ""
		m.loading = true
		m.loadMsg = "Asking Cursor..."
		gen := m.bump()
		return m, func() tea.Msg {
			answer, err := m.api.Ask(context.Background(), q)
			return askMsg{gen: gen, answer: answer, err: err}
		}
	case "esc":
		m.askBuf = nil
		m.pop()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	case "backspace", "ctrl+h":
		if len(m.askBuf) > 0 {
			m.askBuf = m.askBuf[:len(m.askBuf)-1]
		}
		return m, nil
	default:
		if msg.Type == tea.KeyRunes {
			m.askBuf = append(m.askBuf, msg.Runes...)
		}
		return m, nil
	}
}

func (m *Model) askAnswerKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if m.askScroll > 0 {
			m.askScroll--
		}
	case "down", "j":
		m.askScroll++
	case "n":
		m.askBuf = nil
		m.askAnswer = ""
		m.askScroll = 0
		m.note = ""
	case "esc":
		m.askBuf = nil
		m.askAnswer = ""
		m.pop()
	}
	return m, nil
}

func (m *Model) onAsk(msg askMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		m.err = msg.err.Error()
		m.note = "Cursor could not answer. Edit the question and press enter."
		return m, nil
	}
	m.askAnswer = msg.answer
	m.askScroll = 0
	m.note = "Nothing was sent."
	return m, nil
}

func (m *Model) authKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		tok := strings.TrimSpace(string(m.authBuf))
		m.authBuf = nil
		if tok == "" {
			m.err = "token is empty"
			return m, nil
		}
		m.loading = true
		m.loadMsg = "Saving token..."
		gen := m.bump()
		return m, func() tea.Msg {
			return tokenMsg{gen: gen, err: m.api.SaveToken(tok)}
		}
	case "esc":
		m.authBuf = nil
		m.pop()
		return m, nil
	case "ctrl+c":
		m.authBuf = nil
		return m, tea.Quit
	case "backspace", "ctrl+h":
		if len(m.authBuf) > 0 {
			m.authBuf = m.authBuf[:len(m.authBuf)-1]
		}
		return m, nil
	default:
		if msg.Type == tea.KeyRunes {
			m.authBuf = append(m.authBuf, msg.Runes...)
		}
		return m, nil
	}
}

func (m *Model) onToken(msg tokenMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen {
		return m, nil
	}
	m.loading = false
	m.authBuf = nil
	if msg.err != nil {
		m.err = msg.err.Error()
		return m, nil
	}
	m.note = "Token stored in the OS credential store."
	m.pop()
	return m, nil
}

func (m *Model) clearSelected() (tea.Model, tea.Cmd) {
	var it model.Item
	var ok bool
	if m.screen == scrList {
		it, ok = m.selected()
	} else if m.detail.ID != "" {
		it, ok = m.detail, true
	}
	if !ok {
		return m, nil
	}
	if m.dry {
		m.note = "dry-run: task was not cleared"
		return m, nil
	}
	if m.cleared == nil {
		m.cleared = map[string]bool{}
	}
	m.cleared[it.ID] = true
	m.clearedLog = append(m.clearedLog, it)
	title := it.Title
	if title == "" {
		title = it.ID
	}
	m.note = "Cleared " + title + ". z brings it back. The source was not changed."
	for m.screen != scrList && m.screen != scrHome && len(m.stack) > 0 {
		m.pop()
	}
	m.pivot()
	return m, func() tea.Msg {
		err := m.api.SetStatus(context.Background(), it, model.StatusCompleted, false)
		return clearedMsg{id: it.ID, err: err}
	}
}

func (m *Model) onCleared(msg clearedMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		return m, nil
	}
	delete(m.cleared, msg.id)
	m.clearedLog = dropCleared(m.clearedLog, msg.id)
	m.err = msg.err.Error()
	m.note = ""
	return m, nil
}

func (m *Model) restoreCleared() (tea.Model, tea.Cmd) {
	if len(m.clearedLog) == 0 {
		m.note = "Nothing to restore."
		return m, nil
	}
	it := m.clearedLog[len(m.clearedLog)-1]
	m.clearedLog = m.clearedLog[:len(m.clearedLog)-1]
	delete(m.cleared, it.ID)
	prev := it.Status
	if prev == "" {
		prev = model.StatusPending
	}
	for i := range m.items {
		if m.items[i].ID == it.ID {
			m.items[i].Status = prev
		}
	}
	for i, row := range m.visible() {
		if row.ID == it.ID {
			m.cursor = i
			break
		}
	}
	m.pivot()
	title := it.Title
	if title == "" {
		title = it.ID
	}
	m.note = "Restored " + title + " as " + string(prev) + ". The source was not changed."
	return m, func() tea.Msg {
		err := m.api.SetStatus(context.Background(), it, prev, false)
		return restoredMsg{item: it, err: err}
	}
}

func (m *Model) onRestored(msg restoredMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		return m, nil
	}
	if m.cleared == nil {
		m.cleared = map[string]bool{}
	}
	m.cleared[msg.item.ID] = true
	m.clearedLog = append(m.clearedLog, msg.item)
	m.err = msg.err.Error()
	m.note = ""
	return m, nil
}

func dropCleared(log []model.Item, id string) []model.Item {
	out := log[:0]
	for _, it := range log {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

func (m *Model) loaded() []model.Item {
	if len(m.cleared) == 0 {
		return m.items
	}
	out := make([]model.Item, 0, len(m.items))
	for _, it := range m.items {
		if !m.cleared[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

func (m *Model) visible() []model.Item {
	var out []model.Item
	for _, it := range m.loaded() {
		if m.filter.Match(it) {
			out = append(out, it)
		}
	}
	switch m.arrange {
	case arrangeDate:
		sort.SliceStable(out, func(i, j int) bool {
			return newerThan(out[i], out[j])
		})
	case arrangeCategory:
		sort.SliceStable(out, func(i, j int) bool {
			if catRank(out[i].Category) != catRank(out[j].Category) {
				return catRank(out[i].Category) < catRank(out[j].Category)
			}
			return newerThan(out[i], out[j])
		})
	case arrangeStatus:
		sort.SliceStable(out, func(i, j int) bool {
			if statusRank(out[i].Status) != statusRank(out[j].Status) {
				return statusRank(out[i].Status) < statusRank(out[j].Status)
			}
			return newerThan(out[i], out[j])
		})
	}
	return out
}

func newerThan(a, b model.Item) bool {
	if a.CreatedAt.Equal(b.CreatedAt) {
		return a.ID < b.ID
	}
	if a.CreatedAt.IsZero() {
		return false
	}
	if b.CreatedAt.IsZero() {
		return true
	}
	return a.CreatedAt.After(b.CreatedAt)
}

func statusRank(s model.Status) int {
	switch s {
	case model.StatusPending:
		return 0
	case model.StatusNeedsRevision:
		return 1
	case model.StatusCompleted:
		return 2
	default:
		return 3
	}
}

func arrangeLabel(mode arrangeMode) string {
	switch mode {
	case arrangeDate:
		return "  by date"
	case arrangeCategory:
		return "  by category"
	case arrangeStatus:
		return "  by status"
	default:
		return ""
	}
}

func (m *Model) groupLabel(it model.Item) string {
	switch m.arrange {
	case arrangeCategory:
		cat := model.CanonicalCategory(it.Category)
		if cat == "" {
			return "unset"
		}
		return cat
	case arrangeStatus:
		if it.Status == "" {
			return "unset"
		}
		return string(it.Status)
	case arrangeDate:
		return dateBucket(it.CreatedAt, m.nowAt())
	default:
		return ""
	}
}

func dateBucket(when, now time.Time) string {
	if when.IsZero() {
		return "no date"
	}
	when, now = when.UTC(), now.UTC()
	day := time.Date(when.Year(), when.Month(), when.Day(), 0, 0, 0, 0, time.UTC)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch {
	case day.Equal(today):
		return "today"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "yesterday"
	default:
		return day.Format("2006-01-02")
	}
}

func catRank(category string) int {
	category = model.CanonicalCategory(category)
	if category == "" {
		return len(model.Categories)
	}
	for i, name := range model.Categories {
		if name == category {
			return i
		}
	}
	return len(model.Categories) + 1
}

func (m *Model) selected() (model.Item, bool) {
	vis := m.visible()
	if m.cursor < 0 || m.cursor >= len(vis) {
		return model.Item{}, false
	}
	return vis[m.cursor], true
}

func (m *Model) pivot() {
	vis := m.visible()
	if len(vis) == 0 {
		m.cursor, m.top = 0, 0
		return
	}
	if m.cursor >= len(vis) {
		m.cursor = len(vis) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+m.page() {
		m.top = m.cursor - m.page() + 1
	}
}

func (m *Model) page() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	p := h - 8
	if p < 3 {
		p = 3
	}
	return p
}

func ticketQueue(items []model.Item) []model.Item {
	var out []model.Item
	for _, it := range items {
		if it.Source != "asana" && it.Source != "jira" {
			continue
		}
		if model.Untriaged(it) {
			out = append(out, it)
		}
	}
	return out
}

func untriaged(items []model.Item) []model.Item {
	var out []model.Item
	for _, it := range items {
		if model.Untriaged(it) {
			out = append(out, it)
		}
	}
	return out
}

func cycle(vals []string, cur string, dir int) string {
	i := 0
	for n, v := range vals {
		if v == cur {
			i = n
			break
		}
	}
	return vals[wrap(i+dir, len(vals))]
}

func wrap(i, n int) int {
	if n == 0 {
		return 0
	}
	i %= n
	if i < 0 {
		i += n
	}
	return i
}

func indexOf(ss []string, v string) int {
	for i, s := range ss {
		if strings.EqualFold(s, v) {
			return i
		}
	}
	return 0
}

var (
	sourceVals = []string{"", "jira", "asana", "gmail", "gchat"}
	statusVals = []string{"", "pending", "needs-revision", "completed"}
	priVals    = []string{"", "P1", "P2", "P3", "P4", "unset"}
	catVals    = append([]string{""}, model.Categories...)
)

func defaultEdit(path string) tea.Cmd {
	cmd, err := editor.Command(path)
	if err != nil {
		return func() tea.Msg { return editedMsg{path: path, err: err} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editedMsg{path: path, err: err}
	})
}

func show(v string) string {
	if v == "" {
		return "all"
	}
	return v
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	if n <= 3 {
		return string(r[:n])
	}
	return string(r[:n-3]) + "..."
}

func runeLen(s string) int { return len([]rune(s)) }

// row renders one list line inside width columns. Wider windows give the
// extra space to the id, the title, and the requester.
func row(sel bool, it model.Item, now time.Time, width int) string {
	mark := " "
	if sel {
		mark = ">"
	}
	pri := it.Priority
	if pri == "" {
		pri = "-"
	}
	cat := model.CanonicalCategory(it.Category)
	if cat == "" {
		cat = "-"
	}
	idW, titleW, whoW := listColumns(width)
	line := fmt.Sprintf("%s %-*s %-5s %-*s %-*s %3s %-2s %-8s %s",
		mark,
		idW, clipRunes(it.ID, idW),
		clipRunes(it.Source, 5),
		titleW, clipRunes(it.Title, titleW),
		whoW, clipRunes(whoLabel(it), whoW),
		model.Age(it.CreatedAt, now),
		pri,
		clipRunes(cat, 8),
		it.Status,
	)
	return clipRunes(line, width)
}

func whoLabel(it model.Item) string {
	if strings.TrimSpace(it.Requester) == "" {
		return "unknown"
	}
	return it.Requester
}

func listHeader(width int) string {
	idW, titleW, whoW := listColumns(width)
	line := fmt.Sprintf("  %-*s %-5s %-*s %-*s %3s priority category status",
		idW, "id", "src", titleW, "title", whoW, "who", "age")
	return line
}

// menuLine is the highlighted list row. Category and priority are written
// in full, and nothing is cut off with an ellipsis.
func menuLine(it model.Item, now time.Time) string {
	pri := it.Priority
	if pri == "" {
		pri = "-"
	}
	cat := model.CanonicalCategory(it.Category)
	if cat == "" {
		cat = "-"
	}
	who := whoLabel(it)
	if it.Source == "jira" {
		who = "reporter " + who
	}
	return fmt.Sprintf("> %s  %s  %s  %s  %s  priority %s  category %s  %s",
		it.ID, it.Source, it.Title, who, model.Age(it.CreatedAt, now), pri, cat, it.Status)
}

func listColumns(width int) (idW, titleW, whoW int) {
	idW, titleW, whoW = 14, 14, 8
	if width <= 80 {
		return idW, titleW, whoW
	}
	// mark, src, age, priority, category, status, and the gaps between them.
	const fixed = 46
	flex := width - fixed
	if flex < idW+titleW+whoW {
		return idW, titleW, whoW
	}
	idW = 24
	whoW = 16
	if flex > 90 {
		whoW = 22
	}
	titleW = flex - idW - whoW
	if titleW < 14 {
		titleW = 14
	}
	return idW, titleW, whoW
}
