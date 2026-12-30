package tui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/run"
)

// ── Home screen ─────────────────────────────────────────────────────────────

// The home menu and the key each item stands for.
var menuItems = []struct{ label, key string }{
	{"New ticket", "n"}, {"Explore a repo", "L"}, {"Stage QA", "3"}, {"Docs", "4"}, {"Costs", "5"}, {"Archive", "6"}, {"Stats", "7"},
}

// boardWidth is the terminal width from which Home shows the ticket columns; below it, one list.
const boardWidth = 110

var boardCols = []struct {
	title string
	c     lipgloss.TerminalColor
}{{"TO DO", cDim}, {"RUNNING", cBlue}, {"NEEDS YOU", cOrange}, {"DONE", cGreen}}

// ticket is one card of Home: a change, or a ticket without one (change -1).
type ticket struct {
	id     string
	change int
}

// tickets are the cards of the Home board, by column. NEEDS YOU holds the stopped changes too.
func (m *model) tickets() [4][]ticket {
	var cols [4][]ticket
	for _, id := range m.newTickets() {
		cols[0] = append(cols[0], ticket{id, -1})
	}
	for col, gs := range map[int][]int{1: {1}, 2: {0, 2}, 3: {3}} {
		for _, g := range gs {
			for _, i := range m.shown(g) {
				cols[col] = append(cols[col], ticket{m.changes[i].st.Ticket, i})
			}
		}
	}
	return cols
}

// homeSel is the column and row of the selected card: the picked TO DO ticket, else the selected
// change, else the first card.
func (m *model) homeSel(cols [4][]ticket) (int, int) {
	for r, t := range cols[0] {
		if t.id == m.todo {
			return 0, r
		}
	}
	for col := 1; col < 4; col++ {
		for r, t := range cols[col] {
			if t.change == m.sel {
				return col, r
			}
		}
	}
	for _, col := range []int{2, 1, 0, 3} {
		if len(cols[col]) > 0 {
			return col, 0
		}
	}
	return 0, -1
}

func (m *model) pickTicket(t ticket) {
	if t.change < 0 {
		m.todo = t.id
		return
	}
	m.todo, m.sel = "", t.change
	m.focus()
	m.docs.idx, m.docs.scroll = 0, 0
}

// moveTicket moves dx columns (skipping empty ones) or dy cards. The narrow list is one column:
// the changes in their order, then the TO DO tickets.
func (m *model) moveTicket(dx, dy int) {
	cols := m.tickets()
	col, r := m.homeSel(cols)
	if r < 0 {
		return
	}
	if m.w < boardWidth {
		var all []ticket
		for i, c := range m.changes[:m.active()+len(m.shown(3))] {
			all = append(all, ticket{c.st.Ticket, i})
		}
		at := slices.Index(append(all, cols[0]...), cols[col][r])
		all = append(all, cols[0]...)
		m.pickTicket(all[max(0, min(at+dy, len(all)-1))])
		return
	}
	for next := col + dx; dx != 0 && next >= 0 && next < 4; next += dx {
		if len(cols[next]) > 0 {
			col = next
			break
		}
	}
	m.pickTicket(cols[col][max(0, min(r+dy, len(cols[col])-1))])
}

// homeKey moves on the board or in the menu (tab switches), and opens what is selected.
func (m *model) homeKey(k string) (tea.Cmd, bool) {
	cols := m.tickets()
	col, r := m.homeSel(cols)
	switch k {
	case "tab":
		m.homeMenu = !m.homeMenu
	case "up", "k", "down", "j":
		d := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1}[k]
		if m.homeMenu {
			m.menu = max(0, min(m.menu+d, len(menuItems)-1))
		} else {
			m.moveTicket(0, d)
		}
	case "left", "h", "right", "l":
		if !m.homeMenu {
			m.moveTicket(map[string]int{"left": -1, "h": -1, "right": 1, "l": 1}[k], 0)
		}
	case "enter":
		if m.homeMenu {
			return m.key(menuItems[m.menu].key), true
		}
		if r < 0 {
			break
		}
		if col == 0 { // the start dialog with this ticket picked: a second enter starts it
			m.modal = &modal{kind: "start", list: append([]string{"+ new ticket"}, m.newTickets()...), pick: r + 1}
			break
		}
		m.pickTicket(cols[col][r])
		m.screen = 1
		if col == 3 {
			m.screen = 4 // a done change: the archive
		}
	case "v":
		return nil, col == 0 // a TO DO ticket has nothing to accept
	default:
		return nil, false
	}
	return nil, true
}

// homeView: the tickets and the latest events on the left; the menu, today's spend and the
// sandboxes on the right.
func (m *model) homeView(w, h int) []string {
	rw := 47
	if w < 110 {
		rw = 34
	}
	lw := w - rw - 1
	l, r := m.homeLeft(lw, h), m.homeRight(rw)
	out := make([]string, h)
	for i := range out {
		var a, b string
		if i < len(l) {
			a = l[i]
		}
		if i < len(r) {
			b = r[i]
		}
		out[i] = fit(a, lw) + fg(cRule, "│") + fit(b, rw)
	}
	return out
}

func (m *model) homeLeft(w, h int) []string {
	n, r, d := len(m.shown(0)), len(m.shown(1)), len(m.shown(3))
	head := "Nothing needs you."
	switch {
	case n == 1:
		head = "1 change needs you."
	case n > 1:
		head = fmt.Sprintf("%d changes need you.", n)
	}
	lines := []string{"", "  " + bold(head) + "  " + fg(cDim, fmt.Sprintf("%d running · %d done today", r, d)), ""}

	cols := m.tickets()
	col, at := m.homeSel(cols)
	var sel ticket
	if at >= 0 && !m.homeMenu {
		sel = cols[col][at]
	}
	const events = 3
	room := max(h-len(lines)-events-2, 0) // for the tickets: minus the ACTIVITY block
	if at < 0 {
		lines = append(lines, "  "+fg(cDim, "No tickets yet. Write a new ticket from the menu."), "")
	} else if m.w >= boardWidth {
		lines = append(lines, m.board(cols, sel, col, at, w, room)...)
	} else {
		lines = append(lines, m.ticketList(cols[0], sel, w, room)...)
	}
	lines = append(lines, sec("ACTIVITY", "", w, cDim))
	return append(lines, m.activity(w, min(events, h-len(lines)))...)
}

// board is the TICKETS columns. The column col0 scrolls to keep its row at (the selected one) in view.
func (m *model) board(cols [4][]ticket, sel ticket, col0, at, w, h int) []string {
	const cardH = 6 // five lines and a gap
	cw := (w - 1) / len(cols)
	fitN := max((h-4)/cardH, 1)
	out := []string{sec("TICKETS", "", w, cDim)}
	var blocks [4][]string
	height := 0
	for col, ts := range cols {
		bc := boardCols[col]
		b := []string{"   " + fg(bc.c, bc.title) + " " + fg(cDim, strconv.Itoa(len(ts))), "   " + fg(cRule, strings.Repeat("─", cw-4))}
		from := 0
		if col == col0 {
			from = max(at-fitN+1, 0)
		}
		to := min(from+fitN, len(ts))
		for _, t := range ts[from:to] {
			b = append(b, m.ticketCard(t, t == sel, cw)...)
			b = append(b, "")
		}
		if more := len(ts) - (to - from); more > 0 {
			b = append(b, "   "+fg(cDim, fmt.Sprintf("+%d more", more)))
		}
		blocks[col] = b
		height = max(height, len(b))
	}
	for i := range height {
		line := ""
		for _, b := range blocks {
			s := ""
			if i < len(b) {
				s = b[i]
			}
			line += fit(s, cw)
		}
		out = append(out, line)
	}
	return append(out, "")
}

// ticketInfo is the title and the repos from tickets/<id>.md.
func (m *model) ticketInfo(id string) (title string, repos []string) {
	b, _ := os.ReadFile(filepath.Join(m.f.Dir, "tickets", id+".md"))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Title:"); ok {
			title = clean(v, 80)
			break
		}
	}
	return title, run.TicketRepos(string(b))
}

// ticketCard is five lines: Id, title, repos, what it waits for, age.
func (m *model) ticketCard(t ticket, sel bool, w int) []string {
	title, repos := m.ticketInfo(t.id)
	sym, lab, when := "○", "not started", ""
	var sc, lc lipgloss.TerminalColor = cDim, cDim
	if t.change >= 0 {
		c := &m.changes[t.change]
		sym, sc = m.markOf(c)
		lab, lc = m.label(c)
		lab = strings.Replace(lab, "round ", "r", 1) // the card is narrow
		title = cmp.Or(title, c.st.Change)
		repos, when = c.st.Repos, age(c.st.Updated)
		if groupOf(c.st) == 3 {
			when = money(c.st.CostUSD, c.st.Credits) + " · " + when
		}
	}
	var out []string
	for _, s := range []string{
		bold(clean(t.id, 20)), cmp.Or(title, "(no title)"), fg(cDim, clean(shortRepos(repos), 80)),
		fg(sc, sym) + " " + fg(lc, lab), fg(cDim, when),
	} {
		out = append(out, row(s, w, sel, sc))
	}
	return out
}

// ticketList is the narrow Home: the changes by group, then the TO DO tickets, scrolled to sel.
func (m *model) ticketList(todo []ticket, sel ticket, w, h int) []string {
	var out []string
	last := 0 // the last line of the selected entry
	for g, gr := range groups {
		idx := m.shown(g)
		if len(idx) == 0 {
			continue
		}
		out = append(out, sec(gr.title, strconv.Itoa(len(idx)), w, gr.c))
		for _, i := range idx {
			on := sel == ticket{m.changes[i].st.Ticket, i}
			out = append(out, m.homeRows(i, w, on)...)
			if on {
				last = len(out)
			}
		}
		out = append(out, "")
	}
	if len(todo) > 0 {
		out = append(out, sec("TO DO", strconv.Itoa(len(todo)), w, cDim))
		for _, t := range todo {
			title, repos := m.ticketInfo(t.id)
			out = append(out, row(lr(fmt.Sprintf("○ %-6s %s", clean(t.id, 20), title), fg(cDim, clean(shortRepos(repos), 30)), w-4), w, t == sel, cDim))
			if t == sel {
				last = len(out)
			}
		}
		out = append(out, "")
	}
	from := max(min(last, len(out))-h, 0)
	return out[from:min(from+h, len(out))]
}

// homeRows is one change: name, ticket, repos, age; then what it waits for and a mini pipeline.
// A done change takes one line.
func (m *model) homeRows(i, w int, sel bool) []string {
	c := &m.changes[i]
	sym, sc := m.markOf(c)
	lab, lc := m.label(c)
	name := fg(sc, sym) + " " + fmt.Sprintf("%-17s ", c.st.Change)
	if groupOf(c.st) == 3 {
		right := fg(cDim, money(c.st.CostUSD, c.st.Credits)) + "  " + age(c.st.Updated)
		return []string{row(lr(name+fg(cDim, c.st.Ticket+" · "+lab), right, w-4), w, sel, sc)}
	}
	return []string{
		row(lr(name+fg(cDim, c.st.Ticket+" · "+shortRepos(c.st.Repos)), age(c.st.Updated), w-4), w, sel, sc),
		row(lr("  "+fg(lc, lab), m.miniPipe(c), w-4), w, sel, sc),
	}
}

// miniPipe is one mark per step: ✓ ✓ ✓ ✓ ⚠ ○.
func (m *model) miniPipe(c *change) string {
	var out []string
	for _, k := range m.cards(c) {
		s := symOf(k.state)
		if k.state == "running" {
			s = m.spin()
		}
		out = append(out, fg(colorOf(k.state), s))
	}
	return strings.Join(out, " ")
}

// activity is the latest n events of all changes, newest first.
func (m *model) activity(w, n int) []string {
	type ev struct {
		change string
		e      event
	}
	var all []ev
	for _, c := range m.changes {
		for _, e := range c.events {
			all = append(all, ev{c.st.Change, e})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].e.TS.After(all[j].e.TS) })
	var out []string
	for _, a := range all[:max(0, min(n, len(all)))] {
		out = append(out, fit("   "+fg(cDim, fmt.Sprintf("%-5s", age(a.e.TS)))+" "+fmt.Sprintf("%-16s ", clean(a.change, 16))+
			fg(eventColor(a.e), clean(eventText(a.e), 300)), w))
	}
	if len(all) == 0 && n > 0 {
		out = []string{"   " + fg(cDim, "nothing yet")}
	}
	return out
}

func (m *model) homeRight(w int) []string {
	lines := []string{"", "", "", sec("MENU", "", w, cDim)}
	for i, it := range menuItems {
		mark := "  "
		if i == m.menu {
			mark = fg(cBlue, "▸") + " "
		}
		lines = append(lines, row(mark+it.label, w, i == m.menu && m.homeMenu, cBlue))
	}
	usd, cr := m.today()
	bw := max(min(14, w-27), 4)
	disk := fg(cDim, "unknown")
	if d := m.freeDisk(); d >= 0 {
		disk = diskText(d)
	}
	lines = append(lines, "", sec("TODAY", "", w, cDim),
		"   "+fg(cDim, "spend    ")+fit(fmt.Sprintf("$%.2f", usd), 8)+meter(usd, m.f.Budget.ChangeUSD, bw)+fg(cDim, fmt.Sprintf(" $%.0f", m.f.Budget.ChangeUSD)),
		"   "+fg(cDim, "credits  ")+fit(fmt.Sprintf("%.1f", cr), 8)+meter(cr, m.f.Budget.ChangeCredits, bw)+fg(cDim, fmt.Sprintf(" %.0f", m.f.Budget.ChangeCredits)),
		"   "+fg(cDim, "disk     ")+disk,
		"", sec("SANDBOXES", "", w, cDim))
	for _, r := range m.sandboxRows() {
		lines = append(lines, "   "+r)
	}
	return lines
}

// meter is a thin bar of w cells: v of top, green (amber past 80%) on the soft rule color.
func meter(v, top float64, w int) string {
	if top <= 0 {
		return fg(cRule, strings.Repeat("━", w))
	}
	n := min(int(v/top*float64(w)+0.5), w)
	if v > 0 {
		n = max(n, 1)
	}
	var c lipgloss.TerminalColor = cGreen
	if v > top*0.8 {
		c = cOrange
	}
	return fg(c, strings.Repeat("━", n)) + fg(cRule, strings.Repeat("━", w-n))
}
