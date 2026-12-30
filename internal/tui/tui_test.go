package tui

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"ai-factorio/internal/config"
	"ai-factorio/internal/run"
	"ai-factorio/internal/sandbox"
	"ai-factorio/internal/stats"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

const pipelineYAML = `version: 1
steps:
  - { id: intake, per: change, kind: agent, skill: intake, agent: copilot, sandbox: thinker, gate: approve,
      done: { result: true }, verdict: { pass: next, unclear: halt } }
  - { id: apply, per: repo, kind: agent, skill: apply, agent: copilot, sandbox: builder, done: { result: true } }
  - { id: ci, per: repo, kind: cmd, run: "{checks.build}", sandbox: builder, done: { cmd: true },
      on_fail: { back_to: apply, max_rounds: 3 } }
  - { id: qa, per: repo, kind: agent, skill: review, agent: copilot, sandbox: checker, done: { result: true } }
  - { id: merge, per: repo, kind: human, gate: human }
`

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

const claudeLog = `{"type":"system","subtype":"init","model":"claude-haiku-5-5"}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"curl -s localhost:8080/notes","description":"List notes"}}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"QA could not start the service: port in use."}]}}
{"type":"result","result":"not-verified: 1 check","total_cost_usd":0.04}
`

const copilotLog = `{"type":"assistant.message","data":{"model":"claude-haiku-5.5","content":"I will add the endpoint."}}
{"type":"tool.execution_start","data":{"toolName":"bash","arguments":{"command":"go test ./...","description":"Run tests"}}}
{"type":"session.usage_checkpoint","data":{"totalNanoAiu":2500000000}}
`

// fixture: one change per group. Files as the runner writes them (CONTRACTS section 4).
var fixture = map[string]string{
	"factory.yaml": "version: 1\nskillsets: s\nskillset: x\nbudget: { change_usd: 30, change_credits: 300 }\n" +
		"repos: { dwizard-mock: { path: ../m, github: o/dwizard-mock }, dwizard-mock-client: { path: ../c, github: o/dwizard-mock-client } }\n",
	"tickets/T-1.md": "Id: T-1\n", "tickets/T-2.md": "Id: T-2\n", "tickets/T-3.md": "Id: T-3\n", "tickets/T-9.md": "Id: T-9\n",

	"changes/delete-a-note/state.json": `{"change":"delete-a-note","ticket":"T-1","repos":["dwizard-mock"],"status":"waiting",
		"waiting":"escalate","reason":"qa--dwizard-mock not-verified: no run of the service","cursor":3,
		"runs":{"intake":1,"apply--dwizard-mock":1,"ci--dwizard-mock":1,"qa--dwizard-mock":1},
		"pr":{"dwizard-mock":5},"cost_usd":0.4,"credits":2.5,"updated":"2026-12-17T10:00:00Z"}`,
	"changes/delete-a-note/results/intake-r1.json":              `{"step":"intake","round":1,"verdict":"pass","summary":"ok"}`,
	"changes/delete-a-note/results/apply--dwizard-mock-r1.json": `{"step":"apply","repo":"dwizard-mock","round":1,"verdict":"pass","summary":"ok"}`,
	"changes/delete-a-note/results/ci--dwizard-mock-r1.json":    `{"step":"ci","repo":"dwizard-mock","round":1,"verdict":"pass","summary":"exit 0"}`,
	"changes/delete-a-note/results/qa--dwizard-mock-r1.json": `{"step":"qa","repo":"dwizard-mock","round":1,"verdict":"not-verified",
		"summary":"1 check not verified","feedback":"Proof step 1: the service did not start (port in use)."}`,
	"changes/delete-a-note/logs/qa--dwizard-mock-r1.log":    claudeLog,
	"changes/delete-a-note/logs/apply--dwizard-mock-r1.log": copilotLog,
	"changes/delete-a-note/intake.md":                       "# Intake\nVerdict: pass\n",
	"changes/delete-a-note/events.jsonl": `{"ts":"2026-12-17T09:00:00Z","step":"","repo":"","round":0,"event":"start","detail":"ticket T-1"}
{"ts":"2026-12-17T09:50:00Z","step":"qa","repo":"dwizard-mock","round":1,"event":"result","detail":"not-verified: 1 check not verified"}
{"ts":"2026-12-17T10:00:00Z","step":"","repo":"","round":0,"event":"escalate","detail":"qa--dwizard-mock not-verified"}
`,

	"changes/tags/state.json": `{"change":"tags","ticket":"T-2","repos":["dwizard-mock","dwizard-mock-client"],"status":"running",
		"size":"large","cursor":1,"runs":{"intake":1,"apply--dwizard-mock":2,"apply--dwizard-mock-client":1},"cost_usd":0.2,"credits":7,"updated":"2026-12-17T11:58:00Z"}`,
	"changes/tags/results/intake-r1.json":                     `{"step":"intake","round":1,"verdict":"pass","summary":"ok"}`,
	"changes/tags/results/apply--dwizard-mock-client-r1.json": `{"step":"apply","repo":"dwizard-mock-client","round":1,"verdict":"pass","summary":"ok"}`,
	"changes/tags/events.jsonl": `{"ts":"2026-12-17T11:58:00Z","step":"apply","repo":"dwizard-mock","round":2,"event":"start","detail":""}
`,

	"changes/version/state.json": `{"change":"version","ticket":"T-3","repos":["dwizard-mock"],"status":"done","cursor":5,
		"runs":{"intake":1},"pr":{"dwizard-mock":1},"cost_usd":1.6,"updated":"2026-12-17T08:00:00Z"}`,
}

func rig(t *testing.T) *model {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	nowFn = func() time.Time { return now }
	t.Cleanup(func() { nowFn = time.Now })
	disk := freeBytes
	freeBytes = func(string) int64 { return 120 << 30 }
	t.Cleanup(func() { freeBytes = disk })
	store := t.TempDir()
	for name, body := range fixture {
		p := filepath.Join(store, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, now, now)
	}
	pp := filepath.Join(store, "pipeline.yaml")
	if err := os.WriteFile(pp, []byte(pipelineYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := config.LoadFactory(store)
	if err != nil {
		t.Fatal(err)
	}
	p, err := config.LoadPipeline(pp)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(f, p, nil)
	m.reload()
	m.screen = 1 // the tests start on the board; TestHome opens home
	return m
}

func TestBoardGolden(t *testing.T) {
	m := rig(t)
	if len(m.changes) != 3 || groupOf(m.changes[0].st) != 0 || groupOf(m.changes[1].st) != 1 || groupOf(m.changes[2].st) != 3 {
		t.Fatalf("groups wrong: %d changes", len(m.changes))
	}
	m.cur = 4 // qa: the failing step
	for _, sz := range [][2]int{{90, 30}, {120, 34}, {200, 50}} {
		m.w, m.h = sz[0], sz[1]
		got := m.View()
		for i, l := range strings.Split(got, "\n") {
			if lipgloss.Width(l) != m.w {
				t.Errorf("%dx%d line %d is %d wide", m.w, m.h, i, lipgloss.Width(l))
			}
		}
		golden(t, fmt.Sprintf("board-%dx%d.golden", sz[0], sz[1]), got)
	}
	m.w, m.h = 120, 34
	m.key("down") // the running change
	golden(t, "board-running.golden", m.View())
	m.key("5")
	golden(t, "costs.golden", m.View())
	m.key("4")
	golden(t, "docs.golden", m.View())

	m.key("6") // archive: only the done change, selected
	if c := m.curChange(); c == nil || c.st.Change != "version" {
		t.Fatalf("archive must select the done change, got %+v", c)
	}
	golden(t, "archive.golden", m.View())
	m.key("up") // cannot leave the archive
	if m.curChange().st.Change != "version" {
		t.Fatal("up left the archive")
	}
	m.key("enter")
	if m.screen != 2 {
		t.Fatal("enter in the archive opens its docs")
	}
	m.key("2") // back on the board: an active change, never the done one
	if m.sel >= m.active() {
		t.Fatal("board selected a done change")
	}
}

// Home opens first: what needs you, the menu; enter opens the change on the board, the menu its screen.
func TestHome(t *testing.T) {
	m := rig(t)
	m.key("1")
	m.focus() // Run does it at start: the first change's failing step, so v works
	m.w, m.h = 120, 34
	got := m.View()
	for i, l := range strings.Split(got, "\n") {
		if lipgloss.Width(l) != m.w {
			t.Errorf("line %d is %d wide", i, lipgloss.Width(l))
		}
	}
	golden(t, "home.golden", got)
	m.w, m.h = 90, 30
	golden(t, "home-90x30.golden", m.View())
	m.key("v")
	if m.modal == nil || m.modal.kind != "accept" {
		t.Fatalf("v on home must accept the selected change: %+v", m.modal)
	}
	m.modal = nil
	m.w = 120
	m.key("right") // the done change of today
	if c := m.curChange(); c == nil || c.st.Change != "version" {
		t.Fatalf("home shows today's done change: %+v", c)
	}
	m.key("left")
	m.key("left") // running
	m.key("left") // to do: T-9 has no change
	m.key("v")
	if m.todo != "T-9" || m.modal != nil {
		t.Fatalf("a TO DO ticket has nothing to accept: %q %+v", m.todo, m.modal)
	}
	m.key("enter")
	if m.modal == nil || m.modal.kind != "start" || m.modal.list[m.modal.pick] != "T-9" {
		t.Fatalf("enter on a TO DO ticket opens the start dialog on it: %+v", m.modal)
	}
	m.modal = nil
	m.w = 90 // the list: T-9 is after the three changes
	m.key("up")
	if c := m.curChange(); m.todo != "" || c.st.Change != "version" {
		t.Fatalf("up leaves the TO DO list: %q %+v", m.todo, c)
	}
	m.key("up")
	m.key("enter")
	if m.screen != 1 || m.curChange().st.Change != "tags" {
		t.Fatalf("enter opens the change on the board: screen %d", m.screen)
	}
	m.key("1")
	m.key("tab")
	m.key("down")
	m.key("down")
	m.key("down")
	m.key("enter")
	if m.screen != 2 {
		t.Fatalf("the menu's Docs item opens docs: screen %d", m.screen)
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/tui -update to create)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs (check, then run with -update):\n%s", p, got)
	}
}

func TestAgentLines(t *testing.T) {
	m := rig(t)
	dir := filepath.Join(m.f.Dir, "changes", "delete-a-note", "logs")
	got := strings.Join(agentLines(filepath.Join(dir, "qa--dwizard-mock-r1.log"), 10, true), "\n")
	for _, w := range []string{"▸ Bash List notes", "QA could not start the service", "not-verified: 1 check"} {
		if !strings.Contains(got, w) {
			t.Errorf("claude log: want %q in\n%s", w, got)
		}
	}
	got = strings.Join(agentLines(filepath.Join(dir, "apply--dwizard-mock-r1.log"), 10, true), "\n")
	if !strings.Contains(got, "▸ bash Run tests") || !strings.Contains(got, "I will add the endpoint.") {
		t.Errorf("copilot log:\n%s", got)
	}
	li := m.info(filepath.Join(dir, "apply--dwizard-mock-r1.log"))
	if li.credits != 2.5 || li.model != "claude-haiku-5.5" {
		t.Errorf("copilot info: %+v", li)
	}
	if li := m.info(filepath.Join(dir, "qa--dwizard-mock-r1.log")); li.usd != 0.04 || li.model != "claude-haiku-5-5" {
		t.Errorf("claude info: %+v", li)
	}
}

func TestKeys(t *testing.T) {
	m := rig(t)
	c := m.curChange()
	m.cur = 3 // qa fails in the unit the change waits at
	if k, _ := m.selCard(c); !m.canAccept(c, k) {
		t.Fatal("qa should be acceptable")
	}
	m.cur = 0 // intake passed
	if k, _ := m.selCard(c); m.canAccept(c, k) {
		t.Fatal("a passed step must not be acceptable")
	}
	m.cur = 3
	m.key("v")
	if m.modal == nil || m.modal.kind != "accept" || m.modal.step != "qa" {
		t.Fatalf("v must open the accept modal: %+v", m.modal)
	}
	m.modalKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.modal == nil || !m.flashBad {
		t.Fatal("accept without why must stay open with a warning")
	}
	m.modal = nil
	m.key("n")
	if m.modal == nil || strings.Join(m.modal.list, ",") != "+ new ticket,T-9" {
		t.Fatalf("n lists tickets without a change: %+v", m.modal)
	}
	p, err := m.nextTicket()
	if err != nil || filepath.Base(p) != "T-10.md" {
		t.Fatalf("next ticket: %s %v", p, err)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "## Proof") {
		t.Error("ticket template needs a Proof section")
	}
}

func TestExploreArgv(t *testing.T) {
	cli := []string{"/bin/factory", "--store", "/st", "--pipeline", "/p.yaml"}
	if got := strings.Join(exploreArgv(cli), " "); got != "/bin/factory explore --store /st --pipeline /p.yaml" {
		t.Errorf("continue: %s", got)
	}
	if got := strings.Join(exploreArgv(cli, "--new", "--label", "address tags"), " "); got != "/bin/factory explore --store /st --pipeline /p.yaml --new --label address tags" {
		t.Errorf("new: %s", got)
	}
}

func TestRepoPicker(t *testing.T) {
	m := rig(t)
	m.cli = []string{"/bin/factory", "--store", m.f.Dir} // run() builds its command line from it; the test never runs it
	m.f.Repos = map[string]config.Repo{
		"svc-api": {GitHub: "o/svc-api"}, "svc-web": {GitHub: "o/svc-web"}, "third": {}, // third: context only
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// T-9 has no Repos: line: start opens the picker, not a failing start
	must(os.WriteFile(filepath.Join(m.f.Dir, "tickets", "T-9.md"), []byte("Id: T-9\nTitle: x\n\nbody\n"), 0o644))
	m.key("n")
	m.modalKey(tea.KeyMsg{Type: tea.KeyDown})
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("a ticket without Repos: must not start yet")
	}
	if m.modal == nil || m.modal.kind != "repos" || strings.Join(m.modal.list, ",") != "svc-api,svc-web" {
		t.Fatalf("picker: %+v", m.modal)
	}
	if v := m.repoView(100, 40); !strings.Contains(v, "svc-api") || !strings.Contains(v, "svc-web") || strings.Contains(v, "third") {
		t.Fatalf("picker view must list the target repos only:\n%s", v)
	}
	m.modalKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("web")})
	if got := m.modal.visible(); len(got) != 1 || got[0] != "svc-web" {
		t.Fatalf("filter web: %v", got)
	}
	m.modalKey(tea.KeyMsg{Type: tea.KeySpace})
	if !m.modal.chosen["svc-web"] {
		t.Fatal("space must select the highlighted repo")
	}
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || m.modal != nil {
		t.Fatal("enter with a selection must start and close the picker")
	}
	// a ticket with a Repos: line starts at once
	must(os.WriteFile(filepath.Join(m.f.Dir, "tickets", "T-8.md"), []byte("Id: T-8\nRepos: svc-api\n"), 0o644))
	m.key("n")
	m.modal.pick = 1 // T-8 sorts before T-9
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || m.modal != nil {
		t.Fatalf("a ticket with Repos: must start at once: %+v", m.modal)
	}
	// so does a review ticket: its repos come from the PR: lines
	must(os.WriteFile(filepath.Join(m.f.Dir, "tickets", "T-7.md"), []byte("Id: T-7\nSize: review\nPR: o/svc-api#1\n"), 0o644))
	m.key("n")
	m.modal.pick = 1 // T-7 sorts before T-8
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || m.modal != nil {
		t.Fatalf("a review ticket must start at once: %+v", m.modal)
	}
}

func TestLogScreen(t *testing.T) {
	m := rig(t)
	m.cur = 3 // qa: its log exists in the rig
	m.key("enter")
	if m.lv == nil {
		t.Fatal("enter on a step must open the log screen inside the TUI")
	}
	v := m.View()
	if !strings.Contains(v, "back to dashboard") || !strings.Contains(v, "AGENT OUTPUT") {
		t.Fatalf("log screen needs the back bar and the output box:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	if m.lv.scroll != m.lv.maxTop || !m.lv.follow {
		t.Errorf("G goes to the end and follows: scroll %d top %d follow %v", m.lv.scroll, m.lv.maxTop, m.lv.follow)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	m.View()
	if m.lv.follow {
		t.Error("f must switch follow off, and a render must not switch it on again")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.lv != nil || strings.Contains(m.View(), "back to dashboard") {
		t.Fatal("esc must return to the dashboard")
	}
}

func TestPicker(t *testing.T) {
	dir := t.TempDir()
	p := &picker{cs: []Choice{{Name: "a", Path: "/does/not/exist"}, {Name: "b", Path: dir}}, w: 100, h: 30}
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if p.chosen != "" || p.msg == "" {
		t.Fatalf("a missing store folder must not be chosen: %q %q", p.chosen, p.msg)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	if v := p.View(); !strings.Contains(v, "missing") || !strings.Contains(v, dir) {
		t.Errorf("view:\n%s", v)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if p.chosen != dir {
		t.Fatalf("enter must choose the highlighted store: %q", p.chosen)
	}
}

func TestExploreList(t *testing.T) {
	m := rig(t)
	m.cli = []string{"/bin/factory", "--store", m.f.Dir}
	m.key("L") // no conversation yet: ask for the first one's topic
	if m.modal == nil || m.modal.kind != "explorenew" {
		t.Fatalf("L without conversations must ask for a topic: %+v", m.modal)
	}
	m.modal = nil
	js := `{"sessions":[{"n":1,"label":"tags","ticket":"T-3","started":"2026-12-18T14:02:00Z"},{"n":2,"ticket":"T-4","started":"2026-12-18T14:20:00Z"}]}`
	if err := os.WriteFile(filepath.Join(m.f.Dir, "explore.json"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	m.key("L")
	if m.modal == nil || m.modal.kind != "explore" || len(m.modal.list) != 3 || m.modal.pick != 1 {
		t.Fatalf("list: %+v", m.modal)
	}
	if !strings.Contains(m.modal.list[0], "tags") || !strings.Contains(m.modal.list[1], "T-4") || m.modal.list[2] != "+ new conversation" {
		t.Errorf("rows: %v", m.modal.list)
	}
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Error("enter on a conversation must resume it")
	}
	m.key("L")
	m.modal.pick = 2
	if cmd := m.modalKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || m.modal == nil || m.modal.kind != "explorenew" {
		t.Errorf("the last row must ask for a topic: %+v", m.modal)
	}
}

// A change that says running but whose runner is gone lands in NEEDS YOU with r and A.
func TestGoneRunner(t *testing.T) {
	m := rig(t)
	dir := filepath.Join(m.f.Dir, "changes", "tags")
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	// pid 1 is launchd/init: alive. A huge pid is not.
	for pid, gone := range map[int]bool{1: false, 99999999: true} {
		nb := strings.Replace(string(b), `"status":"running",`, fmt.Sprintf(`"status":"running","pid":%d,`, pid), 1)
		if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(nb), 0o644); err != nil {
			t.Fatal(err)
		}
		m.reload()
		var c *change
		for i := range m.changes {
			if m.changes[i].st.Change == "tags" {
				c = &m.changes[i]
			}
		}
		if c.gone != gone || (gone && (groupOf(c.st) != 0 || c.st.Waiting != "gone")) {
			t.Fatalf("pid %d: gone=%v group=%d waiting=%q", pid, c.gone, groupOf(c.st), c.st.Waiting)
		}
		if gone {
			m.sel = slices.IndexFunc(m.changes, func(x change) bool { return x.st.Change == "tags" })
			if v := m.View(); !strings.Contains(v, "Not running") || !strings.Contains(v, "Resume where it was") {
				t.Errorf("gone change view:\n%s", v)
			}
		}
	}
	// no pid (old state.json) and no activity for 31 minutes: gone too
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	nowFn = func() time.Time { return now.Add(31 * time.Minute) }
	m.reload()
	if i := slices.IndexFunc(m.changes, func(x change) bool { return x.st.Change == "tags" }); !m.changes[i].gone {
		t.Error("an old running change with no activity for 31m must count as gone")
	}
}

func TestDiagnose(t *testing.T) {
	m := rig(t)
	c := &m.changes[0] // delete-a-note: qa not-verified
	lines, keys := m.diagnose(c, 100)
	if !strings.Contains(strings.Join(lines, "\n"), "the service did not start") || keys[0] != "v accept if you trust it" {
		t.Errorf("not-verified: %q %q", lines, keys)
	}
	for reason, wantKey := range map[string]string{
		"apply--x needs-human: agent stopped at its credit cap (150): raise it": "E raise it in factory.yaml",
		"change budget spent: $0.00, 325 credits":                               "E raise it in factory.yaml",
		"apply--x: done check (agent exit 125): open r.json: no such file":      "enter read its output",
	} {
		c.st.Reason = reason
		if _, keys := m.diagnose(c, 100); keys[0] != wantKey {
			t.Errorf("%q: keys %q", reason, keys)
		}
	}
	// a failed cmd step: its most telling log line
	c.st.Reason = "ci--dwizard-mock changes: exit 2"
	c.st.Cursor = 2
	c.res["ci--dwizard-mock"] = run.Result{Verdict: "changes", Feedback: "go: downloading x\nmake: *** No rule to make target 'generate'.  Stop.\ndone"}
	if lines, keys := m.diagnose(c, 100); !strings.Contains(lines[0], "No rule to make target") || keys[1] != "c edit checks.yaml" {
		t.Errorf("cmd failure: %q %q", lines, keys)
	}
	if got := diskText(3 << 30); !strings.Contains(got, "P prune") {
		t.Errorf("low disk text: %q", got)
	}
}

// A PR merged on GitHub before the merge step: the board says so and offers F.
func TestMergedPR(t *testing.T) {
	m := rig(t)
	m.prs = map[string]string{"delete-a-note": "merged"}
	m.sel = 0
	v := m.View()
	for _, want := range []string{"PR merged on GitHub", "F finish", "Finish the change"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in\n%s", want, v)
		}
	}
}

// A review can be finished with its PR still open, and a done one does not claim the PR was merged.
func TestFinishReview(t *testing.T) {
	m := rig(t)
	c := &m.changes[0]
	c.st.Size, c.st.Status = config.Review, "waiting"
	if why := m.finishWhy(c); why == "" {
		t.Error("waiting review: no finish")
	}
	c.st.Status = "running"
	if why := m.finishWhy(c); why != "" {
		t.Errorf("running review: %q", why)
	}
	c.st.Status, c.st.PR = "done", map[string]int{c.st.Repos[0]: 7}
	if s, _ := m.label(c); m.finishWhy(c) != "" || s != "reviewed PR #7" {
		t.Errorf("done review: %q", s)
	}
}

func TestSetMode(t *testing.T) {
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	t.Setenv("AI_FACTORIO_MODE", "")
	defer func(p string) { sandbox.NamePrefix = p }(sandbox.NamePrefix)
	dir := t.TempDir()
	body := "version: 1\nmode: a\nmodes:\n  a: {}\n  b: {}\n"
	if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := config.LoadFactoryMode(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(f, nil, []string{"factory", "--store", dir})
	m.setMode("b")
	if m.f.ModeName != "b" || !slices.Equal(m.cli, []string{"factory", "--store", dir, "--mode", "b"}) {
		t.Fatalf("mode %q, cli %v", m.f.ModeName, m.cli)
	}
	m.setMode("a")
	if !slices.Equal(m.cli[3:], []string{"--mode", "a"}) {
		t.Fatalf("second switch must replace --mode: %v", m.cli)
	}
	m.setMode("b")
	if got := config.LastMode(dir); got != "b" {
		t.Fatalf("remembered mode %q, want b", got)
	}
	// a mode that factory.yaml no longer has is forgotten, not an error at start
	os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("version: 1\nmode: a\nmodes:\n  a: {}\n"), 0o644)
	if got := config.LastMode(dir); got != "" {
		t.Fatalf("removed mode still remembered: %q", got)
	}
}

// The Stats tab shows the runs of the database.
func TestStatsScreen(t *testing.T) {
	t.Setenv("AI_FACTORIO_HOME", t.TempDir())
	m := &model{f: &config.Factory{}, w: 120, h: 30, cache: map[string]logInfo{}}
	m.key("7")
	if v := strings.Join(m.statsView(120, 20), "\n"); !strings.Contains(v, "no runs yet") {
		t.Fatalf("empty:\n%s", v)
	}
	if err := stats.Add(config.StatsFile(), stats.Row{Project: "demo", Step: "apply", Round: 1, Model: "mod-x", Credits: 3}); err != nil {
		t.Fatal(err)
	}
	m.key("7")
	if v := strings.Join(m.statsView(120, 20), "\n"); !strings.Contains(v, "mod-x") || !strings.Contains(v, "demo") {
		t.Fatalf("stats:\n%s", v)
	}
}

// The key of a tab is its place, and the menu of Home uses the same keys. The tab shows no number.
func TestTabKeys(t *testing.T) {
	m := rig(t)
	m.w, m.h = 130, 34
	for i, tab := range tabs {
		k := fmt.Sprint(i + 1)
		m.key(k)
		if m.screen != tab.screen || tabKey(tab.screen) != k {
			t.Errorf("key %s opens screen %d, want %s", k, m.screen, tab.name)
		}
		if head, _, _ := strings.Cut(m.View(), "\n"); !strings.Contains(head, tab.name) || strings.Contains(head, k+" "+tab.name) {
			t.Errorf("tab %s: %s", tab.name, head)
		}
		for _, it := range menuItems {
			if it.label == tab.name && it.key != k {
				t.Errorf("menu: %s has the key %s, want %s", it.label, it.key, k)
			}
		}
	}
	m.key("1")
	if m.key("0"); m.screen != 0 {
		t.Error("0 is not a tab")
	}
}
