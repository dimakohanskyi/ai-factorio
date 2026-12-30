package tui

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/run"
	"ai-factorio/internal/stage"
)

// ── Stage QA screen (D70) ───────────────────────────────────────────────────

const stageScreen = 6

type stageState struct {
	items  []run.StageView // in the order of the list on the screen
	err    error
	sel    string               // id of the selected item
	picked map[string]bool      // ids for the next run
	sent   map[string]time.Time // runs that the board started, until their command ends
}

var stageGroups = []struct {
	title  string
	phases []string
	c      lipgloss.TerminalColor
}{
	{"NEEDS YOU", []string{run.StageBroken, run.StageCantTell}, cOrange},
	{"RUNNING", []string{run.StageRunning}, cBlue},
	{"TO CHECK", []string{run.StageToCheck}, cDim},
	{"WORKS · TODAY", []string{run.StageWorks}, cGreen},
}

func (m *model) loadStage() {
	all, err := run.StageItems(m.f.Dir)
	m.stage.items, m.stage.err = nil, err
	for _, g := range stageGroups {
		for _, it := range all {
			// an item that works leaves the list, but its verdict stays to read until the end of the day
			if slices.Contains(g.phases, it.Phase) && (it.Phase != run.StageWorks || doneToday(it.State.Updated)) {
				m.stage.items = append(m.stage.items, it)
			}
		}
	}
	for id := range m.stage.picked { // an item that left the list, or runs, is not picked any more
		if it := m.stageItem(id); it == nil || !canRun(it) {
			delete(m.stage.picked, id)
		}
	}
	if m.stageItem(m.stage.sel) == nil {
		m.stage.sel = ""
		if len(m.stage.items) > 0 {
			m.stage.sel = m.stage.items[0].ID
		}
	}
}

func (m *model) stageItem(id string) *run.StageView {
	for i := range m.stage.items {
		if m.stage.items[i].ID == id {
			return &m.stage.items[i]
		}
	}
	return nil
}

func canRun(it *run.StageView) bool { return it.Phase != run.StageRunning }

// stageTargets are the picked items in list order, or the selected one when none is picked.
func (m *model) stageTargets() []string {
	var ids []string
	for _, it := range m.stage.items {
		if m.stage.picked[it.ID] {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 && m.stage.sel != "" {
		ids = []string{m.stage.sel}
	}
	return ids
}

func (m *model) stageStart(ids []string, args ...string) tea.Cmd {
	if m.stage.sent == nil {
		m.stage.sent = map[string]time.Time{}
	}
	for _, id := range ids {
		if it := m.stageItem(id); it == nil || !canRun(it) || !m.stage.sent[id].IsZero() {
			m.warn(id + " runs already")
			return nil
		}
	}
	for _, id := range ids {
		m.stage.sent[id] = nowFn()
	}
	m.stage.picked = nil
	cmd := m.run("stage", append(append([]string{"run"}, ids...), args...)...)
	return func() tea.Msg { return stageMsg{ids, cmd().(done)} }
}

// stageMsg: the command that ran these items ended.
type stageMsg struct {
	ids []string
	done
}

func (m *model) stageKey(k string) (tea.Cmd, bool) {
	at := slices.IndexFunc(m.stage.items, func(it run.StageView) bool { return it.ID == m.stage.sel })
	move := func(d int) {
		if at >= 0 {
			m.stage.sel = m.stage.items[max(0, min(at+d, len(m.stage.items)-1))].ID
		}
	}
	switch k {
	case "up", "k":
		move(-1)
		return nil, true
	case "down", "j":
		move(1)
		return nil, true
	case "+":
		m.modal = &modal{kind: "stageadd", label: "Link of a merged PR (https://github.com/owner/repo/pull/12, or owner/repo#12):"}
		return nil, true
	}
	it := m.stageItem(m.stage.sel)
	if it == nil {
		return nil, k == "tab"
	}
	switch k {
	case " ":
		if !canRun(it) {
			m.warn(it.ID + " runs already")
			break
		}
		if m.stage.picked == nil {
			m.stage.picked = map[string]bool{}
		}
		if m.stage.picked[it.ID] {
			delete(m.stage.picked, it.ID)
		} else {
			m.stage.picked[it.ID] = true
		}
	case "enter":
		return m.stageStart(m.stageTargets()), true
	case "A":
		if it.Phase == run.StageCantTell {
			m.modal = &modal{kind: "stageanswer", step: it.ID, label: "Your answer (the check runs again with it):"}
		}
	case "f": // the ticket dialog with the fix picked: enter starts it, e opens it
		if it.Phase != run.StageBroken {
			break
		}
		list := append([]string{"+ new ticket"}, m.newTickets()...)
		pick := slices.Index(list, it.Fix)
		switch {
		case it.Fix == "":
			m.warn("the check drafted no fix ticket: n writes one")
		case pick < 0:
			m.warn(it.Fix + " was started already: see the board")
		default:
			m.modal = &modal{kind: "start", list: list, pick: pick}
		}
	case "s":
		for _, id := range m.stageTargets() {
			if x := m.stageItem(id); x == nil || !canRun(x) || !m.stage.sent[id].IsZero() {
				m.warn(id + " runs: x stops it")
				return nil, true
			}
		}
		m.ask = "stageskip"
	case "x":
		if it.Phase == run.StageRunning {
			m.ask = "stagestop"
		}
	case "l":
		c, err := loadChange(m.stageDir(it))
		u := m.pipe(&c).Units
		if err != nil || len(u) == 0 {
			m.warn("no log yet")
			break
		}
		return m.openLog(&c, card{step: u[0][0], repos: []string{""}}), true
	case "o":
		var urls []string
		for _, repo := range slices.Sorted(maps.Keys(it.PRs)) {
			urls = append(urls, fmt.Sprintf("https://github.com/%s/pull/%d", m.f.Repos[repo].GitHub, it.PRs[repo]))
		}
		return m.openURL(urls...), true
	default:
		return nil, k == "tab" // the board's tab would leave this screen
	}
	return nil, true
}

func (m *model) stageDir(it *run.StageView) string {
	return filepath.Join(m.f.Dir, "changes", run.StageRun(it.ID))
}

func (m *model) stageFooter() []string {
	it := m.stageItem(m.stage.sel)
	if it == nil {
		return []string{"+ add PR", "1 home"}
	}
	var k []string
	if n := len(m.stage.picked); n > 0 {
		k = append(k, fmt.Sprintf("enter run %d picked", n))
	} else if canRun(it) {
		k = append(k, "enter "+map[bool]string{true: "run", false: "run again"}[it.State == nil])
	}
	switch it.Phase {
	case run.StageBroken:
		if it.Fix != "" {
			k = append(k, "f start fix")
		}
	case run.StageCantTell:
		k = append(k, "A answer")
	case run.StageRunning:
		k = append(k, "x stop")
	}
	if canRun(it) {
		k = append(k, "space pick", "s skip")
	}
	k = append(k, "o PR")
	if it.State != nil {
		k = append(k, "l log")
	}
	return append(k, "+ add PR", "↑↓ item")
}

// ── Stage QA view: option A, list and detail ────────────────────────────────

func (m *model) stageView(w, h int) string {
	if m.stage.err != nil {
		return "\n  " + clean(m.stage.err.Error(), 300)
	}
	if len(m.stage.items) == 0 {
		lines := []string{"", "  " + bold("Nothing to check on stage"), ""}
		text := "A change comes here when its PRs are merged. + adds a merged PR by its link."
		if m.f.Stage == nil {
			text = "This store has no stage: settings in factory.yaml. They say where the versions on stage are written. See factory.example.yaml."
		}
		for _, l := range wrap(text, w-4, 4) {
			lines = append(lines, "  "+fg(cDim, l))
		}
		return strings.Join(lines, "\n")
	}
	lw := 44
	if w < 100 {
		lw = 34
	}
	l, from, to := m.stageList(lw)
	l = window(l, from, to, h)
	sep := strings.TrimSuffix(strings.Repeat(fg(cRule, "│")+"\n", h), "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(exactly(strings.Join(l, "\n"), lw, h), "\n"), sep,
		strings.Join(exactly(strings.Join(m.stageDetail(m.stageItem(m.stage.sel), w-lw-1, h), "\n"), w-lw-1, h), "\n"))
}

// stageList is the left side; lines [from,to) are the selected item.
func (m *model) stageList(w int) (out []string, from, to int) {
	for _, g := range stageGroups {
		var its []*run.StageView
		for i := range m.stage.items {
			if slices.Contains(g.phases, m.stage.items[i].Phase) {
				its = append(its, &m.stage.items[i])
			}
		}
		if len(its) == 0 {
			continue
		}
		out = append(out, "", sec(g.title, fmt.Sprint(len(its)), w, g.c))
		for _, it := range its {
			on := it.ID == m.stage.sel
			if on {
				from = len(out)
			}
			mark := "[ ] "
			if m.stage.picked[it.ID] {
				mark = "[x] "
			} else if !canRun(it) {
				mark = "    "
			}
			text, c := m.stageLine(it)
			out = append(out, row(mark+clean(it.Title, 200), w, on, g.c), row("    "+fg(c, text), w, on, g.c))
			if on {
				to = len(out)
			}
		}
	}
	return out, from, to
}

// stageLine is the status of an item in a few words.
func (m *model) stageLine(it *run.StageView) (string, lipgloss.TerminalColor) {
	switch it.Phase {
	case run.StageRunning:
		return m.spin() + " checking " + age(it.State.Updated), cBlue
	case run.StageBroken:
		return "✗ broken · " + age(it.State.Updated), cOrange
	case run.StageCantTell:
		return "? can't tell · " + age(it.State.Updated), cOrange
	case run.StageWorks:
		return "✓ works · " + age(it.State.Updated), cGreen
	}
	if !m.stage.sent[it.ID].IsZero() {
		return m.spin() + " reading the version on stage", cBlue
	}
	if it.Check == nil {
		return "○ not checked yet", cDim
	}
	switch it.Check.State {
	case stage.OnStage:
		return "● on stage", cGreen
	case stage.NotMerged:
		return "○ not merged", cOrange
	case stage.Unreleased:
		return "○ merged, no release has it", cOrange
	case stage.Other:
		return "○ released, not on stage", cOrange
	}
	return "○ version on stage unknown", cDim
}

func (m *model) stageDetail(it *run.StageView, w, h int) []string {
	if it == nil {
		return nil
	}
	tw := w - 5
	var prs []string
	for _, repo := range slices.Sorted(maps.Keys(it.PRs)) {
		prs = append(prs, fmt.Sprintf("%s #%d", clean(repo, 60), it.PRs[repo]))
	}
	by := ""
	if it.Author != "" {
		by = " · by " + clean(it.Author, 40)
	}
	out := []string{""}
	for _, l := range wrap(clean(it.Title, 300), tw, 2) {
		out = append(out, "  "+bold(l))
	}
	out = append(out, "  "+fg(cDim, strings.Join(prs, " · ")+by), "")

	// the note: the verdict, or why it cannot run
	title, c := "NOT CHECKED YET", lipgloss.TerminalColor(cDim)
	switch it.Phase {
	case run.StageWorks:
		title, c = "WORKS", cGreen
	case run.StageBroken:
		title, c = "BROKEN", cOrange
	case run.StageCantTell:
		title, c = "CAN'T TELL", cOrange
	case run.StageRunning:
		title, c = "RUNNING", cBlue
	}
	var note []string
	add := func(s string, n int) {
		for _, l := range wrapLines(s, tw-3, n) {
			note = append(note, " "+l)
		}
	}
	add(it.Text, 3)
	if it.Phase == run.StageCantTell { // the question; the failed checks of a broken one are in the table below
		add(it.Detail, 6)
	}
	if it.Fix != "" {
		add("Fix ticket: "+it.Fix+map[bool]string{true: " (drafted, not started)", false: " (started)"}[slices.Contains(m.newTickets(), it.Fix)], 1)
	}
	if it.Check != nil {
		add(it.Check.Text+"\nchecked "+rel(it.Check.At), 6)
	} else if it.Phase == run.StageToCheck {
		add("Enter reads the version on stage first. The check starts only if stage has this work.", 3)
	}
	out = append(out, strings.Split(box(title, note, w-2, len(note)+2, c), "\n")...)

	if rows := stageChecks(filepath.Join(m.stageDir(it), "reviews")); len(rows) > 0 && it.Phase != run.StageRunning && it.State != nil {
		out = append(out, "", sec("CHECKS ON STAGE", fmt.Sprint(len(rows)), w, cDim))
		for _, r := range rows {
			sym, sc := "?", lipgloss.TerminalColor(cOrange)
			switch r.result {
			case "PASS":
				sym, sc = "✓", cGreen
			case "FAIL":
				sym = "✗"
			}
			for i, l := range wrap(r.check, tw-2, 2) {
				out = append(out, "  "+cmp.Or(map[bool]string{true: fg(sc, sym)}[i == 0], " ")+" "+l)
			}
			if r.result != "PASS" {
				for _, l := range wrap("expected "+r.expected+" · on stage "+r.actual, tw-2, 3) {
					out = append(out, "    "+fg(cDim, l))
				}
			}
		}
	}
	if open := m.notProven(it); len(open) > 0 {
		out = append(out, "", sec("NOT PROVEN BEFORE MERGE", fmt.Sprint(len(open)), w, cDim))
		for _, s := range open {
			for i, l := range wrap(s, tw-2, 2) {
				out = append(out, "  "+map[bool]string{true: "·", false: " "}[i == 0]+" "+fg(cDim, l))
			}
		}
	}
	if len(out) > h { // ponytail: no scroll; the whole report is a file
		out = append(out[:h-1], "  "+fg(cDim, fit("… more in "+filepath.Join("changes", run.StageRun(it.ID), "reviews"), tw)))
	}
	return out
}

type stageCheckRow struct{ check, result, expected, actual string }

// cells splits a markdown table row; nil for another line, the header line and the rule under it.
func cells(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return nil
	}
	var out []string
	for _, c := range strings.Split(strings.Trim(line, "|"), "|") {
		out = append(out, clean(c, 300))
	}
	return out
}

// stageChecks reads the CHECKS table of the report of a stage run.
func stageChecks(dir string) []stageCheckRow {
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	var out []stageCheckRow
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, l := range strings.Split(string(b), "\n") {
			if c := cells(l); len(c) >= 4 && slices.Contains([]string{"PASS", "FAIL", "CAN'T TELL"}, c[1]) {
				out = append(out, stageCheckRow{c[0], c[1], c[2], c[3]})
			}
		}
	}
	return out
}

// notProven are the checks that QA of the change could not do before the merge.
func (m *model) notProven(it *run.StageView) []string {
	if it.Change == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(m.f.Dir, "changes", it.Change, "reviews", "qa--*.md"))
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, l := range strings.Split(string(b), "\n") {
			if c := cells(l); len(c) >= 3 && slices.Contains(c[2:], "NOT VERIFIED") {
				out = append(out, c[0])
			}
		}
	}
	return out
}
