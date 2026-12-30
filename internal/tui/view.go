package tui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
	"ai-factorio/internal/sandbox"
)

var (
	// The DARK and LIGHT palettes of the design. Light or Dark: from the terminal background, or factory.yaml theme:.
	cGreen  = lipgloss.AdaptiveColor{Light: "#1a7f37", Dark: "#7ad48a"}
	cBlue   = lipgloss.AdaptiveColor{Light: "#0550ae", Dark: "#79c0ff"}
	cOrange = lipgloss.AdaptiveColor{Light: "#9a6700", Dark: "#f2b25c"} // amber: needs you
	cPurple = lipgloss.AdaptiveColor{Light: "#6639ba", Dark: "#d2a8ff"} // you act
	cDim    = lipgloss.AdaptiveColor{Light: "#656d76", Dark: "#7d8590"}
	cRed    = lipgloss.AdaptiveColor{Light: "#b42318", Dark: "#ff7b72"} // the disk is almost full
	cRule   = lipgloss.AdaptiveColor{Light: "#dde1e6", Dark: "#30363d"} // borders, rules, separators: softer than dim text
	cBold   = lipgloss.AdaptiveColor{Light: "#1b1f24", Dark: "#ffffff"}
	cSelBg  = lipgloss.AdaptiveColor{Light: "#e9f1fb", Dark: "#2b3240"} // the selected row
	cSelFg  = lipgloss.AdaptiveColor{Light: "#0b2f5c", Dark: "#ffffff"}
	cTabBg  = lipgloss.AdaptiveColor{Light: "#24292f", Dark: "#2b3240"} // the active tab
	cYaBg   = lipgloss.AdaptiveColor{Light: "#fbeac0", Dark: "#3a2a12"} // the needs-you badge
	cYaFg   = lipgloss.AdaptiveColor{Light: "#6f4400", Dark: "#f2b25c"}

	ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][0-9A-B]|\x1b[=>]`)

	spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
)

func (m *model) spin() string { return spinFrames[m.frame%len(spinFrames)] }

// ── Text helpers (from hf) ──────────────────────────────────────────────────

func fg(c lipgloss.TerminalColor, s string) string {
	return lipgloss.NewStyle().Foreground(c).Render(s)
}

func bold(s string) string { return lipgloss.NewStyle().Foreground(cBold).Bold(true).Render(s) }

// onSel paints s in color c on the selected-row background.
func onSel(c lipgloss.TerminalColor, s string) string {
	return lipgloss.NewStyle().Foreground(c).Background(cSelBg).Render(s)
}

// badge is the amber needs-you label, or the selected rail step that needs you.
// onSelRow puts the selected-row background under text that has its own colors: each reset turns it on again.
func onSelRow(s string) string {
	on, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(cSelFg).Background(cSelBg).Render("x"), "x")
	if on == "" { // no colors (tests, NO_COLOR)
		return s
	}
	return on + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on) + "\x1b[0m"
}

func badge(s string) string {
	return lipgloss.NewStyle().Foreground(cYaFg).Background(cYaBg).Bold(true).Render(s)
}

func hrule(w int) string { return fg(cRule, strings.Repeat("─", max(w, 0))) }

// sec is a section title: "  NEEDS YOU ─────── 1", the title in its color, the rule soft, then the count.
func sec(title, count string, w int, c lipgloss.TerminalColor) string {
	head := "  " + fg(c, title) + " "
	tail := ""
	if count != "" {
		tail = " " + fg(cDim, count)
	}
	return head + hrule(w-lipgloss.Width(head)-lipgloss.Width(tail)-1) + tail
}

// age is rel without "ago": 2m, 3h, 2d.
func age(t time.Time) string {
	s := strings.TrimSuffix(rel(t), " ago")
	if s == "just now" {
		return "now"
	}
	return s
}

// lr puts right at the end of a line of w cells, after left (cut when both do not fit).
func lr(left, right string, w int) string {
	return fit(left, max(w-lipgloss.Width(right), 0)) + right
}

func stripANSI(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// clean makes untrusted text safe to show: one line, no control characters, cut to n runes.
func clean(s string, n int) string {
	s = strings.Join(strings.Fields(stripANSI(strings.NewReplacer("\n", " ", "\t", " ").Replace(s))), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// fit cuts s to n cells (ANSI aware, never wraps) and pads it with spaces to exactly n.
func fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = strings.NewReplacer("\n", " ", "\t", " ", "\r", "").Replace(s)
	if lipgloss.Width(s) > n {
		s = lipgloss.NewStyle().MaxWidth(n).Render(s)
	}
	for lipgloss.Width(s) > n {
		r := []rune(stripANSI(s))
		if len(r) == 0 {
			break
		}
		s = string(r[:len(r)-1])
	}
	if w := lipgloss.Width(s); w < n {
		s += strings.Repeat(" ", n-w)
	}
	return s
}

// box draws a w x h box with an optional title.
func box(title string, lines []string, w, h int, c lipgloss.TerminalColor) string {
	if w < 4 || h < 2 {
		return ""
	}
	t := "┌"
	if title != "" {
		t = "┌ " + title + " "
	}
	if lipgloss.Width(t) > w-1 {
		t = strings.TrimRight(fit(t, w-1), " ")
	}
	out := []string{fg(c, t+strings.Repeat("─", w-1-lipgloss.Width(t))+"┐")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, fg(c, "│")+fit(l, w-2)+fg(c, "│"))
	}
	out = append(out, fg(c, "└"+strings.Repeat("─", w-2)+"┘"))
	return strings.Join(out, "\n")
}

// wrapLines wraps text that has line breaks (questions, feedback): each line on its own, at most max lines.
func wrapLines(s string, n, max int) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = clean(l, 1000); l != "" {
			out = append(out, wrap(l, n, max)...)
		}
	}
	if len(out) > max {
		out = out[:max]
		out[max-1] = strings.TrimRight(fit(out[max-1], n-1), " ") + "…"
	}
	return out
}

// wrap breaks s into at most max lines of n runes (cut with … when it does not fit).
func wrap(s string, n, max int) []string {
	r := []rune(s)
	var out []string
	for len(r) > 0 && len(out) < max && n > 0 {
		k := min(n, len(r))
		if k < len(r) {
			head := string(r[:k])
			if sp := strings.LastIndex(head, " "); sp >= 0 && len([]rune(head[:sp])) > n/2 { // sp counts bytes
				k = len([]rune(head[:sp]))
			}
		}
		out = append(out, strings.TrimSpace(string(r[:k])))
		r = []rune(strings.TrimSpace(string(r[k:])))
	}
	if len(r) > 0 && len(out) > 0 {
		out[len(out)-1] = strings.TrimRight(fit(out[len(out)-1], n-1), " ") + "…"
	}
	return out
}

func hardWrap(s string, n int) []string {
	r := []rune(s)
	if n < 1 || len(r) <= n {
		return []string{s}
	}
	var out []string
	for len(r) > n {
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	return append(out, string(r))
}

// exactly forces exactly h lines of width w.
func exactly(s string, w, h int) []string {
	l := strings.Split(s, "\n")
	if len(l) > h {
		l = l[:h]
	}
	for len(l) < h {
		l = append(l, "")
	}
	for i := range l {
		l[i] = fit(l[i], w)
	}
	return l
}

// window shows h lines of lines, keeping lines [from,to) in view.
func window(lines []string, from, to, h int) []string {
	if len(lines) <= h {
		return lines
	}
	top := max(0, min(to-h, len(lines)-h))
	if from < top {
		top = from
	}
	return lines[top : top+h]
}

func rel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := nowFn().Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func shortDur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

func shortRepo(r string) string { return strings.TrimPrefix(r, "dwizard-") }

func symOf(state string) string {
	return map[string]string{"pass": "✓", "fail": "⚠", "running": "⠹", "pending": "○"}[state]
}

func colorOf(state string) lipgloss.TerminalColor {
	return map[string]lipgloss.TerminalColor{"pass": cGreen, "fail": cOrange, "running": cBlue, "pending": cDim}[state]
}

// ── Change rows ─────────────────────────────────────────────────────────────

// curStep is the step a change is at: the last step that started.
func curStep(c *change) (string, time.Time) {
	for i := len(c.events) - 1; i >= 0; i-- {
		if e := c.events[i]; (e.Event == "start" || e.Event == "queue") && e.Step != "" {
			return e.Step, e.TS
		}
	}
	return "-", time.Time{}
}

func (m *model) stepAt(c *change) string {
	if p := m.pipe(c); c.st.Cursor < len(p.Units) {
		var ids []string
		for _, s := range p.Units[c.st.Cursor] {
			ids = append(ids, s.ID)
		}
		return strings.Join(ids, "+")
	}
	return "end"
}

// label is the short second line of a change row: what it waits for or does now, and its color.
// No keys here: they are only in the footer.
func (m *model) label(c *change) (string, lipgloss.TerminalColor) {
	st := c.st
	if s := m.prs[st.Change]; s != "" && st.Status != "running" {
		if s == "merged" {
			return "PR merged on GitHub", cGreen
		}
		return "PR closed on GitHub", cOrange
	}
	switch st.Status {
	case "waiting":
		switch st.Waiting {
		case "approve":
			return "approve the intake", cPurple
		case "human":
			return "merge the PR", cGreen
		case "gone":
			return "runner gone at " + m.stepAt(c), cOrange
		}
		return m.stuck(c), cOrange
	case "running":
		return runningAt(c), cBlue
	case "stopped":
		return "stopped at " + m.stepAt(c), cOrange
	}
	for _, r := range st.Repos {
		if n := st.PR[r]; n > 0 {
			if st.Size == config.Review {
				return fmt.Sprintf("reviewed PR #%d", n), cGreen
			}
			return fmt.Sprintf("PR #%d merged", n), cGreen
		}
	}
	return "done", cGreen
}

// stuck is the step that stopped the change and its verdict ("qa not-verified"), else where it waits.
func (m *model) stuck(c *change) string {
	for _, k := range m.cards(c) {
		if k.unit == c.st.Cursor && k.state == "fail" {
			if r, ok := c.res[cj.Name(k.step.ID, focusRepo(c, k))]; ok {
				return k.step.ID + " " + r.Verdict
			}
			return k.step.ID + " failed"
		}
	}
	return c.st.Waiting + " at " + m.stepAt(c)
}

// runningAt is the step a running change is at and its round: "apply · round 2".
func runningAt(c *change) string {
	for i := len(c.events) - 1; i >= 0; i-- {
		if e := c.events[i]; e.Event == "start" && e.Step != "" {
			return fmt.Sprintf("%s · round %d", e.Step, max(e.Round, 1))
		} else if e.Event == "queue" {
			return e.Step + " · waiting for a slot"
		}
	}
	return "starting"
}

func (m *model) markOf(c *change) (string, lipgloss.TerminalColor) {
	switch {
	case m.prs[c.st.Change] == "merged" && c.st.Status != "running":
		return "✓", cGreen
	case c.st.Status == "running":
		return m.spin(), cBlue
	case c.st.Status == "done":
		return "✓", cGreen
	case c.st.Waiting == "approve":
		return "?", cPurple
	case c.st.Waiting == "human":
		return "✓", cGreen
	case c.st.Status == "waiting" || c.st.Status == "stopped":
		return "⚠", cOrange
	}
	return "○", cDim
}

// groups are the sections of the change lists, by groupOf. Done ones show only from the last 24 h.
var groups = []struct {
	title string
	c     lipgloss.TerminalColor
}{{"NEEDS YOU", cOrange}, {"RUNNING", cBlue}, {"STOPPED", cOrange}, {"DONE TODAY", cGreen}}

// doneToday: updated since local midnight (not a rolling 24 h, which keeps last evening's work).
func doneToday(t time.Time) bool {
	n := nowFn()
	y, mo, d := n.Date()
	return !t.Before(time.Date(y, mo, d, 0, 0, 0, 0, n.Location()))
}

// shown are the indices of the changes in group g that the lists show. Done ones sort newest first
// (reload), so the done ones shown are the first of the done section.
func (m *model) shown(g int) []int {
	var idx []int
	for i := range m.changes {
		if st := m.changes[i].st; groupOf(st) == g && (g < 3 || doneToday(st.Updated)) {
			idx = append(idx, i)
		}
	}
	return idx
}

// row is a change line of w cells: 3 cells of margin (" ▌ " when selected, in the color c), then text.
func row(text string, w int, sel bool, c lipgloss.TerminalColor) string {
	if sel {
		return onSel(cSelFg, " ") + onSel(c, "▌") + onSelRow(fit(" "+text, w-2))
	}
	return "   " + fit(text, w-3)
}

// changeLines is the grouped list of the board; it returns the lines and the line range of the selected change.
func (m *model) changeLines(w int) (lines []string, from, to int) {
	for g, gr := range groups {
		idx := m.shown(g)
		if len(idx) == 0 {
			continue
		}
		lines = append(lines, "", sec(gr.title, strconv.Itoa(len(idx)), w, gr.c))
		for _, i := range idx {
			c := &m.changes[i]
			sym, sc := m.markOf(c)
			lab, lc := m.label(c)
			if n := len(openItems(c)); n > 0 {
				lab += fmt.Sprintf(" · %d on PR", n)
			}
			sel := i == m.sel && g < 3
			if sel {
				from = len(lines)
			}
			lines = append(lines, row(lr(fg(sc, sym)+" "+c.st.Change, fg(cDim, age(c.st.Updated)), w-4), w, sel, sc))
			if repos := shortRepos(c.st.Repos); lipgloss.Width(repos+" · "+lab) <= w-5 {
				lines = append(lines, row("  "+fg(cDim, repos+" · ")+fg(lc, lab), w, sel, sc))
			} else { // too long for one line: repos, then the label
				lines = append(lines, row("  "+fg(cDim, repos), w, sel, sc), row("  "+fg(lc, lab), w, sel, sc))
			}
			if sel {
				to = len(lines)
			}
		}
	}
	return
}

func shortRepos(rs []string) string {
	var out []string
	for _, r := range rs {
		out = append(out, shortRepo(r))
	}
	return strings.Join(out, ", ")
}

// ── Sandboxes ───────────────────────────────────────────────────────────────

// sandboxRows says in words what each sandbox does: idle, working · <change>, stopped.
func (m *model) sandboxRows() []string {
	var rows []string
	for _, k := range []string{"thinker", "builder", "checker", "lab"} {
		var users []string
		for i := range m.changes {
			c := &m.changes[i]
			p := m.pipe(c)
			if c.st.Status != "running" || c.st.Cursor >= len(p.Units) || c.st.Mode != "" && c.st.Mode != m.f.ModeName {
				continue // a change of another mode works in that mode's sandboxes
			}
			for _, s := range p.Units[c.st.Cursor] {
				if s.Sandbox == k && !slices.Contains(users, c.st.Change) {
					users = append(users, c.st.Change)
				}
			}
		}
		if k == "lab" && sandbox.LabBusy(m.f.Dir) {
			users = append(users, "lab session")
		}
		if k == "thinker" {
			ss, _ := sandbox.ListExplore(m.f.Dir)
			for _, s := range ss {
				if sandbox.LockHeld(m.f.Dir, s.N) {
					users = append(users, fmt.Sprintf("explore %d", s.N))
				}
			}
		}
		st := m.sbx[sandbox.NamePrefix+k]
		icon, ic, word := "○", lipgloss.TerminalColor(cDim), fg(cDim, "unknown")
		switch {
		case len(users) > 0:
			icon, ic, word = "●", cBlue, "working · "+strings.Join(users, ", ")
		case !m.sbxOK:
		case st == "running":
			icon, ic, word = "●", cGreen, fg(cDim, "idle")
		case st == "":
			word = fg(cDim, "not created")
		default:
			word = fg(cDim, st)
		}
		rows = append(rows, fg(ic, icon)+" "+fmt.Sprintf("%-9s ", k)+word)
	}
	return rows
}

// sbxText is the sandboxes in the footer: how many of the 4 exist.
func (m *model) sbxText() string {
	if !m.sbxOK {
		return "sbx ?"
	}
	n := 0
	for _, k := range []string{"thinker", "builder", "checker", "lab"} {
		if m.sbx[sandbox.NamePrefix+k] != "" {
			n++
		}
	}
	return fmt.Sprintf("sbx %d/4", n)
}

// ── Header and footer ───────────────────────────────────────────────────────

func (m *model) header(w int) string {
	var n, r, d int
	for _, c := range m.changes {
		switch groupOf(c.st) {
		case 0:
			n++
		case 1:
			r++
		case 3:
			if doneToday(c.st.Updated) {
				d++
			}
		}
	}
	dimIf := func(v int, col lipgloss.TerminalColor, s string) string {
		if v == 0 {
			col = cDim
		}
		return fg(col, s)
	}
	var names []string
	for i, t := range tabs {
		n := strconv.Itoa(i + 1)
		if t.screen == m.screen {
			names = append(names, lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(cTabBg).Bold(true).Render(" "+n+" "+t.name+" "))
		} else {
			names = append(names, " "+fg(cDim, n)+" "+t.name+" ")
		}
	}
	brand := bold("ai-factorio")
	if m.f.ModeName != "" {
		brand += fg(cDim, " · "+m.f.ModeName)
	}
	left := " " + brand + "   " + strings.Join(names, " ")
	need := dimIf(0, cDim, fmt.Sprintf("▲ %d needs you", n))
	if n > 0 {
		need = badge(fmt.Sprintf(" ▲ %d needs you ", n))
	}
	right := need + "   " + dimIf(r, cBlue, fmt.Sprintf("%s %d running", m.spin(), r)) + "   " + dimIf(d, cGreen, fmt.Sprintf("✓ %d done", d)) + " "
	if lipgloss.Width(left)+lipgloss.Width(right) > w { // narrow: the counts only
		right = dimIf(n, cOrange, fmt.Sprintf("▲ %d", n)) + "  " + dimIf(r, cBlue, fmt.Sprintf("%s %d", m.spin(), r)) + "  " + dimIf(d, cGreen, fmt.Sprintf("✓ %d", d)) + " "
	}
	if lipgloss.Width(left)+lipgloss.Width(right) > w { // narrower: the tabs without the name of the program
		left = strings.Join(names, "")
	}
	return lr(left, right, w)
}

// footerKeys: the keys that work for what is selected, most useful first. "·" separates groups.
func (m *model) footerKeys() []string {
	switch {
	case m.lv != nil:
		return []string{"esc back to dashboard", "↑↓ scroll", "space/b page", "g/G top/bottom", "f follow", "o open all", "w raw"}
	case m.modal != nil && m.modal.kind == "repos":
		return []string{"type: filter", "↑↓ move", "space select", "enter start", "esc cancel"}
	case m.modal != nil && (m.modal.kind == "rerun" || m.modal.kind == "start" || m.modal.kind == "explore" || m.modal.kind == "mode"):
		k := []string{"↑↓ pick", "enter " + map[string]string{"rerun": "rerun", "start": "start/edit", "explore": "resume", "mode": "switch"}[m.modal.kind], "esc cancel"}
		if m.modal.kind == "start" {
			k = append(k, "e edit")
		}
		return k
	case m.modal != nil && m.modal.kind == "inbox":
		return []string{"space choose", "f fix", "p reply", "x ignore", "esc close"}
	case m.modal != nil:
		return []string{"enter send", "esc cancel"}
	case m.help:
		return []string{"any key closes"}
	}
	switch m.screen {
	case 0:
		if m.homeMenu {
			return []string{"enter select", "↑↓ move", "tab tickets"}
		}
		k := []string{"enter open"}
		cols := m.tickets()
		if col, r := m.homeSel(cols); col == 0 && r >= 0 {
			k[0] = "enter start"
		} else if c := m.curChange(); c != nil {
			if kd, ok := m.selCard(c); ok && m.canAccept(c, kd) {
				k = append(k, "v accept")
			}
		}
		k = append(k, "n new ticket", "tab menu", "↑↓ ticket")
		if m.w >= boardWidth {
			k = append(k, "←→ column")
		}
		return k
	case stageScreen:
		return m.stageFooter()
	case 2:
		return []string{"↑↓ scroll", "space/b page", "←→ file", "[ ] change", "enter pager", "e editor", "n new ticket"}
	case 3:
		return []string{"↑↓ change", "n new ticket"}
	case 5:
		return []string{"↑↓ scroll", "space/b page", "1 home"}
	case 4:
		return []string{"↑↓ change", "enter docs", "o PR", "1 home"}
	}
	var k []string
	if c := m.curChange(); c != nil && groupOf(c.st) < 3 {
		if k = m.actions(c, true); len(k) > 0 {
			k = append(k, "·")
		}
		if m.active() > 1 {
			k = append(k, "↑↓ change")
		}
		k = append(k, "←→ step", "t pane", "enter "+map[bool]string{true: "docs", false: "log"}[m.pane == 2])
	}
	return append(k, "n new ticket", "L explore")
}

// actions are the keys that change something for the selected change and card. The long labels
// make the sentence under a stop reason (sentence), so they read as plain words.
func (m *model) actions(c *change, short bool) []string {
	var k []string
	kd, ok := m.selCard(c)
	pick := func(s, l string) string {
		if short {
			return s
		}
		return l
	}
	switch {
	case c.st.Waiting == "approve":
		k = append(k, pick("a approve", "a approve it, with an optional note"))
	case c.st.Status == "running":
		k = append(k, "x stop")
	}
	if ok && m.canAccept(c, kd) {
		k = append(k, pick("v accept", "v accept "+kd.step.ID+" as pass"))
	}
	if c.st.Status == "waiting" || c.st.Status == "stopped" {
		if c.st.Waiting == "human" {
			k = append(k, pick("A merged", "A mark it merged"))
		} else if c.st.Waiting != "approve" {
			k = append(k, pick("A answer", "A answer the agent and rerun"))
		}
	}
	if c.st.Status != "running" && c.st.Status != "done" {
		k = append(k, pick("r rerun", "r rerun from a step"))
	}
	if len(openItems(c)) > 0 {
		k = append([]string{pick("i inbox", "i read what is new on the PR")}, k...)
	}
	if len(c.st.PR) > 0 {
		k = append(k, pick("o PR", "o open the PR"))
	}
	if m.finishWhy(c) != "" {
		k = append([]string{pick("F finish", "F finish the change")}, k...)
	}
	return k
}

// finishWhy is the reason `F` records, "" when the change cannot be finished by hand. A review
// (D46) can always be: its PR is someone else's and may stay open long after you read the verdict.
func (m *model) finishWhy(c *change) string {
	switch s := m.prs[c.st.Change]; {
	case c.st.Status == "running":
	case s != "":
		return "PR " + s + " on GitHub"
	case c.st.Size == config.Review && c.st.Status != "done":
		return "review closed by hand"
	}
	return ""
}

// sentence says in words what the user can do, from up to 3 action items: "Accept it, answer the
// agent and rerun, or rerun from a step." Keys are only in the footer.
func sentence(items []string) string {
	var ws []string
	for _, it := range items {
		if _, l, ok := strings.Cut(it, " "); ok && len(ws) < 3 {
			ws = append(ws, l)
		}
	}
	switch len(ws) {
	case 0:
		return ""
	case 1:
	case 2:
		ws = []string{ws[0] + " or " + ws[1]}
	default:
		ws[len(ws)-1] = "or " + ws[len(ws)-1]
	}
	s := strings.Join(ws, ", ")
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func (m *model) footer(w int) string {
	switch {
	case m.ask == "stop":
		if c := m.curChange(); c != nil {
			return fg(cOrange, fit(" Stop "+c.st.Change+"? This kills the running step now. r (rerun) continues later.  [y] stop  any other key: no", w))
		}
	case m.ask == "stagestop":
		return fg(cOrange, fit(" Stop the check of "+m.stage.sel+"? enter runs it again later.  [y] stop  any other key: no", w))
	case m.ask == "stageskip":
		return fg(cOrange, fit(" Take "+strings.Join(m.stageTargets(), ", ")+" out of the list without a check? + adds it again.  [y] skip  any other key: no", w))
	case m.ask == "prune":
		return fg(cOrange, fit(" Prune docker in this store's sandboxes? Unused images and volumes go; a running step keeps its own.  [y] prune  any other key: no", w))
	case m.ask == "rmsbx":
		return fg(cOrange, fit(" Remove this store's sandboxes to free the disk? Uncommitted work in their clones is lost; the next step makes new ones.  [y] remove  other key: no", w))
	case m.flash != "" && nowFn().Sub(m.flashAt) < 6*time.Second:
		if m.flashBad {
			return fg(cOrange, fit(" ! "+m.flash, w))
		}
		return fg(cGreen, fit(" ✓ "+m.flash, w))
	}
	usd, _ := m.today()
	right := fg(cDim, m.sbxText()+" · ")
	if d := m.freeDisk(); d >= 0 {
		right += diskText(d) + fg(cDim, " · ")
	}
	right += fg(cDim, fmt.Sprintf("$%.2f today", usd)) + " "
	items := m.footerKeys()
	for {
		var parts []string
		for _, it := range append(slices.Clone(items), "? more") {
			if it == "·" {
				parts = append(parts, fg(cDim, "·"))
				continue
			}
			k, l, _ := strings.Cut(it, " ")
			if k == "enter" {
				k = "⏎"
			}
			parts = append(parts, bold(k)+" "+fg(cDim, l))
		}
		s := " " + strings.Join(parts, "   ")
		if lipgloss.Width(s)+2+lipgloss.Width(right) <= w || len(items) == 0 {
			return lr(s, right, w)
		}
		items = items[:len(items)-1]
		if len(items) > 0 && items[len(items)-1] == "·" {
			items = items[:len(items)-1]
		}
	}
}

// ── Screens ─────────────────────────────────────────────────────────────────

func (m *model) View() string {
	w, h := m.w, m.h
	if w < 60 || h < 12 {
		return strings.Join(exactly("terminal too small (need 60x12, 100x30 is best)", w, max(h, 1)), "\n")
	}
	mainH := h - 4
	var body string
	switch {
	case m.lv != nil:
		body = strings.Join(m.logScreen(w, mainH), "\n")
	case m.modal != nil:
		body = m.modalView(w, mainH)
	case m.help:
		body = m.helpView(w, mainH)
	case m.screen == 0:
		body = strings.Join(m.homeView(w, mainH), "\n")
	case m.screen == stageScreen:
		body = m.stageView(w, mainH)
	case m.screen == 2:
		body = strings.Join(m.docsView(w, mainH), "\n")
	case m.screen == 3:
		body = strings.Join(m.costsView(w, mainH), "\n")
	case m.screen == 5:
		body = strings.Join(m.statsView(w, mainH), "\n")
	case m.screen == 4:
		body = strings.Join(m.archiveView(w, mainH), "\n")
	default:
		lw := 31
		if w < 100 {
			lw = 26
		} else if w >= 160 {
			lw = 36
		}
		sep := strings.TrimSuffix(strings.Repeat(fg(cRule, "│")+"\n", mainH), "\n")
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.left(lw, mainH), sep, m.right(w-lw-1, mainH))
	}
	lines := append([]string{m.header(w), hrule(w)}, exactly(body, w, mainH)...)
	lines = append(lines, hrule(w), m.footer(w))
	return strings.Join(exactly(strings.Join(lines, "\n"), w, h), "\n")
}

func (m *model) left(w, h int) string {
	cl, from, to := m.changeLines(w)
	cl = window(cl, from, to, h)
	if len(cl) == 0 {
		cl = []string{"", fg(cDim, "   no changes yet")}
	}
	return strings.Join(exactly(strings.Join(cl, "\n"), w, h), "\n")
}

func (m *model) emptyState(w, h int) string {
	title := "No changes yet"
	if len(m.changes) > 0 {
		title = "No active changes · finished ones are in the Archive"
	}
	lines := []string{"", "  " + bold(title), ""}
	for _, l := range wrap("A change starts from a ticket: a markdown file in the store's tickets/ folder. Write what must change, the acceptance criteria, and a ## Proof section: how the agents must show you that it works.", w-4, 5) {
		lines = append(lines, "  "+fg(cDim, l))
	}
	lines = append(lines, "", "  "+fg(cDim, "Write a new ticket, or explore a repo with the agent, from Home."))
	return strings.Join(exactly(strings.Join(lines, "\n"), w, h), "\n")
}

// rail is the pipeline as one line, "✓ intake ──── ✓ apply ──── ⚠ qa", with each step's round and
// cost under it. Narrow: shorter rules, then short step names, then more lines.
func (m *model) rail(c *change, w int) []string {
	cs := m.cards(c)
	conn, short := 1, true
	for _, o := range []struct {
		n int
		s bool
	}{{4, false}, {2, false}, {2, true}} {
		tot := o.n * (len(cs) - 1)
		for _, k := range cs {
			id := k.step.ID
			if o.s {
				id = shortStep.Replace(id)
			}
			tot += lipgloss.Width(id) + 4
		}
		if tot <= w {
			conn, short = o.n, o.s
			break
		}
	}
	var out []string
	l1, l2 := "", ""
	for i, k := range cs {
		id := k.step.ID
		if short {
			id = shortStep.Replace(id)
		}
		sym := symOf(k.state)
		if k.state == "running" {
			sym = m.spin()
		}
		cw := lipgloss.Width(id) + 4
		if l1 != "" && lipgloss.Width(l1)+conn+cw > w {
			out, l1, l2 = append(out, l1, l2), "", ""
		}
		if l1 != "" {
			l1 += fg(cRule, strings.Repeat("─", conn))
		}
		start := lipgloss.Width(l1)
		switch {
		case i == m.cur && k.state == "fail":
			l1 += badge(" " + sym + " " + id + " ")
		case i == m.cur:
			l1 += lipgloss.NewStyle().Foreground(cSelFg).Background(cSelBg).Bold(true).Render(" " + sym + " " + id + " ")
		default:
			l1 += " " + fg(colorOf(k.state), sym+" "+id) + " "
		}
		sub := railSub(c, k)
		for len(sub) > 1 && lipgloss.Width(strings.Join(sub, " · ")) > cw+conn-1 {
			sub = sub[1:] // too long for its place: drop the round first
		}
		l2 = fit(l2, start+1) + fg(cDim, fit(strings.Join(sub, " · "), cw+conn-1))
	}
	return append(out, l1, strings.TrimRight(l2, " "))
}

// railSub is what the rail shows under a step: you, or repos passed, round, cost.
func railSub(c *change, k card) []string {
	if k.step.Kind == "human" && (k.state == "pending" || k.note == "you") {
		return []string{"you"}
	}
	var p []string
	if len(k.repos) > 1 {
		n := 0
		for _, repo := range k.repos {
			if r, ok := c.res[cj.Name(k.step.ID, repo)]; ok && r.Verdict == "pass" {
				n++
			}
		}
		p = append(p, fmt.Sprintf("%d/%d", n, len(k.repos)))
	}
	if k.round > 0 {
		p = append(p, fmt.Sprintf("r%d", k.round))
	}
	if cost := money(k.usd, k.credit); cost != "—" {
		p = append(p, cost)
	}
	return p
}

// stopBlock is why the change waits, as plain text behind a thin colored bar, and one quiet line
// that says what the user can do.
func (m *model) stopBlock(c *change, w int) []string {
	st := c.st
	var col lipgloss.TerminalColor = cOrange
	var title string
	var body, keys []string
	switch {
	case st.Status == "running" || st.Status == "done":
		return nil
	case m.prs[st.Change] == "merged":
		col, title = cGreen, "PR merged on GitHub"
		body = []string{"The PR is merged, but the pipeline did not get to its merge step. Finishing moves the change to the Archive and prunes the sandboxes."}
	case m.prs[st.Change] == "closed":
		title = "PR closed without a merge"
	case st.Waiting == "approve":
		col, title = cPurple, "Waiting for your approval · "+rel(st.Updated)
		body = []string{"Intake and preflight passed. Read intake.md in Docs: the criteria, your proof, and the checks it found."}
	case st.Waiting == "human":
		col, title = cGreen, "Ready to merge · "+rel(st.Updated)
		body = []string{"Every check passed. Merge the PR on GitHub yourself, then mark it merged."}
	case st.Status == "waiting":
		title = "Needs you · " + m.stuck(c) + " · " + rel(st.Updated)
		if c.gone {
			title = "Not running · " + m.stepAt(c)
		}
		var lines []string
		lines, keys = m.diagnose(c, w-2)
		bar := fg(col, "┃") + " "
		out := []string{bar + fg(col, title), bar}
		for _, l := range lines {
			in := strings.Repeat(" ", len(l)-len(strings.TrimLeft(l, " "))) // keeps the indent of a bullet
			bullet := strings.HasPrefix(l, in+"• ")
			for j, wl := range wrap(strings.TrimLeft(l, " "), w-2-len(in)-map[bool]int{true: 2}[bullet], 3) {
				if j > 0 && bullet {
					wl = "  " + wl
				}
				out = append(out, bar+in+wl)
			}
		}
		out = append(out, bar)
		for _, l := range wrap(sentence(withoutKeys(m.actions(c, false), keys)), w-2, 2) {
			out = append(out, bar+fg(cDim, l))
		}
		return out
	case st.Status == "stopped":
		title = "Stopped at " + m.stepAt(c)
		body = []string{"You stopped this change."}
	}
	bar := fg(col, "┃") + " "
	out := []string{bar + fg(col, title), bar}
	for _, b := range body {
		for _, l := range wrap(b, w-2, 4) {
			out = append(out, bar+l)
		}
		out = append(out, bar)
	}
	for _, l := range wrap(sentence(m.actions(c, false)), w-2, 2) {
		out = append(out, bar+fg(cDim, l))
	}
	return out
}

func (m *model) right(w, h int) string {
	c := m.curChange()
	if c == nil || groupOf(c.st) == 3 {
		return m.emptyState(w, h)
	}
	st := c.st
	kd, _ := m.selCard(c)
	cw := w - 4 // 2 cells of margin on each side
	meta := st.Ticket + " · " + shortRepos(st.Repos) + " · " + cmp.Or(st.Size, config.Sizes[0])
	for _, r := range st.Repos {
		if n := st.PR[r]; n > 0 {
			meta += fmt.Sprintf(" · PR #%d", n)
		}
	}
	out := []string{"", lr(bold(st.Change), fg(cDim, meta), cw),
		fg(cDim, "budget ") + fmt.Sprintf("$%.2f", st.CostUSD) + fg(cDim, fmt.Sprintf(" of $%.0f", m.f.Budget.ChangeUSD)) + "   " +
			fg(cDim, "credits ") + fmt.Sprintf("%.1f", st.Credits) + fg(cDim, fmt.Sprintf(" of %.0f", m.f.Budget.ChangeCredits)), ""}
	out = append(out, m.rail(c, cw)...)
	if items := openItems(c); len(items) > 0 {
		out = append(out, "", fg(cPurple, fmt.Sprintf("● %d new on the PR", len(items)))+fg(cDim, " · "+clean(items[0].Title(), max(cw-30, 12))))
	}
	if b := m.stopBlock(c, cw); len(b) > 0 {
		out = append(append(out, ""), b...)
	}
	out = append(out, "")

	// one tabbed pane: Output | Events | Docs | Info
	docs := docFiles(m.dir(c))
	var tabs []string
	under := ""
	for i, t := range []string{"Output", fmt.Sprintf("Events %d", len(c.events)), fmt.Sprintf("Docs %d", len(docs)), "Info"} {
		if i > 0 {
			under += hrule(3)
		}
		if i == m.pane {
			tabs, under = append(tabs, bold(t)), under+fg(colorOf(kd.state), strings.Repeat("─", lipgloss.Width(t)))
		} else {
			tabs, under = append(tabs, fg(cDim, t)), under+hrule(lipgloss.Width(t))
		}
	}
	out = append(out, strings.Join(tabs, "   "), under+hrule(cw-lipgloss.Width(under)))
	ph := h - len(out)

	repo := focusRepo(c, kd)
	n := cj.Name(kd.step.ID, repo)
	var pane []string
	switch m.pane {
	case 0:
		if r := st.Runs[n]; r > 0 {
			var fb []string
			if res, ok := c.res[n]; ok && res.Verdict != "pass" && res.Feedback != "" {
				for _, l := range wrapLines(res.Feedback, cw, 4) {
					fb = append(fb, fg(cOrange, l))
				}
			}
			pane = append(agentLines(fmt.Sprintf("%s/logs/%s-r%d.log", m.dir(c), n, r), max(ph-len(fb), 0), false), fb...)
		} else {
			pane = []string{fg(cDim, "no run of "+n+" yet")}
		}
	case 1:
		pane = m.eventLines(c, ph)
	case 2:
		pane = docs
		if len(pane) == 0 {
			pane = []string{fg(cDim, "no documents yet")}
		}
	case 3:
		pane = m.infoLines(c, kd, n, cw)
	}
	out = append(out, pane...)
	for i := range out {
		out[i] = "  " + out[i]
	}
	return strings.Join(exactly(strings.Join(out, "\n"), w, h), "\n")
}

// infoLines are the details of the selected step: where it runs, its round and verdict, the models.
func (m *model) infoLines(c *change, kd card, n string, w int) []string {
	st := c.st
	where := "step " + n
	if kd.step.Sandbox != "" {
		where += " · ai-factorio-" + kd.step.Sandbox
	}
	if r := st.Runs[n]; r > 0 {
		where += fmt.Sprintf(" · round %d", r)
	}
	var now string // what a running step does now
	if res, ok := c.res[n]; ok {
		where += " · " + res.Verdict
	} else if kd.state == "running" && st.Runs[n] > 0 {
		lp := fmt.Sprintf("%s/logs/%s-r%d.log", m.dir(c), n, st.Runs[n])
		if _, t := curStep(c); !t.IsZero() {
			where += " · running " + longDur(nowFn().Sub(t))
		}
		if cr := m.info(lp).credits; cr > 0 {
			where += fmt.Sprintf(" · %.0f cr", cr)
		}
		if l := agentLines(lp, 1, true); len(l) > 0 {
			now = l[0]
		}
	}
	impl, rev := m.modelOf(c, "apply"), m.modelOf(c, "qa")
	ml := "implementer " + impl + " · reviewer " + rev
	if lipgloss.Width(ml)+14 > w {
		ml = "impl " + impl + " · rev " + rev
	}
	models := fg(cDim, ml)
	if impl != "-" && rev != "-" && modelName(impl) == modelName(rev) {
		models += fg(cOrange, " (same model)")
	}
	out := []string{fg(cDim, where), models}
	if now != "" {
		out = append(out, fg(cBlue, "now: ")+fg(cDim, clean(now, 300)))
	}
	return out
}

// modelName drops the agent and the version spelling: copilot "claude-haiku-5.5" = claude "claude-haiku-5-5".
func modelName(s string) string {
	_, mdl, _ := strings.Cut(s, "/")
	return strings.ReplaceAll(mdl, ".", "-")
}

func eventText(e event) string {
	n := cj.Name(e.Step, e.Repo)
	if awaits(e) {
		return "waiting for your approval"
	}
	switch e.Event {
	case "start":
		if e.Step == "" {
			return e.Detail
		}
		return fmt.Sprintf("%s r%d started", n, e.Round)
	case "result":
		v, sum := verdictOf(e.Detail)
		return fmt.Sprintf("%s r%d: %s: %s", n, e.Round, v, sum)
	case "queue":
		return n + ": " + e.Detail
	case "back_to":
		return "back to " + e.Step + ": " + e.Detail
	case "accept":
		return fmt.Sprintf("you accepted %s: %s", n, e.Detail)
	case "approve":
		return strings.TrimSpace("you approved " + e.Detail)
	case "resume":
		return strings.TrimSpace("you resumed " + e.Detail)
	case "error":
		return n + " error: " + e.Detail
	case "stop":
		return "you stopped it"
	case "prompt":
		return n + " prompt sent"
	}
	return strings.TrimSpace(e.Event + " " + e.Detail)
}

// eventColor: amber when the change stopped, purple when you acted, else dim.
func eventColor(e event) lipgloss.TerminalColor {
	if awaits(e) {
		return cPurple
	}
	switch e.Event {
	case "escalate", "halt", "error":
		return cOrange
	case "approve", "resume", "accept", "stop":
		return cPurple
	}
	return cDim
}

// eventLines is the newest n lines of all events; enter opens the whole list with details.
func (m *model) eventLines(c *change, n int) []string {
	out := eventDoc(m.dir(c), c.events, false, false)
	out = out[max(0, len(out)-n):]
	for i, l := range out {
		if col := markColor(l); col != nil {
			out[i] = fg(col, l)
		}
	}
	return out
}

// ── Help and modals ─────────────────────────────────────────────────────────

func (m *model) helpView(w, h int) string {
	row := func(k, l string) string { return fit("  "+bold(k), 12) + l }
	hd := func(s string) string { return fg(cDim, s) }
	lines := []string{hd("Move"), row("↑↓", "change"), row("tab", "next change that needs you"), row("←→", "step"), row("1 … 7", "the tabs, left to right: the number is on the tab"), row("t", "board: next pane (output, events, docs, info)"), "",
		hd("On a step"), row("enter", "full agent output in the TUI (esc: back; f follow, g/G top/end)"), row("v", "accept a failing step as pass (with why)"), row("r", "rerun from a step (with a note)"), "",
		hd("On a change"), row("a", "approve after intake"), row("A", "answer and resume; after merge: finish"), row("x", "stop (running): kills the step now"), row("o", "open the PR(s)"), row("i", "PR inbox: fix, reply or ignore what is new on the PR"), row("c", "edit its checks.yaml (build, lint, test)"), row("F", "finish: PR merged or closed, or a review"), "",
		hd("Store"), row("E", "edit factory.yaml (budgets, models)"), row("M", "switch mode (agents, models, sandboxes) for new changes"), row("P", "prune docker in the sandboxes"), row("R", "remove the sandboxes (frees the disk; only when idle)"), "",
		hd("Tickets"), row("n", "write a new ticket, or start or edit one"), row("L", "explore: pick a conversation with the ticket agent"), row("N", "explore: start a new conversation"), row("X", "skill lab: try experimental skills on these repos"), "",
		hd("Home (1)"), row("tab", "move between the changes and the menu"), row("enter", "open the change on the board, or the menu item"), row("v", "accept the selected change that needs you"), "",
		hd("Stage QA (3)"), row("space", "pick for a batch"), row("enter", "run the picked, or the selected one"), row("A", "answer its question and run again"), row("f", "start the drafted fix"), row("s", "skip: take it out without a check"), row("+", "add a merged PR by its link"), "",
		hd("Archive (6)"), row("enter", "documents of a finished change"), row("o", "its PR(s)"), "",
		fg(cDim, "The footer shows only the keys that work for what is selected."),
		fg(cDim, "q quits the board; the runners keep going.")}
	bw := min(w, 66)
	return lipgloss.PlaceHorizontal(w, lipgloss.Center, box("Keys", lines, bw, min(len(lines)+2, h), cRule))
}

// repoView is the repo picker for a ticket without a Repos: line.
func (m *model) repoView(w, h int) string {
	md := m.modal
	bw := min(w-2, 78)
	vis := md.visible()
	pick := max(0, min(md.pick, len(vis)-1))
	lines := []string{fg(cDim, "Ticket "+md.step+" has no Repos: line. Pick the repos this change touches."), "",
		bold("filter ") + "› " + md.text + "▌", ""}
	rows := max(5, min(12, h-14))
	from := max(0, min(pick-rows/2, len(vis)-rows))
	for i := from; i < min(len(vis), from+rows); i++ {
		cur, mark := "  ", "[ ] "
		if i == pick {
			cur = "› "
		}
		if md.chosen[vis[i]] {
			mark = "[x] "
		}
		lines = append(lines, cur+mark+vis[i])
	}
	if len(vis) == 0 {
		lines = append(lines, fg(cDim, "  no repo matches"))
	}
	n := 0
	for _, v := range md.chosen {
		if v {
			n++
		}
	}
	lines = append(lines, "", fg(cDim, fmt.Sprintf("%d of %d shown · %d chosen. With none chosen, the highlighted repo starts.", len(vis), len(md.list), n)))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box("Repos for "+md.step, lines, bw, min(len(lines)+2, h), cPurple))
}

func (m *model) modalView(w, h int) string {
	md := m.modal
	switch md.kind {
	case "repos":
		return m.repoView(w, h)
	case "inbox":
		return m.inboxView(w, h)
	}
	bw := min(w-2, 78)
	head := ""
	if c := m.curChange(); c != nil && md.kind != "start" && md.kind != "explore" && md.kind != "explorenew" && md.kind != "mode" && !strings.HasPrefix(md.kind, "stage") {
		head = fg(cDim, c.st.Change+" · "+shortRepos(c.st.Repos))
	}
	var lines []string
	title := map[string]string{"approve": "Approve", "answer": "Answer and resume", "rerun": "Rerun from a step",
		"accept": "Accept " + md.step + " as pass", "start": "Tickets", "fix": "Fix from the PR", "reply": "Reply on the PR", "explore": "Exploration conversations", "mode": "Mode (now " + m.f.ModeName + ")", "explorenew": "New exploration conversation", "stageadd": "Add a merged PR to Stage QA", "stageanswer": "Answer: " + md.step}[md.kind]
	if md.kind == "answer" {
		if c := m.curChange(); c != nil && c.st.Waiting == "human" {
			title = "Merged: finish the change"
			md.label = "Note (optional, for example: merged by me):"
		}
	}
	if head != "" {
		lines = append(lines, head)
	}
	if it := m.stageItem(md.step); md.kind == "stageanswer" && it != nil {
		for _, l := range wrapLines(it.Text+"\n"+it.Detail, bw-4, 8) {
			lines = append(lines, fg(cDim, l))
		}
		lines = append(lines, "")
	}
	if md.kind == "accept" || md.kind == "answer" {
		if c := m.curChange(); c != nil && c.st.Reason != "" {
			for _, l := range wrap(clean(c.st.Reason, 400), bw-4, 3) {
				lines = append(lines, fg(cDim, l))
			}
		}
		lines = append(lines, "")
	}
	if len(md.list) > 0 {
		for i, id := range md.list {
			mark, extra := "  ○ ", ""
			if i == md.pick {
				mark = "› ◉ "
				if md.kind == "rerun" {
					extra = fg(cDim, "  and every step after it")
				}
			}
			lines = append(lines, mark+id+extra)
		}
		lines = append(lines, "")
	}
	if md.kind == "mode" {
		lines = append(lines, fg(cDim, "New changes and explore use this mode: its agents, models and sandboxes."),
			fg(cDim, "A change keeps the mode it started in. Set mode: in factory.yaml to change the default."))
	} else if md.kind == "explore" {
		lines = append(lines, fg(cDim, "Continue a conversation, or start a new one. Each one has its own ticket Id."),
			fg(cDim, "One that is open in another terminal cannot be opened twice."))
	} else if md.kind == "start" {
		lines = append(lines, fg(cDim, "A ticket starts its change: intake runs, then it waits for your approval."),
			fg(cDim, "+ new ticket opens a new one in $EDITOR."), fg(cDim, "A ticket: Id, Title, Repos lines, then what to do, criteria, and ## Proof. Without a Repos: line, you pick the repos at start."))
	} else {
		lines = append(lines, bold(md.label))
		in := hardWrap("› "+md.text+"▌", bw-4)        // wrap the input so a long text stays visible
		if k := max(h-len(lines)-4, 1); len(in) > k { // ponytail: too tall for the screen, show the end (the cursor)
			in = in[len(in)-k:]
		}
		lines = append(lines, in...)
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box(title, lines, bw, min(len(lines)+2, h), cPurple))
}

// archiveView lists the finished changes, newest first: what was done, its PRs and its cost.
func (m *model) archiveView(w, h int) []string {
	out := []string{"", fg(cDim, "  Finished changes, newest first: their documents and PRs."), ""}
	nameW := max(w-60, 20)
	out = append(out, fg(cDim, fit("  change", nameW+2)+fit("ticket", 8)+fit("repos", 20)+fit("PRs", 12)+fit("cost", 10)+"finished"))
	n := 0
	for i := m.active(); i < len(m.changes); i++ {
		c := &m.changes[i]
		var prs []string
		for _, r := range c.st.Repos {
			if p := c.st.PR[r]; p > 0 {
				prs = append(prs, fmt.Sprintf("#%d", p))
			}
		}
		row := "  " + fit(clean(c.st.Change, nameW-1), nameW) + fit(c.st.Ticket, 8) + fit(shortRepos(c.st.Repos), 20) +
			fit(strings.Join(prs, " "), 12) + fit(money(c.st.CostUSD, c.st.Credits), 10) + rel(c.st.Updated)
		if i == m.sel {
			row = lipgloss.NewStyle().Reverse(true).Render(fit(row, w))
		} else {
			row = fg(cGreen, "✓ ") + row[2:]
		}
		out = append(out, row)
		n++
	}
	if n == 0 {
		out = append(out, fg(cDim, "  nothing finished yet"))
	}
	return out
}

// ── Health and reasons ──────────────────────────────────────────────────────

const gb = 1 << 30

// diskText is the free disk in the footer: orange below 15 GB, red and bold below 5 GB (runs fail).
func diskText(free int64) string {
	s := fmt.Sprintf("%.0f GB free", float64(free)/gb)
	switch {
	case free < 5*gb:
		return lipgloss.NewStyle().Foreground(cRed).Bold(true).Render("⚠ " + s + " · P prune, R remove sandboxes")
	case free < 15*gb:
		return fg(cOrange, s)
	}
	return fg(cDim, s)
}

func longDur(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

var exitRe = regexp.MustCompile(`agent exit (-?\d+)`)

// diagnose turns why a change waits into short lines and the keys that help, most useful first.
func (m *model) diagnose(c *change, w int) (lines, keys []string) {
	st, r := c.st, c.st.Reason
	say := func(ss ...string) { lines = append(lines, ss...) }
	switch {
	case c.gone:
		say(wrap(r, w, 2)...)
		keys = []string{"A resume where it was", "r rerun from a step"}
	case strings.Contains(r, "credit cap"):
		say(wrap("The agent used its credit cap for one run (agents.<agent>.budget_credits). Its work so far is in its clone.", w, 2)...)
		keys = []string{"E raise it in factory.yaml", "A resume"}
	case strings.Contains(r, "change budget spent"):
		say(fmt.Sprintf("The change used %.0f of %.0f credits (budget.change_credits).", st.Credits, m.f.Budget.ChangeCredits))
		keys = []string{"E raise it in factory.yaml", "r rerun from a step"}
	case strings.Contains(r, "not-verified"):
		say("No failed check and no finding, but these items are not proven:")
		for _, f := range m.unitFeedback(c, "not-verified", 4) {
			lines = append(lines, "  • "+clean(f, 400))
		}
		keys = []string{"v accept if you trust it", "A answer the agent and rerun"}
	case strings.Contains(r, "done check"):
		code := "?"
		if s := exitRe.FindStringSubmatch(r); s != nil {
			code = s[1]
		}
		say(fmt.Sprintf("The agent ended without a result file (exit %s).", code))
		keys = []string{"enter read its output", "r rerun from a step"}
	default:
		if step, line := m.cmdFailure(c); step != "" {
			say(step + " failed: " + clean(line, max(w-len(step)-9, 20)))
			keys = []string{"enter read the full log", "c edit checks.yaml", "r rerun from a step"}
			break
		}
		lines = append(lines, wrapLines(r, w, 5)...)
	}
	return lines, keys
}

// unitFeedback is up to n feedback lines of the results with verdict v in the unit the change waits at.
func (m *model) unitFeedback(c *change, v string, n int) []string {
	var out []string
	for _, k := range m.cards(c) {
		if k.unit != c.st.Cursor {
			continue
		}
		for _, repo := range k.repos {
			if res, ok := c.res[cj.Name(k.step.ID, repo)]; ok && res.Verdict == v {
				for _, l := range strings.Split(res.Feedback, "\n") {
					if l = strings.TrimSpace(l); l != "" && len(out) < n {
						out = append(out, l)
					}
				}
			}
		}
	}
	return out
}

var errLineRe = regexp.MustCompile(`(?i)error|fail|fatal|panic|no rule|not found|denied|exit status`)

// cmdFailure is the failed cmd step of the unit the change waits at, and the most telling line of its output.
func (m *model) cmdFailure(c *change) (string, string) {
	for _, k := range m.cards(c) {
		if k.unit != c.st.Cursor || k.step.Kind != "cmd" {
			continue
		}
		for _, repo := range k.repos {
			n := cj.Name(k.step.ID, repo)
			res, ok := c.res[n]
			if !ok || res.Verdict == "pass" {
				continue
			}
			ls := strings.Split(strings.TrimSpace(res.Feedback), "\n")
			line := ls[len(ls)-1]
			for i := len(ls) - 1; i >= 0; i-- {
				if errLineRe.MatchString(ls[i]) {
					line = ls[i]
					break
				}
			}
			return n, line
		}
	}
	return "", ""
}

// withoutKeys puts keys first, then the items whose key is not among them.
func withoutKeys(items, keys []string) []string {
	have := map[string]bool{}
	for _, k := range keys {
		have[strings.Fields(k)[0]] = true
	}
	out := append([]string{}, keys...)
	for _, it := range items {
		if !have[strings.Fields(it)[0]] {
			out = append(out, it)
		}
	}
	return out
}
