package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	cj "dwizard-factory/internal/ctx"
)

// logState is the full-screen agent log of one step, or all events of a change, shown inside the TUI.
type logState struct {
	title, box   string
	path         string                  // the file that the view reads
	load         func(all bool) []string // the readable lines of it
	lines        []string
	size         int64 // size of the file at the last read; a larger file is read again
	scroll       int
	maxTop, page int
	follow       bool // stay at the end while the step runs
	all, raw     bool // o: folded blocks open; w: the file as it is
	body         []string
	bodyW        int // body is lines wrapped and colored for this width; 0 = stale
}

// openLog shows the readable agent output of the card's last run; esc goes back to the board.
func (m *model) openLog(c *change, k card) tea.Cmd {
	repo := focusRepo(c, k)
	n := cj.Name(k.step.ID, repo)
	if c.st.Runs[n] == 0 {
		m.warn("no log for " + n + " yet")
		return nil
	}
	p := filepath.Join(m.dir(c), "logs", fmt.Sprintf("%s-r%d.log", n, c.st.Runs[n]))
	m.lv = &logState{title: fmt.Sprintf("%s · round %d", n, c.st.Runs[n]), box: "AGENT OUTPUT", path: p,
		load:   func(all bool) []string { return agentDoc(p, 64<<20, true, all) },
		follow: c.st.Status == "running"}
	m.refreshLog()
	return nil
}

// openEvents shows every event of the change with its details.
func (m *model) openEvents(c *change) tea.Cmd {
	name, dir := c.st.Change, m.dir(c)
	m.lv = &logState{title: name, box: "EVENTS", path: filepath.Join(dir, "events.jsonl"), follow: true,
		load: func(all bool) []string {
			for _, x := range m.changes { // by name: a reload replaces the changes
				if x.st.Change == name {
					return eventDoc(dir, x.events, true, all)
				}
			}
			return nil
		}}
	m.refreshLog()
	return nil
}

// refreshLog reads the file again when it grew (a running step writes to it).
// ponytail: the whole file is parsed again; read only the new part if long logs make the board slow.
func (m *model) refreshLog() {
	lv := m.lv
	if lv == nil {
		return
	}
	st, err := os.Stat(lv.path)
	if err != nil || st.Size() == lv.size {
		return
	}
	lv.size = st.Size()
	if lv.raw {
		lv.lines = strings.Split(stripANSI(string(tailBytes(lv.path, 64<<20))), "\n")
	} else {
		lv.lines = lv.load(lv.all)
	}
	lv.bodyW = 0
}

func (m *model) logKey(k tea.KeyMsg) tea.Cmd {
	lv := m.lv
	s := k.String()
	switch s {
	case "esc", "q", "backspace", "ctrl+c":
		m.lv = nil
	case "up", "k":
		lv.scroll, lv.follow = max(lv.scroll-1, 0), false
	case "down", "j":
		lv.scroll = min(lv.scroll+1, lv.maxTop)
		lv.follow = lv.scroll >= lv.maxTop && m.stepRunning() // reaching the end of a running step follows it again
	case "pgup", "b", "ctrl+b":
		lv.scroll, lv.follow = max(lv.scroll-lv.page, 0), false
	case "pgdown", " ", "ctrl+f":
		lv.scroll = min(lv.scroll+lv.page, lv.maxTop)
		lv.follow = lv.scroll >= lv.maxTop && m.stepRunning()
	case "home", "g":
		lv.scroll, lv.follow = 0, false
	case "end", "G":
		lv.scroll, lv.follow = lv.maxTop, true
	case "f":
		lv.follow = !lv.follow
	case "o":
		lv.all, lv.size = !lv.all, -1
		m.refreshLog()
	case "w":
		lv.raw, lv.size = !lv.raw, -1
		m.refreshLog()
	}
	return nil
}

func (m *model) logScreen(w, h int) []string {
	lv := m.lv
	if lv.bodyW != w {
		lv.body, lv.bodyW = nil, w
		for _, l := range lv.lines {
			col := markColor(l)
			for _, p := range hardWrap(l, w-4) {
				if col != nil && !lv.raw {
					p = fg(col, p)
				}
				lv.body = append(lv.body, p)
			}
		}
	}
	body := lv.body
	rh := h - 1
	inner := max(rh-2, 1)
	lv.maxTop, lv.page = max(len(body)-inner, 0), inner
	if lv.follow {
		lv.scroll = lv.maxTop
	}
	lv.scroll = max(0, min(lv.scroll, lv.maxTop))
	end := min(lv.scroll+inner, len(body))
	pos := fmt.Sprintf("%d-%d of %d", min(lv.scroll+1, end), end, len(body))
	if lv.follow {
		pos += " · following"
	}
	top := " " + bold(lv.title) + fg(cDim, " · "+pos)
	return append([]string{top}, strings.Split(box(lv.box, body[lv.scroll:end], w, rh, cRule), "\n")...)
}

// stepRunning is true while the selected change runs, so a log at its end keeps following.
func (m *model) stepRunning() bool {
	c := m.curChange()
	return c != nil && c.st.Status == "running"
}
