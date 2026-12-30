// Package tui is `factory tui`: a board that reads the store every second. It has no state of its own;
// actions run the factory CLI itself (CONTRACTS section 10). It has its own layout and keys.
package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
	"ai-factorio/internal/inbox"
	"ai-factorio/internal/run"
	"ai-factorio/internal/sandbox"
)

var nowFn = time.Now // tests pin the clock

// Run opens the board. cli is the argv that runs this factory with the same --store/--pipeline flags.
func Run(f *config.Factory, p *config.Pipeline, cli []string) error {
	switch f.Theme { // auto: lipgloss reads the terminal background
	case "dark", "light":
		lipgloss.SetHasDarkBackground(f.Theme == "dark")
	}
	m := newModel(f, p, cli)
	m.reload()
	m.focus()
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func newModel(f *config.Factory, p *config.Pipeline, cli []string) *model {
	return &model{f: f, p: p, cli: cli, w: 120, h: 40, screen: 0, cache: map[string]logInfo{}}
}

type event struct {
	TS                        time.Time
	Step, Repo, Event, Detail string
	Round                     int
}

type change struct {
	st     run.State
	res    map[string]run.Result // <step>[--<repo>] -> result of its last round
	events []event
	box    inbox.Inbox // what waits on its PRs
	// gone: state.json says running, but no runner works on it (its process died: crash, full disk,
	// closed terminal). reload shows it as waiting "gone" so it lands in NEEDS YOU with r and A.
	gone bool
}

// card is one pipeline step of a change; per-repo steps have one entry per repo.
type card struct {
	step   config.Step
	repos  []string // "" for a per-change step
	unit   int      // index of its unit in the pipeline
	state  string   // pass | fail | running | pending
	note   string   // verdict and round, or per-repo marks
	round  int      // its last round (the highest of its repos)
	usd    float64
	credit float64
}

type modal struct {
	kind  string   // approve | answer | rerun | accept | start
	text  string   // note, answer or why
	list  []string // rerun: step ids; start: tickets
	pick  int
	step  string // accept: the step; repos: the ticket id
	label string // what the text field asks
	// repos (the picker for a ticket without a Repos: line): list = target repos, text = filter
	chosen map[string]bool
	// explore: the conversation number of each list row
	nums []int
	// inbox: step is the change; fix and reply: the items, and for fix the step to run from
	ids  []string
	from string
}

// tabs, left to right. The key of a tab is its place, from 1, so the number on the screen is the key.
var tabs = []struct {
	name   string
	screen int
}{{"Home", 0}, {"Board", 1}, {"Stage QA", stageScreen}, {"Docs", 2}, {"Costs", 3}, {"Archive", 4}, {"Stats", 5}}

// tabKey is the key that opens a screen.
func tabKey(screen int) string {
	for i, t := range tabs {
		if t.screen == screen {
			return strconv.Itoa(i + 1)
		}
	}
	return ""
}

type model struct {
	f      *config.Factory
	p      *config.Pipeline
	cli    []string
	w, h   int
	screen int // the screen of a tab, see tabs; not the number of its key

	changes []change
	sel     int // selected change
	cur     int // selected card

	modal *modal
	help  bool

	homeMenu bool   // home: the menu has the focus, not the tickets
	menu     int    // home: the selected menu item
	todo     string // home: the selected TO DO ticket; "" means the change sel
	pane     int    // board: 0 output, 1 events, 2 docs, 3 info

	ask string // "stop" | "prune" | "rmsbx": confirm in the footer

	flash    string
	flashBad bool
	flashAt  time.Time

	disk   int64 // free bytes on the store's disk; -1 unknown
	diskAt time.Time

	prs    map[string]string // change -> "merged" | "closed" when its PRs are, on GitHub (pollPRs)
	prAt   time.Time
	prBusy bool

	boxAt   time.Time // the last `factory inbox` run (pollInbox)
	boxBusy bool

	sbx     map[string]string // sandbox name -> status
	sbxOK   bool
	sbxAt   time.Time
	sbxBusy bool

	docs  docsState
	stats statsState
	stage stageState
	lv    *logState          // the open agent log (enter on a step), nil on the board
	cache map[string]logInfo // log path -> parsed tail, keyed by size
	frame int
}

// ── Loading ─────────────────────────────────────────────────────────────────

func groupOf(st run.State) int {
	switch st.Status {
	case "waiting":
		return 0
	case "running":
		return 1
	case "stopped":
		return 2
	}
	return 3 // done
}

// reload reads every change folder. Folders without a state.json are skipped.
func (m *model) reload() {
	dir := filepath.Join(m.f.Dir, "changes")
	ents, _ := os.ReadDir(dir)
	var cs []change
	for _, e := range ents {
		if c, err := loadChange(filepath.Join(dir, e.Name())); err == nil && c.st.Size != config.StageQA {
			cs = append(cs, c)
		}
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if gi, gj := groupOf(cs[i].st), groupOf(cs[j].st); gi != gj {
			return gi < gj
		}
		return cs[i].st.Updated.After(cs[j].st.Updated)
	})
	prev := ""
	if c := m.curChange(); c != nil {
		prev = c.st.Change
	}
	for i := range cs {
		markGone(&cs[i], filepath.Join(dir, cs[i].st.Change))
	}
	sort.SliceStable(cs, func(i, j int) bool { return groupOf(cs[i].st) < groupOf(cs[j].st) }) // a gone change moves up
	m.changes, m.sel = cs, 0
	for i, c := range cs {
		if c.st.Change == prev {
			m.sel = i
		}
	}
	if m.screen == 2 {
		m.loadDocs()
	}
	if m.screen == 5 {
		m.loadStats()
	}
	if m.screen == stageScreen {
		m.loadStage()
	}
}

// goneAfter: a running change without a pid (state.json from before D40) and with no new log or
// event for this long counts as gone. ponytail: a guess; agents and checks write output all the time.
const goneAfter = 30 * time.Minute

// markGone finds a change that says running but has no runner, and shows it as waiting "gone".
func markGone(c *change, dir string) {
	if c.st.Status != "running" {
		return
	}
	why := ""
	if c.st.PID != 0 {
		if !pidAlive(c.st.PID) {
			why = fmt.Sprintf("The runner process (pid %d) is gone: it crashed, the disk was full, or its terminal closed.", c.st.PID)
		}
	} else if last := lastActivity(dir); !last.IsZero() && nowFn().Sub(last) > goneAfter {
		why = fmt.Sprintf("No log or event for %s: the runner probably stopped.", shortDur(nowFn().Sub(last)))
	}
	if why != "" {
		c.gone = true
		c.st.Status, c.st.Waiting, c.st.Reason = "waiting", "gone", why
	}
}

// pidAlive: a process with this pid exists (EPERM means it exists but is not ours).
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// lastActivity is the newest write to events.jsonl or logs/ of a change.
func lastActivity(dir string) time.Time {
	var last time.Time
	paths := []string{filepath.Join(dir, "events.jsonl")}
	ents, _ := os.ReadDir(filepath.Join(dir, "logs"))
	for _, e := range ents {
		paths = append(paths, filepath.Join(dir, "logs", e.Name()))
	}
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(last) {
			last = st.ModTime()
		}
	}
	return last
}

// freeDisk is the free space on the store's disk, read at most every 10 s.
func (m *model) freeDisk() int64 {
	if !m.diskAt.IsZero() && nowFn().Sub(m.diskAt) < 10*time.Second {
		return m.disk
	}
	m.diskAt, m.disk = nowFn(), freeBytes(m.f.Dir)
	return m.disk
}

// freeBytes is the free space of the disk that holds dir, or -1. Tests replace it.
var freeBytes = func(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// anyRunning: a runner works on some change now (gone ones do not count).
func (m *model) anyRunning() bool {
	for _, c := range m.changes {
		if c.st.Status == "running" {
			return true
		}
	}
	return false
}

func loadChange(dir string) (change, error) {
	var c change
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c.st); err != nil {
		return c, err
	}
	c.box, _ = inbox.Load(dir)
	c.res = map[string]run.Result{}
	for name, round := range c.st.Runs {
		var r run.Result
		if b, err := os.ReadFile(filepath.Join(dir, "results", fmt.Sprintf("%s-r%d.json", name, round))); err == nil &&
			json.Unmarshal(b, &r) == nil {
			c.res[name] = r
		}
	}
	if f, err := os.Open(filepath.Join(dir, "events.jsonl")); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var e struct {
				TS, Step, Repo, Event, Detail string
				Round                         int
			}
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			t, _ := time.Parse(time.RFC3339Nano, e.TS)
			c.events = append(c.events, event{t, e.Step, e.Repo, e.Event, e.Detail, e.Round})
		}
	}
	return c, nil
}

func (m *model) curChange() *change {
	if m.sel < len(m.changes) {
		return &m.changes[m.sel]
	}
	return nil
}

// pipe is the pipeline of the size of change c (D38).
func (m *model) pipe(c *change) *config.Pipeline { return m.p.For(c.st.Size) }

func (m *model) dir(c *change) string { return filepath.Join(m.f.Dir, "changes", c.st.Change) }

// cards lays out the pipeline for one change, in pipeline order.
func (m *model) cards(c *change) []card {
	var out []card
	for ui, u := range m.pipe(c).Units {
		for _, s := range u {
			k := card{step: s, unit: ui, repos: []string{""}}
			if s.Per == "repo" {
				k.repos = c.st.Repos
			}
			var marks []string
			states := map[string]int{}
			for _, repo := range k.repos {
				n := cj.Name(s.ID, repo)
				round := c.st.Runs[n]
				k.round = max(k.round, round)
				st, v := "pending", ""
				if r, ok := c.res[n]; ok {
					v = r.Verdict
					st = map[bool]string{true: "pass", false: "fail"}[v == "pass"]
				} else if round > 0 && c.st.Status == "running" {
					st, v = "running", "running"
				} else if round > 0 {
					st, v = "fail", "no result"
				}
				if s.Kind == "human" && c.st.Status == "waiting" && c.st.Waiting == "human" && c.st.Cursor == ui {
					st, v = "fail", "you"
				}
				states[st]++
				for _, li := range m.logs(c, s.ID, repo) {
					k.usd += li.usd
					k.credit += li.credits
				}
				if len(k.repos) == 1 {
					if round > 0 && v != "" && v != "running" {
						v += fmt.Sprintf(" r%d", round)
					}
					marks = append(marks, v)
				} else {
					marks = append(marks, shortRepo(repo)+" "+symOf(st))
				}
			}
			switch {
			case states["running"] > 0:
				k.state = "running"
			case states["fail"] > 0:
				k.state = "fail"
			case states["pass"] == len(k.repos):
				k.state = "pass"
			default:
				k.state = "pending"
			}
			if s.Kind == "human" && k.state == "pending" {
				marks = []string{"you"}
			}
			k.note = strings.Join(marks, " ")
			out = append(out, k)
		}
	}
	return out
}

func (m *model) selCard(c *change) (card, bool) {
	cs := m.cards(c)
	if len(cs) == 0 {
		return card{}, false
	}
	m.cur = max(0, min(m.cur, len(cs)-1))
	return cs[m.cur], true
}

// focusRepo is the repo a card's log and details show: the one that runs now, else the first that
// failed, else the last that ran.
// ponytail: one repo per card view; add a repo switch key if multi-repo changes need both logs side by side.
func focusRepo(c *change, k card) string {
	if c.st.Status == "running" {
		for _, repo := range k.repos {
			n := cj.Name(k.step.ID, repo)
			if _, ok := c.res[n]; !ok && c.st.Runs[n] > 0 {
				return repo
			}
		}
	}
	last := k.repos[0]
	for _, repo := range k.repos {
		n := cj.Name(k.step.ID, repo)
		if r, ok := c.res[n]; ok && r.Verdict != "pass" {
			return repo
		}
		if c.st.Runs[n] > 0 {
			last = repo
		}
	}
	return last
}

func (m *model) canAccept(c *change, k card) bool {
	if c.st.Waiting != "escalate" && c.st.Waiting != "halt" {
		return false
	}
	return k.unit == c.st.Cursor && k.state == "fail" && c.st.Status == "waiting"
}

// tickets that have no change yet: the start list.
func (m *model) newTickets() []string {
	started := map[string]bool{}
	for _, c := range m.changes {
		started[c.st.Ticket] = true
	}
	g, _ := filepath.Glob(filepath.Join(m.f.Dir, "tickets", "*.md"))
	var out []string
	for _, p := range g {
		id := strings.TrimSuffix(filepath.Base(p), ".md")
		if !started[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// nextTicket writes tickets/T-<n+1>.md from a template and returns its path.
func (m *model) nextTicket() (string, error) {
	id := sandbox.NextTicketID(m.f.Dir, m.f.Prefix) // skips the Ids that exploration conversations reserved
	p := filepath.Join(m.f.Dir, "tickets", id+".md")
	// Repos: left empty on purpose: start then asks which repos (the picker), instead of a default of every repo
	body := fmt.Sprintf("Id: %s\nTitle: \nRepos: \n\n<What must change, and why.>\n\n## Acceptance criteria\n- \n\n## Proof\n- <How the agent must show you that it works.>\n",
		id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(body), 0o644)
}

// ── Update ──────────────────────────────────────────────────────────────────

type tick struct{}
type done struct {
	line string
	bad  bool
}
type prMsg map[string]string

type sbxMsg struct {
	st map[string]string
	ok bool
}

func every() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tick{} }) }

func (m *model) Init() tea.Cmd { return tea.Batch(every(), m.pollSbx(), m.pollPRs(), m.pollInbox()) }

// pollPRs asks GitHub, at most every 60 s, whether the PRs of the active changes are merged or closed:
// a PR merged by hand before the pipeline's merge step leaves the change waiting at an old step.
func (m *model) pollPRs() tea.Cmd {
	if m.prBusy || nowFn().Sub(m.prAt) < time.Minute {
		return nil
	}
	type job struct {
		change, gh string
		n          int
	}
	var jobs []job
	for _, c := range m.changes {
		if groupOf(c.st) == 3 {
			continue
		}
		for _, repo := range c.st.Repos {
			if n := c.st.PR[repo]; n > 0 && m.f.Repos[repo].GitHub != "" {
				jobs = append(jobs, job{c.st.Change, m.f.Repos[repo].GitHub, n})
			}
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	m.prBusy, m.prAt = true, nowFn()
	return func() tea.Msg {
		states := map[string][]string{}
		for _, j := range jobs {
			out, err := exec.Command("gh", "pr", "view", fmt.Sprint(j.n), "--repo", j.gh, "--json", "state", "--jq", ".state").Output()
			if err != nil {
				return prMsg(nil) // offline or no gh: show nothing rather than a guess
			}
			states[j.change] = append(states[j.change], strings.TrimSpace(string(out)))
		}
		res := prMsg{}
		for ch, ss := range states {
			switch {
			case !slices.ContainsFunc(ss, func(s string) bool { return s != "MERGED" }):
				res[ch] = "merged"
			case slices.Contains(ss, "CLOSED"):
				res[ch] = "closed"
			}
		}
		return res
	}
}

// pollSbx reads `sbx ls` in the background, at most every 10 s.
func (m *model) pollSbx() tea.Cmd {
	if m.sbxBusy || nowFn().Sub(m.sbxAt) < 10*time.Second {
		return nil
	}
	m.sbxBusy, m.sbxAt = true, nowFn()
	return func() tea.Msg {
		out, err := exec.Command("sbx", "ls").Output()
		if err != nil {
			return sbxMsg{}
		}
		st := map[string]string{}
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) >= 4 && strings.HasPrefix(f[0], sandbox.NamePrefix) {
				st[f[0]] = f[3] // NAME AGENT <icon> STATUS
			}
		}
		return sbxMsg{st, true}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tick:
		m.frame++
		m.reload()
		m.refreshLog()
		return m, tea.Batch(every(), m.pollSbx(), m.pollPRs(), m.pollInbox())
	case prMsg:
		m.prBusy = false
		if msg != nil {
			m.prs = msg
		}
	case inboxMsg:
		m.boxBusy = false
		m.reload()
	case sbxMsg:
		m.sbxBusy, m.sbx, m.sbxOK = false, msg.st, msg.ok
	case stageMsg:
		for _, id := range msg.ids {
			delete(m.stage.sent, id)
		}
		return m.Update(msg.done)
	case done:
		m.flash, m.flashBad, m.flashAt = clean(msg.line, 300), msg.bad, nowFn()
		m.reload()
	case tea.KeyMsg:
		if m.lv != nil {
			return m, m.logKey(msg)
		}
		if m.modal != nil {
			return m, m.modalKey(msg)
		}
		if m.help {
			m.help = false
			if msg.String() == "q" {
				return m, tea.Quit
			}
			return m, nil
		}
		if m.ask != "" {
			a := m.ask
			m.ask = ""
			if msg.String() != "y" {
				return m, nil
			}
			switch a {
			case "stop":
				return m, m.act("stop")
			case "prune":
				return m, m.run("prune")
			case "rmsbx":
				return m, m.removeSandboxes()
			case "stagestop":
				return m, m.run("stop", run.StageRun(m.stage.sel))
			case "stageskip":
				ids := m.stageTargets()
				m.stage.picked = nil
				return m, m.run("stage", append([]string{"skip"}, ids...)...)
			}
			return m, nil
		}
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *model) say(s string)  { m.flash, m.flashBad, m.flashAt = clean(s, 300), false, nowFn() }
func (m *model) warn(s string) { m.flash, m.flashBad, m.flashAt = clean(s, 300), true, nowFn() }

// focus selects the card that needs attention: the first failing or running step, else the last that passed.
func (m *model) focus() {
	m.cur = 0
	c := m.curChange()
	if c == nil {
		return
	}
	for i, k := range m.cards(c) {
		if k.state == "fail" || k.state == "running" {
			m.cur = i
			return
		}
		if k.state == "pass" {
			m.cur = i
		}
	}
}

// active is the number of changes on the board: all but done. Done ones sort last (reload), so the
// board is changes[:active] and the archive is changes[active:].
func (m *model) active() int {
	n := 0
	for _, c := range m.changes {
		if groupOf(c.st) < 3 {
			n++
		}
	}
	return n
}

// moveSel moves within the board (screens 1-3) or within the archive (screen 4).
func (m *model) moveSel(d int) {
	lo, hi := 0, m.active()-1
	if m.screen == 0 {
		hi += len(m.shown(3)) // home: done today too
	}
	if m.screen == 4 {
		lo, hi = m.active(), len(m.changes)-1
	}
	if hi >= lo {
		m.sel = max(lo, min(m.sel+d, hi))
		m.focus()
		m.docs.idx, m.docs.scroll = 0, 0
		if m.screen == 2 {
			m.loadDocs()
		}
	}
}

func (m *model) key(k string) tea.Cmd {
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "?":
		m.help = true
		return nil
	case "1", "2", "3", "4", "5", "6", "7":
		was := m.screen
		m.screen = tabs[k[0]-'1'].screen
		if (m.screen == 1 || m.screen == 3) && m.sel >= m.active() || m.screen == 4 && was != 4 ||
			m.screen == 0 && m.sel >= m.active()+len(m.shown(3)) {
			m.sel = m.active() // board: first active change; archive: first done one
			if m.screen != 4 {
				m.sel = 0
			}
			m.focus()
		}
		if m.screen == 2 {
			m.loadDocs()
		}
		if m.screen == 5 {
			m.stats.scroll = 0
			m.loadStats()
		}
		if m.screen == stageScreen {
			m.loadStage()
		}
		return nil
	case "X": // the skill lab of this store (D47)
		argv := append([]string{m.cli[0], "lab"}, m.cli[1:]...)
		return tea.ExecProcess(exec.Command(argv[0], argv[1:]...), func(err error) tea.Msg {
			if err != nil {
				return done{"lab: " + err.Error(), true}
			}
			return done{"back from the lab · reports are in " + filepath.Join("lab", filepath.Base(m.f.Dir), "reports"), false}
		})
	case "L": // exploration: pick a conversation to resume (or start the first)
		return m.exploreList()
	case "N": // exploration: a new conversation, with an optional label
		m.modal = &modal{kind: "explorenew", label: "Topic of the new conversation (optional, for example: address tags):"}
		return nil
	case "n":
		m.modal = &modal{kind: "start", list: append([]string{"+ new ticket"}, m.newTickets()...)}
		return nil
	case "M": // switch the mode for new changes and explore; a running or waiting change keeps its own
		if len(m.f.Modes) == 0 {
			m.warn("this store has no modes: in factory.yaml")
			return nil
		}
		md := &modal{kind: "mode"}
		for n := range m.f.Modes {
			md.list = append(md.list, n)
		}
		sort.Strings(md.list)
		md.pick = max(0, slices.Index(md.list, m.f.ModeName))
		m.modal = md
		return nil
	case "P":
		m.ask = "prune"
		return nil
	case "R":
		if m.anyRunning() {
			m.warn("a change is running: remove the sandboxes when nothing runs")
			return nil
		}
		m.ask = "rmsbx"
		return nil
	case "E":
		return m.edit(filepath.Join(m.f.Dir, "factory.yaml"), "factory.yaml saved · the next step uses it")
	}
	if m.screen == 0 {
		if cmd, ok := m.homeKey(k); ok {
			return cmd
		}
	}
	if m.screen == 2 {
		if cmd, ok := m.docsKey(k); ok {
			return cmd
		}
	}
	if m.screen == stageScreen {
		if cmd, ok := m.stageKey(k); ok {
			return cmd
		}
	}
	if m.screen == 5 && m.statsKey(k) {
		return nil
	}
	if m.screen == 4 {
		switch k {
		case "enter": // the archived change's documents
			m.screen = 2
			m.docs.idx, m.docs.scroll = 0, 0
			m.loadDocs()
			return nil
		case "o":
			if c := m.curChange(); c != nil {
				return m.openPRs(c)
			}
		}
	}
	switch k {
	case "up", "k":
		m.moveSel(-1)
	case "down", "j":
		m.moveSel(1)
	case "tab":
		for i := 1; i <= len(m.changes); i++ {
			if j := (m.sel + i) % len(m.changes); groupOf(m.changes[j].st) == 0 {
				m.sel, m.screen = j, 1
				m.focus()
				break
			}
		}
	}
	c := m.curChange()
	if c == nil || m.screen != 1 && !(m.screen == 0 && (k == "v" || k == "i")) { // home: v accepts, i opens the PR inbox
		return nil
	}
	switch k {
	case "left", "h":
		m.cur = max(m.cur-1, 0)
	case "right", "l":
		m.cur++
	case "t":
		m.pane = (m.pane + 1) % 4
	case "enter":
		if m.pane == 2 { // the docs pane: the Docs screen
			return m.key(tabKey(2))
		}
		if m.pane == 1 {
			return m.openEvents(c)
		}
		if kd, ok := m.selCard(c); ok {
			return m.openLog(c, kd)
		}
	case "a":
		if c.st.Waiting == "approve" {
			m.modal = &modal{kind: "approve", label: "Note for the next agent (optional):"}
		}
	case "A":
		if c.st.Status == "waiting" || c.st.Status == "stopped" {
			m.modal = &modal{kind: "answer", label: "Your answer (it goes to intake.md and the next agent):"}
		}
	case "r":
		if c.st.Status != "running" {
			var ids []string
			for _, kd := range m.cards(c) {
				if kd.step.Kind != "human" {
					ids = append(ids, kd.step.ID)
				}
			}
			m.modal = &modal{kind: "rerun", list: ids, pick: max(0, min(m.cur, len(ids)-1)), label: "Note for the agent (optional):"}
		}
	case "v":
		if kd, ok := m.selCard(c); ok && m.canAccept(c, kd) {
			m.modal = &modal{kind: "accept", step: kd.step.ID, label: "Why do you accept it? (goes to intake.md)"}
		}
	case "x":
		if c.st.Status == "running" {
			m.ask = "stop"
		}
	case "o":
		return m.openPRs(c)
	case "i":
		m.openInbox(c)
	case "F":
		if why := m.finishWhy(c); why != "" {
			return m.act("finish", "--why", why)
		}
	case "c":
		return m.edit(filepath.Join(m.dir(c), "checks.yaml"), "checks.yaml saved · r reruns from build")
	}
	return nil
}

func editText(s string, k tea.KeyMsg) string {
	switch k.Type {
	case tea.KeyRunes:
		return s + strings.NewReplacer("\n", " ", "\r", "", "\t", " ").Replace(string(k.Runes))
	case tea.KeySpace:
		return s + " "
	case tea.KeyBackspace:
		if r := []rune(s); len(r) > 0 {
			return string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		return ""
	}
	return s
}

// targetRepos are the repos a change may name: the ones with a github: line (the others are context only).
func (m *model) targetRepos() []string {
	var out []string
	for name, r := range m.f.Repos {
		if r.GitHub != "" {
			out = append(out, name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// visible is the repo list under the filter.
func (md *modal) visible() []string {
	var out []string
	for _, r := range md.list {
		if strings.Contains(strings.ToLower(r), strings.ToLower(strings.TrimSpace(md.text))) {
			out = append(out, r)
		}
	}
	return out
}

// repoKey drives the repo picker: type to filter, space to select, enter to start with the selection
// (or with the highlighted repo when nothing is selected).
func (m *model) repoKey(k tea.KeyMsg) tea.Cmd {
	md := m.modal
	vis := md.visible()
	md.pick = max(0, min(md.pick, len(vis)-1))
	switch {
	case k.String() == "esc" || k.String() == "ctrl+c":
		m.modal = nil
	case k.String() == "up":
		md.pick = max(0, md.pick-1)
	case k.String() == "down":
		md.pick = max(0, min(md.pick+1, len(vis)-1))
	case k.Type == tea.KeySpace:
		if len(vis) > 0 {
			md.chosen[vis[md.pick]] = !md.chosen[vis[md.pick]]
		}
	case k.String() == "enter":
		var rs []string
		for _, r := range md.list {
			if md.chosen[r] {
				rs = append(rs, r)
			}
		}
		if len(rs) == 0 && len(vis) > 0 {
			rs = []string{vis[md.pick]}
		}
		if len(rs) == 0 {
			m.warn("no repo matches the filter")
			return nil
		}
		m.modal = nil
		return m.run("start", md.step, "--repos", strings.Join(rs, ","))
	default:
		md.text = editText(md.text, k)
		md.pick = 0
	}
	return nil
}

func (m *model) modalKey(k tea.KeyMsg) tea.Cmd {
	md := m.modal
	switch md.kind {
	case "repos":
		return m.repoKey(k)
	case "inbox":
		return m.inboxKey(k)
	}
	switch k.String() {
	case "esc", "ctrl+c":
		m.modal = nil
		return nil
	case "up", "down":
		if len(md.list) > 0 {
			md.pick = max(0, min(md.pick+map[string]int{"up": -1, "down": 1}[k.String()], len(md.list)-1))
		}
		return nil
	case "e":
		if md.kind == "start" {
			return m.editTicket(md)
		}
	case "enter":
		m.modal = nil
		t := strings.TrimSpace(md.text)
		switch md.kind {
		case "fix":
			args := []string{"--items", strings.Join(md.ids, ","), "--note", t}
			if md.from != "" {
				args = append(args, "--from", md.from)
			}
			return m.run("fix", append([]string{md.step}, args...)...)
		case "reply":
			if t == "" {
				m.warn("write a reply first")
				m.modal = md
				return nil
			}
			return m.run("reply", md.step, "--items", md.ids[0], "--text", t)
		case "stageadd":
			if t == "" {
				return nil
			}
			return m.run("stage", "add", t)
		case "stageanswer":
			if t == "" {
				m.warn("write an answer first")
				m.modal = md
				return nil
			}
			return m.stageStart([]string{md.step}, "--answer", t)
		case "approve":
			return m.act("approve", "--note", t)
		case "answer":
			if t == "" {
				m.warn("write an answer first")
				m.modal = md
				return nil
			}
			return m.act("resume", "--answer", t)
		case "rerun":
			return m.act("resume", "--from", md.list[md.pick], "--answer", t)
		case "accept":
			if t == "" {
				m.warn("say why you accept it")
				m.modal = md
				return nil
			}
			return m.act("accept", md.step, "--why", t)
		case "mode":
			m.setMode(md.list[md.pick])
			return nil
		case "explorenew":
			if t == "" {
				return m.explore("--new")
			}
			return m.explore("--new", "--label", t)
		case "explore":
			if md.nums[md.pick] < 0 { // the "new conversation" row
				m.modal = &modal{kind: "explorenew", label: "Topic of the new conversation (optional, for example: address tags):"}
				return nil
			}
			ss, _ := sandbox.ListExplore(m.f.Dir)
			for _, s := range ss {
				if s.N == md.nums[md.pick] && s.Open {
					m.modal = md
					m.warn(fmt.Sprintf("conversation %d is open in another terminal: pick another or start a new one", s.N))
					return nil
				}
			}
			return m.explore("--session", fmt.Sprint(md.nums[md.pick]))
		case "start":
			if md.pick == 0 {
				return m.editTicket(md)
			}
			id := md.list[md.pick]
			b, _ := os.ReadFile(filepath.Join(m.f.Dir, "tickets", id+".md"))
			// a review takes its repos from the PR: lines, so there is nothing to pick
			if len(run.TicketRepos(string(b))) == 0 && run.TicketSize(string(b)) != config.Review {
				// the ticket names no repo: ask, like the old flow's REPO=
				m.modal = &modal{kind: "repos", step: id, list: m.targetRepos(), chosen: map[string]bool{}}
				return nil
			}
			return m.run("start", id)
		}
		return nil
	}
	if md.kind != "start" {
		md.text = editText(md.text, k)
	}
	return nil
}

// setMode loads factory.yaml again under the mode and points the commands the board starts at it.
// The choice lasts until the board closes; mode: in factory.yaml is the default for the next start.
func (m *model) setMode(name string) {
	f, err := config.LoadFactoryMode(m.f.Dir, name)
	if err != nil {
		m.warn(err.Error())
		return
	}
	m.f = f
	sandbox.NamePrefix = sandbox.PrefixFor(f.Dir, name)
	cli := slices.Clone(m.cli)
	if i := slices.Index(cli, "--mode"); i >= 0 && i+1 < len(cli) {
		cli[i+1] = name
	} else {
		cli = append(cli, "--mode", name)
	}
	m.cli = cli
	config.SaveLastMode(f.Dir, name)
	m.say("mode " + name + ": new changes and explore use it · a running change keeps its own")
}

// edit opens path in $EDITOR and flashes msg when the editor closes.
func (m *model) edit(path, msg string) tea.Cmd {
	c := exec.Command("sh", "-c", `exec ${EDITOR:-vi} "$1"`, "_", path)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			return done{"editor: " + err.Error(), true}
		}
		return done{msg, false}
	})
}

// removeSandboxes removes this store's sandboxes: the only way to give their disk files back to the
// host (prune frees space inside them only). The next step creates them again.
func (m *model) removeSandboxes() tea.Cmd {
	names := []string{}
	for _, k := range []string{"thinker", "builder", "checker", "lab"} {
		if m.sbx[sandbox.NamePrefix+k] != "" {
			names = append(names, sandbox.NamePrefix+k)
		}
	}
	if len(names) == 0 {
		m.warn("no sandbox of this store to remove")
		return nil
	}
	m.say("removing " + strings.Join(names, " "))
	return func() tea.Msg {
		out, err := exec.Command("sbx", append([]string{"rm", "-f"}, names...)...).CombinedOutput()
		if err != nil {
			return done{"sbx rm: " + clean(string(out), 200), true}
		}
		return done{fmt.Sprintf("removed %d sandboxes · the next step creates them again", len(names)), false}
	}
}

// editTicket opens the picked ticket, or a new one from the template, in $EDITOR.
func (m *model) editTicket(md *modal) tea.Cmd {
	m.modal = nil
	p := ""
	if md.pick == 0 {
		var err error
		if p, err = m.nextTicket(); err != nil {
			m.warn(err.Error())
			return nil
		}
	} else {
		p = filepath.Join(m.f.Dir, "tickets", md.list[md.pick]+".md")
	}
	c := exec.Command("sh", "-c", `exec ${EDITOR:-vi} "$1"`, "_", p)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			return done{"editor: " + err.Error(), true}
		}
		return done{"saved " + filepath.Base(p) + " · n then enter starts it", false}
	})
}

// exploreArgv is `factory explore <args>` with the same --store/--pipeline flags; the command comes first.
func exploreArgv(cli []string, args ...string) []string {
	return append(append([]string{cli[0], "explore"}, cli[1:]...), args...)
}

// exploreList opens the conversations of this store: pick one to resume, or start a new one.
func (m *model) exploreList() tea.Cmd {
	ss, err := sandbox.ListExplore(m.f.Dir)
	if err != nil {
		m.warn(err.Error())
		return nil
	}
	if len(ss) == 0 {
		m.modal = &modal{kind: "explorenew", label: "First conversation. Topic (optional, for example: address tags):"}
		return nil
	}
	md := &modal{kind: "explore"}
	for _, s := range ss {
		label := s.Label
		if label == "" {
			label = "(no label)"
		}
		row := fmt.Sprintf("%d · %s · %s · started %s", s.N, label, s.Ticket, s.Started.Format("Jan 2 15:04"))
		if s.Open {
			row += " · OPEN in another terminal"
		}
		md.list, md.nums = append(md.list, row), append(md.nums, s.N)
	}
	md.list, md.nums = append(md.list, "+ new conversation"), append(md.nums, -1)
	md.pick = len(ss) - 1 // the latest
	m.modal = md
	return nil
}

// explore hands the terminal to an exploration conversation (an agent in the thinker sandbox) and comes back on exit.
func (m *model) explore(args ...string) tea.Cmd {
	argv := exploreArgv(m.cli, args...)
	return tea.ExecProcess(exec.Command(argv[0], argv[1:]...), func(err error) tea.Msg {
		if err != nil {
			return done{"explore: " + err.Error(), true}
		}
		return done{"back from exploration · n then enter starts a ticket", false}
	})
}

// act runs `factory <verb> <change> [args]` for the selected change.
func (m *model) act(verb string, args ...string) tea.Cmd {
	c := m.curChange()
	if c == nil {
		return nil
	}
	return m.run(verb, append([]string{c.st.Change}, args...)...)
}

// run starts `factory <verb> <args>` in the background, output to the store's logs/tui-<verb>.log.
// The runner keeps going after the TUI quits; the board picks up its progress from the files.
func (m *model) run(verb string, args ...string) tea.Cmd {
	logPath := filepath.Join(m.f.Dir, "logs", "tui-"+verb+".log")
	argv := append(append([]string{m.cli[0], verb}, m.cli[1:]...), args...) // the command comes first
	what := strings.TrimSpace(verb + " " + strings.Join(args[:min(len(args), 1)], ""))
	m.say(what + ": started")
	return func() tea.Msg {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			return done{err.Error(), true}
		}
		out, err := os.Create(logPath)
		if err != nil {
			return done{err.Error(), true}
		}
		defer out.Close()
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // own session: closing the terminal does not kill the runner
		err = cmd.Run()
		b, _ := os.ReadFile(logPath)
		last := strings.TrimSpace(string(b))
		if i := strings.LastIndex(last, "\n"); i >= 0 {
			last = last[i+1:]
		}
		return done{what + ": " + last, err != nil}
	}
}

func (m *model) openPRs(c *change) tea.Cmd {
	var urls []string
	for _, repo := range c.st.Repos {
		if n := c.st.PR[repo]; n > 0 {
			urls = append(urls, fmt.Sprintf("https://github.com/%s/pull/%d", m.f.Repos[repo].GitHub, n))
		}
	}
	if len(urls) == 0 {
		m.warn("no PR yet")
		return nil
	}
	return m.openURL(urls...)
}

func (m *model) openURL(urls ...string) tea.Cmd {
	return func() tea.Msg {
		if err := exec.Command("open", urls...).Run(); err != nil {
			return done{"open: " + err.Error(), true}
		}
		return done{"opened " + strings.Join(urls, " "), false}
	}
}
