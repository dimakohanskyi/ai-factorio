package tui

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/config"
	"ai-factorio/internal/inbox"
)

type inboxMsg struct{}

// pollInbox runs `factory inbox` at most once a minute: it reads the open PRs, sorts what is new and sends the
// message. It is its own process, so no agent output can land on the screen.
func (m *model) pollInbox() tea.Cmd {
	if len(m.cli) == 0 || m.boxBusy || nowFn().Sub(m.boxAt) < time.Minute {
		return nil
	}
	m.boxBusy, m.boxAt = true, nowFn()
	argv := append([]string{m.cli[0], "inbox"}, m.cli[1:]...)
	logPath := filepath.Join(m.f.Dir, "logs", "inbox.log")
	return func() tea.Msg {
		var out io.Writer = io.Discard
		if os.MkdirAll(filepath.Dir(logPath), 0o755) == nil {
			if f, err := os.Create(logPath); err == nil {
				defer f.Close()
				out = f
			}
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // quitting the board does not end a triage
		_ = cmd.Run()                                        // the reason of a failure is in the log
		return inboxMsg{}
	}
}

// openItems is the PR items of c that wait for you; a finished change has none.
func openItems(c *change) []inbox.Item {
	if c.st.Status == "done" {
		return nil
	}
	return c.box.Open()
}

// picked is the chosen items of the inbox modal, or the highlighted one when none is chosen.
func (md *modal) picked(items []inbox.Item) []string {
	var out []string
	for _, it := range items {
		if md.chosen[it.ID] {
			out = append(out, it.ID)
		}
	}
	if len(out) == 0 && md.pick < len(items) {
		out = []string{items[md.pick].ID}
	}
	return out
}

func (m *model) openInbox(c *change) {
	if len(openItems(c)) == 0 {
		m.warn("nothing new on the PRs of " + c.st.Change)
		return
	}
	m.modal = &modal{kind: "inbox", step: c.st.Change, chosen: map[string]bool{}}
}

// inboxKey drives the list of PR items: choose, then fix, reply or ignore.
func (m *model) inboxKey(k tea.KeyMsg) tea.Cmd {
	md := m.modal
	c := m.curChange()
	if c == nil || c.st.Change != md.step || len(openItems(c)) == 0 {
		m.modal = nil
		return nil
	}
	items := openItems(c)
	md.pick = max(0, min(md.pick, len(items)-1))
	fix := func(from string) {
		m.modal = &modal{kind: "fix", step: md.step, list: nil, ids: md.picked(items), from: from,
			label: "Note for the builder (optional). Enter runs the fix round:"}
	}
	switch k.String() {
	case "esc", "ctrl+c", "q":
		m.modal = nil
	case "up", "k":
		md.pick = max(0, md.pick-1)
	case "down", "j":
		md.pick = min(md.pick+1, len(items)-1)
	case " ":
		md.chosen[items[md.pick].ID] = !md.chosen[items[md.pick].ID]
	case "f":
		fix("")
	case "r":
		if c.st.Size != config.Sizes[2] {
			m.warn("plan again is for large changes")
			return nil
		}
		fix("propose")
	case "p":
		it := items[md.pick]
		if it.Kind == inbox.Check || it.Kind == inbox.Conflict {
			m.warn("a " + it.Kind + " has nobody to reply to")
			return nil
		}
		m.modal = &modal{kind: "reply", step: md.step, ids: []string{it.ID}, text: strings.Join(strings.Fields(it.Draft), " "),
			label: "Your reply. Enter posts it on GitHub under your name:"}
	case "x":
		ids := md.picked(items)
		m.modal = nil
		return m.act("ignore", "--items", strings.Join(ids, ","))
	case "o":
		if u := items[md.pick].URL; strings.HasPrefix(u, "https://") {
			return m.openURL(u)
		}
	}
	return nil
}

// inboxView lists the items; the highlighted one shows its whole text, the suggestion and the draft.
func (m *model) inboxView(w, h int) string {
	md := m.modal
	bw := min(w-2, 90)
	c := m.curChange()
	if c == nil {
		return ""
	}
	items := openItems(c)
	pick := max(0, min(md.pick, len(items)-1))
	rows := max(3, min(8, h/3))
	from := max(0, min(pick-rows/2, len(items)-rows))
	var lines []string
	for i := from; i < min(len(items), from+rows); i++ {
		cur, mark := "  ", "[ ] "
		if i == pick {
			cur = "› "
		}
		if md.chosen[items[i].ID] {
			mark = "[x] "
		}
		sug := ""
		if s := items[i].Suggest; s != "" {
			sug = fg(cPurple, " → "+s)
		}
		lines = append(lines, cur+mark+clean(items[i].Title(), bw-22)+sug)
	}
	lines = append(lines, "")
	if pick < len(items) {
		it := items[pick]
		for _, l := range wrap(clean(it.Body, 600), bw-4, 6) {
			lines = append(lines, l)
		}
		for _, x := range [][2]string{{"why", it.Why}, {"draft", it.Draft}} {
			if x[1] != "" {
				lines = append(lines, "")
				for _, l := range wrap(x[0]+": "+clean(x[1], 400), bw-4, 3) {
					lines = append(lines, fg(cDim, l))
				}
			}
		}
	}
	keys := "space choose · f fix · p reply · x ignore · o open · esc close"
	if c.st.Size == config.Sizes[2] {
		keys = "space choose · f fix · r plan again · p reply · x ignore · o open · esc"
	}
	lines = append(lines, "", fg(cDim, keys))
	title := fmt.Sprintf("PR inbox · %s · %d", c.st.Change, len(items))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box(title, lines, bw, min(len(lines)+2, h), cPurple))
}
