package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/glamour/v2"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	cj "dwizard-factory/internal/ctx"
)

// ── Agent logs ──────────────────────────────────────────────────────────────

// logInfo is what the board needs from one agent log: cost and model. Cached by file size.
type logInfo struct {
	size    int64
	usd     float64
	credits float64
	model   string
	mod     time.Time
}

var (
	usdRe   = regexp.MustCompile(`"total_cost_usd":([0-9.eE+-]+)`)
	nanoRe  = regexp.MustCompile(`"totalNanoAiu":([0-9.eE+-]+)`)
	modelRe = regexp.MustCompile(`"model":"([^"]+)"`)
)

func lastFloat(re *regexp.Regexp, b []byte) float64 {
	all := re.FindAllSubmatch(b, -1)
	if len(all) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(string(all[len(all)-1][1]), 64)
	return v
}

// info parses one log, as the runner does (sandbox.parseCost): claude total_cost_usd, copilot nano-AIU / 1e9.
func (m *model) info(path string) logInfo {
	st, err := os.Stat(path)
	if err != nil {
		return logInfo{}
	}
	if li, ok := m.cache[path]; ok && li.size == st.Size() {
		return li
	}
	li := logInfo{size: st.Size(), mod: st.ModTime()}
	tail := tailBytes(path, 64<<10)
	li.usd = lastFloat(usdRe, tail)
	li.credits = lastFloat(nanoRe, tail) / 1e9
	if s := modelRe.FindSubmatch(headBytes(path, 64<<10)); s != nil {
		li.model = string(s[1])
	}
	m.cache[path] = li
	return li
}

// logs is every round's log info of one step and repo.
func (m *model) logs(c *change, step, repo string) []logInfo {
	n := cj.Name(step, repo)
	var out []logInfo
	for r := 1; r <= c.st.Runs[n]; r++ {
		out = append(out, m.info(filepath.Join(m.dir(c), "logs", fmt.Sprintf("%s-r%d.log", n, r))))
	}
	return out
}

// modelOf is "<agent>/<model>" of the last run of a step in any repo, or "-".
func (m *model) modelOf(c *change, step string) string {
	for _, s := range m.pipe(c).Units {
		for _, x := range s {
			if x.ID != step {
				continue
			}
			for _, repo := range append([]string{""}, c.st.Repos...) {
				if ls := m.logs(c, step, repo); len(ls) > 0 && ls[len(ls)-1].model != "" {
					return x.Agent + "/" + ls[len(ls)-1].model
				}
			}
		}
	}
	return "-"
}

func tailBytes(f string, size int64) []byte {
	fh, err := os.Open(f)
	if err != nil {
		return nil
	}
	defer fh.Close()
	i, _ := fh.Stat()
	off := max(i.Size()-size, 0)
	b := make([]byte, i.Size()-off)
	fh.ReadAt(b, off)
	return b
}

func headBytes(f string, size int) []byte {
	fh, err := os.Open(f)
	if err != nil {
		return nil
	}
	defer fh.Close()
	b := make([]byte, size)
	n, _ := fh.Read(b)
	return b[:n]
}

// ── Docs screen ─────────────────────────────────────────────────────────────

type docsState struct {
	files  []string // relative to the change folder
	idx    int
	scroll int
	maxTop int
	page   int
	raw    string   // the selected file, sanitised
	body   []string // raw rendered at width rw
	rw     int
}

// mdLines renders markdown for the terminal, word-wrapped to w columns.
// ponytail: renders on each width change, not per frame; no cache beyond docsState.body
func mdLines(src string, w int) []string {
	style := "light"
	if lipgloss.HasDarkBackground() {
		style = "dark"
	}
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(w))
	if err != nil {
		return strings.Split(src, "\n")
	}
	out, err := r.Render(src)
	if err != nil {
		return strings.Split(src, "\n")
	}
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

// loadDocs lists the readable files of the selected change: ticket, intake, checks, plan, reports.
func (m *model) loadDocs() {
	c := m.curChange()
	d := &m.docs
	was := ""
	if d.idx < len(d.files) {
		was = d.files[d.idx]
	}
	d.files, d.body, d.raw, d.rw = nil, nil, "", 0
	if c == nil {
		return
	}
	dir := m.dir(c)
	d.files = docFiles(dir)
	for i, f := range d.files {
		if f == was {
			d.idx = i
		}
	}
	d.idx = min(d.idx, max(len(d.files)-1, 0))
	if d.idx < len(d.files) {
		b, _ := os.ReadFile(filepath.Join(dir, d.files[d.idx]))
		// keep newlines: stripANSI would drop them, and glamour needs them
		d.raw = strings.ReplaceAll(ansiRe.ReplaceAllString(string(b), ""), "\t", "  ")
	}
}

// docFiles are the readable files of a change folder: ticket, intake, checks, plan, reports.
func docFiles(dir string) []string {
	var files []string
	for _, f := range []string{"ticket.md", "intake.md", "checks.yaml", "proposal.md", "design.md", "tasks.md", "brief.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			files = append(files, f)
		}
	}
	for _, g := range []string{"*.md", "reviews/*.md"} {
		ms, _ := filepath.Glob(filepath.Join(dir, g))
		sort.Strings(ms)
		for _, p := range ms {
			rel, _ := filepath.Rel(dir, p)
			if !has(files, rel) {
				files = append(files, rel)
			}
		}
	}
	return files
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (m *model) docsKey(k string) (tea.Cmd, bool) {
	d := &m.docs
	switch k {
	case "left", "right", "h", "l":
		d.idx = max(0, min(d.idx+map[string]int{"left": -1, "h": -1, "right": 1, "l": 1}[k], len(d.files)-1))
		d.scroll = 0
		m.loadDocs()
	case "up", "down", "j", "k", "pgdown", "pgup", " ", "b", "home", "end", "g", "G":
		page := max(d.page-1, 1)
		step := map[string]int{"down": 1, "j": 1, "up": -1, "k": -1, "pgdown": page, " ": page, "pgup": -page, "b": -page}[k]
		d.scroll = max(0, min(d.scroll+step, d.maxTop))
		if k == "home" || k == "g" {
			d.scroll = 0
		} else if k == "end" || k == "G" {
			d.scroll = d.maxTop
		}
	case "[", "]":
		m.moveSel(map[string]int{"[": -1, "]": 1}[k])
	case "enter", "e":
		c := m.curChange()
		if c == nil || d.idx >= len(d.files) {
			return nil, true
		}
		env, def := "PAGER", "less"
		if k == "e" {
			env, def = "EDITOR", "vi"
		}
		cmd := exec.Command("sh", "-c", `exec ${`+env+`:-`+def+`} "$1"`, "_", filepath.Join(m.dir(c), d.files[d.idx]))
		return tea.ExecProcess(cmd, func(error) tea.Msg { return done{} }), true
	default:
		return nil, false
	}
	return nil, true
}

func (m *model) docsView(w, h int) []string {
	c := m.curChange()
	if c == nil {
		return []string{fg(cDim, "no change selected")}
	}
	d := &m.docs
	title := lipgloss.NewStyle().Bold(true).Render(c.st.Change) + fg(cDim, "  "+strings.Join(c.st.Repos, ", "))
	lw := min(32, w/3)
	var fl []string
	for i, f := range d.files {
		row := fit(f, lw-2)
		if i == d.idx {
			row = lipgloss.NewStyle().Reverse(true).Render(row)
		}
		fl = append(fl, row)
	}
	if len(fl) == 0 {
		fl = []string{fg(cDim, "no files")}
	}
	rw, rh := w-lw, h-1
	var body []string
	name := "-"
	if d.idx < len(d.files) {
		name = d.files[d.idx]
		if d.rw != rw-2 {
			d.body, d.rw = mdLines(d.raw, rw-2), rw-2
		}
		for _, l := range d.body {
			body = append(body, fit(l, rw-2))
		}
	}
	d.maxTop, d.page = max(len(body)-(rh-2), 0), rh-2
	d.scroll = min(d.scroll, d.maxTop)
	end := min(d.scroll+rh-2, len(body))
	pos := ""
	if len(body) > rh-2 {
		pos = fmt.Sprintf(" · %d-%d of %d", d.scroll+1, end, len(body))
	}
	left := box("FILES", fl, lw, rh, cRule)
	right := box(name+pos, body[d.scroll:end], rw, rh, cRule)
	return append([]string{title}, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, left, right), "\n")...)
}

// ── Costs screen ────────────────────────────────────────────────────────────

func (m *model) agentSteps() []string {
	var ids []string
	for _, u := range m.p.Units {
		for _, s := range u {
			if s.Kind == "agent" && !slices.Contains(ids, s.ID) {
				ids = append(ids, s.ID)
			}
		}
	}
	return ids
}

func money(usd, credits float64) string {
	switch {
	case usd > 0 && credits > 0:
		return fmt.Sprintf("$%.2f+%.0fcr", usd, credits)
	case usd > 0:
		return fmt.Sprintf("$%.2f", usd)
	case credits > 0:
		return fmt.Sprintf("%.1fcr", credits)
	}
	return "—"
}

var shortStep = strings.NewReplacer("plan-review", "plan-rev")

func (m *model) costsView(w, h int) []string {
	ids := m.agentSteps()
	const cw = 10
	nameW := max(w-2-len(ids)*cw-2*cw, 14)
	head := fit("  change", nameW+2)
	for _, id := range ids {
		head += fit(shortStep.Replace(id), cw)
	}
	head += fit("total $", cw) + "credits"
	out := []string{fg(cDim, "Cost from the agent logs of every round: claude in $, copilot in credits."), "", fg(cDim, fit(head, w))}
	tot := map[string][2]float64{}
	var tu, tc float64
	for i, c := range m.changes {
		row := "  " + fit(clean(c.st.Change, nameW-1), nameW)
		var ru, rc float64
		for _, id := range ids {
			var u, cr float64
			for _, repo := range append([]string{""}, c.st.Repos...) {
				for _, li := range m.logs(&m.changes[i], id, repo) {
					u, cr = u+li.usd, cr+li.credits
				}
			}
			row += fit(money(u, cr), cw)
			t := tot[id]
			tot[id] = [2]float64{t[0] + u, t[1] + cr}
			ru, rc = ru+u, rc+cr
		}
		row += fit(fmt.Sprintf("$%.2f", ru), cw) + fmt.Sprintf("%.1f", rc)
		tu, tc = tu+ru, tc+rc
		if i == m.sel {
			row = lipgloss.NewStyle().Reverse(true).Render(fit(row, w))
		}
		out = append(out, row)
	}
	if len(m.changes) == 0 {
		out = append(out, fg(cDim, "  no changes"))
	}
	row := fit("  TOTAL", nameW+2)
	for _, id := range ids {
		row += fit(money(tot[id][0], tot[id][1]), cw)
	}
	out = append(out, lipgloss.NewStyle().Bold(true).Render(row+fit(fmt.Sprintf("$%.2f", tu), cw)+fmt.Sprintf("%.1f", tc)))
	return out
}

// today is the cost of the logs written today, over all changes.
func (m *model) today() (usd, credits float64) {
	y, mo, d := nowFn().Date()
	for i := range m.changes {
		c := &m.changes[i]
		for name, round := range c.st.Runs {
			for r := 1; r <= round; r++ {
				li := m.info(filepath.Join(m.dir(c), "logs", fmt.Sprintf("%s-r%d.log", name, r)))
				if yy, mm, dd := li.mod.Date(); yy == y && mm == mo && dd == d {
					usd, credits = usd+li.usd, credits+li.credits
				}
			}
		}
	}
	return
}
