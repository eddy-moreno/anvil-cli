package tui

import (
	"fmt"
	"strings"

	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/triage"
)

const helpText = `anvil

home
  1 list    2 triage    3 show    4 solve    5 status
  k ask Cursor a general question
  d doctor  a auth      ? help    q quit

list
  up/down move     enter opens, or drafts, or sets status
  / filter         left/right choose a field, up/down changes it
  1-4 set the priority on the selected task
  c filters by category
  p filters by priority
  f opens the filter so you can change either one
  g arranges the list by date, then category, then status
  d marks the task completed in Asana or Jira, after you confirm
  d again on a completed task opens it, after you confirm
  x clears the selected task (completed locally, source unchanged)
  z restores the last cleared task, with the status it had before
  a text is read and a reply is prepared from it; y still confirms
  when who is you, no reply is prepared
  t triages Asana and Jira together, one after another
  s solve          u status
  enter replies    o opens the request
  r refresh        esc back         q quit
  the list stays up while a refresh runs

request
  up/down scroll the thread
  t triage   s solve   u status   esc back

triage
  a accept the suggestion
  o override, then left/right and enter
  n skip     esc back

solve
  e edit in $EDITOR (notepad when EDITOR is unset on Windows)
  y send     n do not send

status
  1 pending  2 needs-revision  3 completed
  y confirms the next step, n cancels
  the source is updated only after a second y

Nothing is sent or changed until you confirm.
esc goes back. q quits. ctrl+c quits from the token prompt.`

func (m *Model) View() string {
	var b strings.Builder
	if m.dry {
		b.WriteString("DRY-RUN  nothing will be sent or changed\n")
	}
	m.writeNotices(&b)
	if m.loading {
		b.WriteString(m.loadMsg)
		if m.loadMsg == "" {
			b.WriteString("Working...")
		}
		b.WriteByte('\n')
	} else {
		switch m.screen {
		case scrHome:
			b.WriteString(m.viewHome())
			b.WriteByte('\n')
		case scrList:
			b.WriteString(m.viewList())
		case scrDetail:
			b.WriteString(m.viewScroll(m.detailText(), m.detailScroll))
		case scrTriage:
			b.WriteString(m.viewTriage())
		case scrSolve:
			b.WriteString(m.viewSolve())
		case scrStatus:
			b.WriteString(m.viewStatus())
		case scrDoctor:
			b.WriteString(m.viewScroll(m.doctor, m.doctorScroll))
		case scrAuth:
			b.WriteString(m.viewAuth())
		case scrAsk:
			b.WriteString(m.viewAsk())
		case scrHelp:
			b.WriteString(m.viewScroll(m.helpText, m.helpScroll))
		}
	}
	b.WriteByte('\n')
	help := m.helpLine()
	if m.screen == scrHome {
		help = centerLine(help, m.cols())
	}
	b.WriteString(styleHelp(help))
	b.WriteByte('\n')
	return b.String()
}

func (m *Model) writeNotices(b *strings.Builder) {
	for _, w := range m.warnings {
		b.WriteString(m.paintedBlock(w, warnText))
	}
	if m.err != "" {
		b.WriteString(m.paintedBlock(m.err, warnText))
	}
	if m.note != "" {
		paint := func(s string) string { return s }
		if strings.Contains(m.note, "Automatic draft") || strings.Contains(m.note, "can't suggest") {
			paint = hint
		}
		b.WriteString(m.paintedBlock(m.note, paint))
	}
}

func (m *Model) paintedBlock(text string, paint func(string) string) string {
	var b strings.Builder
	for _, line := range wrapBlock(text, m.cols()) {
		b.WriteString(paint(line))
		b.WriteByte('\n')
	}
	return b.String()
}

func (m *Model) viewHome() string {
	var b strings.Builder
	lines := strings.Split(HomeScreen(), "\n")
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(centerLine(line, m.cols()))
	}
	return b.String()
}

// centerLine pads a home-screen row so the anvil sits in the middle of the
// window. Colour codes are not counted as columns.
func centerLine(line string, width int) string {
	// Drop a hand-placed indent. Braille blanks in the anvil are not spaces.
	line = strings.TrimLeft(line, " ")
	n := runeLen(stripANSI(line))
	if width <= n || strings.TrimSpace(stripANSI(line)) == "" {
		return line
	}
	return strings.Repeat(" ", (width-n)/2) + line
}

func (m *Model) cols() int {
	if m.width <= 0 {
		return 80
	}
	if m.width > 200 {
		return 200
	}
	return m.width
}

func (m *Model) helpLine() string {
	var s string
	switch m.screen {
	case scrHome:
		s = "k ask  1 list  2 triage  3 show  4 solve  5 status  d doctor  q quit"
	case scrList:
		if m.filterOn {
			s = "left/right field  up/down value  enter apply  esc back"
		} else {
			s = "c category  p priority  f filter  d done  enter reply  esc back"
		}
	case scrDetail:
		s = "d done  s solve  u status  x clear  esc back  q quit"
	case scrTriage:
		if m.override {
			s = "left/right change  up/down row  enter save  esc cancel"
		} else {
			s = "a accept  o override  n skip  esc back  q quit"
		}
	case scrSolve:
		s = "e edit  y send  n do not send  x clear  esc back  q quit"
	case scrStatus:
		switch m.statusStep {
		case 1:
			s = "y set this status  n cancel  esc back"
		case 2:
			s = "y update the source too  n keep it local  esc cancel"
		default:
			s = "1 pending  2 needs-revision  3 completed  esc back  q quit"
		}
	case scrAuth:
		s = "enter saves the token  esc cancel  ctrl+c quits"
	case scrAsk:
		if m.askAnswer == "" {
			s = "type a question  enter asks  esc back"
		} else {
			s = "up/down scroll  n new question  esc back  q quit"
		}
	default:
		s = "up/down scroll  esc back  q quit"
	}
	return clipRunes(s, m.cols())
}

func (m *Model) viewList() string {
	var b strings.Builder
	vis := m.visible()
	fmt.Fprintf(&b, "requests %d%s\n", len(vis), arrangeLabel(m.arrange))
	b.WriteString(hint(sourceSummary(m.loaded(), m.warnings)))
	b.WriteByte('\n')
	b.WriteString(m.filterLine())
	b.WriteByte('\n')
	b.WriteString(hint(listHeader(m.cols())))
	b.WriteByte('\n')
	if len(vis) == 0 {
		b.WriteString("No requests matched.\n")
		return b.String()
	}
	m.pivot()
	end := m.top + m.page()
	if end > len(vis) {
		end = len(vis)
	}
	prev := ""
	for i := m.top; i < end; i++ {
		if label := m.groupLabel(vis[i]); label != "" && label != prev {
			b.WriteString(hint(label))
			b.WriteByte('\n')
			prev = label
		}
		if i == m.cursor {
			b.WriteString(option(">") + "\n")
			b.WriteString(m.selectedInfo(vis[i]))
			if vis[i].Mine && triage.IsText(vis[i]) {
				b.WriteString(hint("from you — no reply"))
				b.WriteByte('\n')
			} else if triage.IsText(vis[i]) {
				b.WriteString(hint("auto reply ready — enter"))
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteString(row(false, vis[i], m.nowAt(), m.cols()))
		b.WriteByte('\n')
	}
	return b.String()
}

func sourceSummary(items []model.Item, warns []string) string {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Source]++
	}
	var b strings.Builder
	for i, name := range []string{"jira", "asana", "gmail", "gchat"} {
		if i > 0 {
			b.WriteString("  ")
		}
		state := fmt.Sprintf("%d", counts[name])
		for _, w := range warns {
			if strings.HasPrefix(strings.ToLower(w), name) {
				state = "failed"
				break
			}
		}
		fmt.Fprintf(&b, "%s %s", name, state)
	}
	return b.String()
}

func (m *Model) filterLine() string {
	parts := []string{
		filterChoice("c", "category", show(m.filter.Category), m.filterOn && m.field == 3),
		filterChoice("p", "priority", show(m.filter.Priority), m.filterOn && m.field == 2),
		filterChoice("", "source", show(m.filter.Source), m.filterOn && m.field == 0),
		filterChoice("", "status", show(m.filter.Status), m.filterOn && m.field == 1),
	}
	return strings.Join(parts, "  ")
}

func filterChoice(key, word, value string, on bool) string {
	label := word + " " + value
	if on {
		label = active(label)
	}
	if key == "" {
		return label
	}
	return option(key) + " " + label
}

func (m *Model) selectedInfo(it model.Item) string {
	pri := it.Priority
	if pri == "" {
		pri = "unset"
	}
	cat := it.Category
	if cat == "" {
		cat = "unset"
	}
	lines := []string{
		"id " + it.ID,
		"title " + it.Title,
		"who " + whoLabel(it),
		"source " + it.Source,
		"priority " + pri,
		"category " + cat,
		"status " + string(it.Status),
		"age " + model.Age(it.CreatedAt, m.nowAt()),
	}
	if it.URL != "" {
		lines = append(lines, "link "+it.URL)
	}
	if body := strings.TrimSpace(it.Body); body != "" {
		lines = append(lines, body)
	}
	var b strings.Builder
	for _, line := range lines {
		for _, wrapped := range wrapBlock(line, m.cols()) {
			b.WriteString(hint(wrapped))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (m *Model) detailText() string {
	it := m.detail
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n", it.ID, it.Title)
	fmt.Fprintf(&b, "source %s\nrequester %s\nage %s\npriority %s\ncategory %s\nstatus %s",
		it.Source, orDash(whoLabel(it)), model.Age(it.CreatedAt, m.nowAt()), orDash(it.Priority), orDash(it.Category), orDash(string(it.Status)))
	if it.NativeStatus != "" {
		fmt.Fprintf(&b, " (source: %s)", it.NativeStatus)
	}
	b.WriteByte('\n')
	if it.URL != "" {
		fmt.Fprintf(&b, "link %s\n", it.URL)
	}
	b.WriteByte('\n')
	b.WriteString(it.Body)
	b.WriteString("\n\n-- thread --\n")
	if len(it.Thread) == 0 {
		b.WriteString("(no messages)\n")
	}
	for _, n := range it.Thread {
		when := ""
		if !n.At.IsZero() {
			when = n.At.UTC().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(&b, "[%s] %s\n%s\n\n", when, n.Author, n.Body)
	}
	return b.String()
}

func (m *Model) viewTriage() string {
	if m.qpos >= len(m.queue) {
		return "Triage caught up.\n"
	}
	it := m.queue[m.qpos]
	var b strings.Builder
	fmt.Fprintf(&b, "triage %d of %d\n%s\n%s\nrequester %s\n\n", m.qpos+1, len(m.queue), it.ID, it.Title, it.Requester)
	if m.override {
		pri := model.Priorities[m.priIdx]
		cat := model.Categories[m.catIdx]
		if m.overrideRow == 0 {
			fmt.Fprintf(&b, "priority  [%s]\ncategory   %s\n", pri, cat)
		} else {
			fmt.Fprintf(&b, "priority   %s\ncategory  [%s]\n", pri, cat)
		}
		return b.String()
	}
	if m.suggestion.Priority == "" {
		b.WriteString("No suggestion yet.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "suggested %s  %s\n%s\n", m.suggestion.Priority, m.suggestion.Category, m.suggestion.Reason)
	return b.String()
}

func (m *Model) viewSolve() string {
	it := m.detail
	var b strings.Builder
	fmt.Fprintf(&b, "reply %s\n%s\nfrom %s\n", it.ID, it.Title, orDash(it.Requester))
	if it.URL != "" {
		fmt.Fprintf(&b, "link %s\n", it.URL)
	}
	b.WriteByte('\n')
	body := strings.TrimSpace(it.Body)
	if body == "" && len(it.Thread) > 0 {
		body = strings.TrimSpace(it.Thread[len(it.Thread)-1].Body)
	}
	if body == "" {
		b.WriteString(hint("(this request has no description yet)"))
		b.WriteString("\n\n")
	} else {
		b.WriteString(clipRunes(strings.Join(strings.Fields(body), " "), m.cols()-2))
		b.WriteString("\n\n")
	}
	b.WriteString(hint("draft"))
	b.WriteString("\n\n")
	b.WriteString(m.viewScroll(m.draft, m.draftScroll))
	return b.String()
}

func (m *Model) viewStatus() string {
	var b strings.Builder
	fmt.Fprintf(&b, "status %s\nnow %s\n\n", m.detail.ID, orDash(string(m.detail.Status)))
	switch m.statusStep {
	case 0:
		b.WriteString(option("1  pending"))
		b.WriteByte('\n')
		b.WriteString(option("2  needs-revision"))
		b.WriteByte('\n')
		b.WriteString(option("3  completed"))
		b.WriteByte('\n')
	case 1:
		fmt.Fprintf(&b, "Set status to %s?\n", m.statusPick)
	default:
		fmt.Fprintf(&b, "Also update %s on %s?\n", m.detail.ID, m.detail.Source)
	}
	return b.String()
}

func (m *Model) viewAsk() string {
	var b strings.Builder
	b.WriteString("Ask Cursor\n\n")
	b.WriteString("Nothing is sent to Jira, Asana, Gmail, or Chat.\n\n")
	if m.askAnswer != "" {
		b.WriteString("you asked\n")
		b.WriteString(string(m.askBuf))
		b.WriteString("\n\n")
		b.WriteString(m.viewScroll(m.askAnswer, m.askScroll))
		return b.String()
	}
	q := string(m.askBuf)
	if q == "" {
		q = "(type a question, then enter)"
	}
	b.WriteString(q)
	b.WriteString("\n")
	return b.String()
}

func (m *Model) viewAuth() string {
	n := len(m.authBuf)
	stars := strings.Repeat("*", n)
	if n == 0 {
		stars = "(type, then enter)"
	}
	return "FoundryAI personal access token\n\n" + stars + "\n\nStored in the OS credential store. It is not shown and it is not written to disk.\n"
}

func (m *Model) viewScroll(body string, scroll int) string {
	lines := wrapBlock(body, m.cols())
	if scroll < 0 {
		scroll = 0
	}
	if scroll > len(lines) {
		scroll = len(lines)
	}
	end := scroll + m.page()
	if end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	for _, line := range lines[scroll:end] {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func wrapBlock(s string, width int) []string {
	if width < 20 {
		width = 20
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		out = append(out, wrapLine(line, width)...)
	}
	return out
}

func wrapLine(line string, width int) []string {
	if strings.HasPrefix(strings.TrimSpace(line), "http") {
		return []string{line}
	}
	r := []rune(line)
	if len(r) <= width {
		return []string{line}
	}
	var out []string
	for len(r) > width {
		cut := width
		if sp := lastSpace(r[:cut]); sp > width/2 {
			cut = sp
		}
		out = append(out, strings.TrimRight(string(r[:cut]), " "))
		r = []rune(strings.TrimLeft(string(r[cut:]), " "))
	}
	if len(r) > 0 {
		out = append(out, string(r))
	}
	return out
}

func lastSpace(r []rune) int {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' {
			return i
		}
	}
	return -1
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
