package run

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
	"ai-factorio/internal/sandbox"
)

const factoryYAML = `version: 1
skillsets: ../skillsets
skillset: spec-driven
agents: { claude: { budget_usd: 5 }, copilot: { budget_credits: 50 } }
budget: { step_minutes: 1, change_usd: 30, change_credits: 300 }
repos:
  svc:    { path: ../svc, github: o/svc, base: main, checks: { build: go build ./... } }
  client: { path: ../client, github: o/client, base: main, checks: { build: go build ./... } }
`

const pipelineYAML = `version: 1
steps:
  - { id: intake, per: change, kind: agent, skill: intake, agent: copilot, sandbox: thinker, gate: approve,
      done: { result: true }, verdict: { pass: next, unclear: halt } }
  - { id: propose, sizes: [normal, large], per: change, kind: agent, skill: propose, agent: copilot, sandbox: thinker, done: { result: true } }
  - { id: apply, sizes: [normal, large], per: repo, kind: agent, skill: apply, agent: copilot, sandbox: builder, done: { pr_open: true } }
  - { id: apply, sizes: [quick], per: repo, kind: agent, skill: quick, agent: copilot, sandbox: builder, done: { result: true } }
  - { id: build, per: repo, kind: cmd, run: "{checks.build} # {change} {repo}", sandbox: builder, done: { cmd: true },
      on_fail: { back_to: apply, max_rounds: 3 } }
  - parallel:
      - { id: code-review, sizes: [normal], per: repo, kind: agent, skill: code-review, agent: copilot, sandbox: checker,
          once: true, done: { result: true }, verdict: { pass: next, changes: { back_to: apply, max_rounds: 2 } } }
      - { id: qa, per: repo, kind: agent, skill: review, agent: copilot, sandbox: checker, done: { result: true },
          verdict: { pass: next, changes: { back_to: apply, max_rounds: 2 } } }
  - { id: merge, per: repo, kind: human, gate: human }
  - { id: pr-intake, sizes: [review], per: change, kind: agent, skill: pr-intake, agent: copilot, sandbox: thinker, done: { result: true },
      verdict: { pass: next, unclear: halt } }
  - { id: ci, sizes: [review], per: repo, kind: cmd, run: "{checks.build}", sandbox: checker, on_fail: next }
  - { id: verdict, sizes: [review], per: repo, kind: cmd, run: "verdict {github} {pr} {sha}", sandbox: builder, on_fail: escalate }
`

type rig struct {
	prompts []string // of the agent runs, where a test records them
	r       *Runner
	store   string
	cmds    []string
	fail    string // first cmd containing this exits 1
}

func newRig(t *testing.T, ticketRepos string) *rig {
	t.Helper()
	store := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(store, "tickets"), 0o755))
	must(t, os.MkdirAll(filepath.Join(store, "changes"), 0o755))
	must(t, os.WriteFile(filepath.Join(store, "factory.yaml"), []byte(factoryYAML), 0o644))
	must(t, os.WriteFile(filepath.Join(store, "tickets", "T-1.md"),
		[]byte("Id: T-1\nTitle: Add version to health\nRepos: "+ticketRepos+"\n\nBody.\n"), 0o644))
	pp := filepath.Join(store, "pipeline.yaml")
	must(t, os.WriteFile(pp, []byte(pipelineYAML), 0o644))
	f, err := config.LoadFactory(store)
	must(t, err)
	p, err := config.LoadPipeline(pp)
	must(t, err)

	g := &rig{store: store}
	g.r = New(f, p, Hooks{
		Run: sandbox.FakeRun,
		Exec: func(_ context.Context, _, _, command, logPath string) (int, error) {
			g.cmds = append(g.cmds, command)
			if g.fail != "" && strings.Contains(command, g.fail) {
				g.fail = ""
				return 1, os.WriteFile(logPath, []byte("main.go:3: undefined: x\n"), 0o644)
			}
			return 0, os.WriteFile(logPath, []byte("ok\n"), 0o644)
		},
		EnsureClone: func(_ context.Context, _, repo, change string, _ int, _ string) (string, error) {
			return "/work/" + repo + "/" + change, nil
		},
		GH:     func(context.Context, ...string) ([]byte, error) { return []byte(`[{"number":7}]`), nil },
		Notify: func(Note) {},
	})
	g.r.PollEvery, g.r.PollFor = 0, 0
	return g
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (g *rig) state(t *testing.T) *State {
	t.Helper()
	st, err := loadState(filepath.Join(g.store, "changes", "c"))
	must(t, err)
	return st
}

func (g *rig) exists(name string) bool {
	_, err := os.Stat(filepath.Join(g.store, "changes", "c", name))
	return err == nil
}

func TestHappyPath(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	if st := g.state(t); st.Waiting != "approve" || st.Cursor != 1 {
		t.Fatalf("after start: want waiting approve at 1, got %s at %d", st.Waiting, st.Cursor)
	}
	must(t, g.r.Approve(ctx, "c", "go"))
	st := g.state(t)
	if st.Waiting != "human" || st.PR["svc"] != 7 {
		t.Fatalf("after approve: want waiting human with PR 7, got %+v", st)
	}
	if !strings.Contains(readFile(t, g, "logs/propose-r1.log"), "Note from the human: go") {
		t.Error("approve note not in propose prompt")
	}
	if !strings.Contains(readFile(t, g, "answers.md"), "human") {
		t.Error("approve note not recorded in answers.md")
	}
	evs, err := ReadEvents(filepath.Join(g.store, "changes", "c"))
	must(t, err)
	kinds := map[string]bool{}
	for _, e := range evs {
		kinds[e.Event] = true
	}
	for _, k := range []string{"clone", "context", "prompt", "agent", "exit", "cmd", "check", "decision", "wait-approve", "approve"} {
		if !kinds[k] {
			t.Errorf("no %q event", k)
		}
	}
	if len(g.cmds) != 1 || g.cmds[0] != "go build ./... # c svc" {
		t.Errorf("cmd not expanded: %q", g.cmds)
	}
	for _, f := range []string{"results/intake-r1.json", "results/apply--svc-r1.json", "results/build--svc-r1.json",
		"results/code-review--svc-r1.json", "results/qa--svc-r1.json", "ctx/code-review--svc.json", "ctx/qa--svc.json", "ctx/intake.json", "meta.yaml", "ticket.md"} {
		if !g.exists(f) {
			t.Errorf("missing %s", f)
		}
	}
	must(t, g.r.Resume(ctx, "c", "", "merged"))
	if st := g.state(t); st.Status != "done" || !strings.Contains(readFile(t, g, "results/merge--svc-r1.json"), "merged") {
		t.Fatalf("after resume: want done with merge result, got %s", st.Status)
	}
}

func TestLoopFeedback(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "code-review=changes,code-review=pass")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	if st := g.state(t); st.Waiting != "human" || st.Runs["apply--svc"] != 2 || st.Runs["code-review--svc"] != 2 {
		t.Fatalf("want apply and code-review twice then merge, got %+v", st)
	}
	p := readFile(t, g, "logs/apply--svc-r2.log")
	if !strings.Contains(p, "fake feedback from code-review round 1") {
		t.Errorf("feedback missing from apply r2 prompt:\n%s", p)
	}
	if strings.Contains(readFile(t, g, "logs/apply--svc-r1.log"), "Feedback") {
		t.Error("apply r1 should have no feedback")
	}
}

// once: code-review passed in round 1, so the second pass through the group reuses it.
func TestOnceSkipsAfterPass(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "qa=changes,qa=pass")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Waiting != "human" || st.Runs["apply--svc"] != 2 || st.Runs["qa--svc"] != 2 || st.Runs["code-review--svc"] != 1 {
		t.Fatalf("want apply and qa twice, code-review once, then merge; got %+v", st)
	}
	if !strings.Contains(readFile(t, g, "events.jsonl"), `"event":"skip"`) {
		t.Error("no skip event")
	}
}

func TestMaxRoundsEscalates(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "code-review=changes,code-review=changes,code-review=changes")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Waiting != "escalate" || !strings.Contains(st.Reason, "max_rounds 2") {
		t.Fatalf("want escalate over max_rounds, got %s: %s", st.Waiting, st.Reason)
	}
	if st.Runs["code-review--svc"] != 3 {
		t.Errorf("want 3 code-review rounds, got %d", st.Runs["code-review--svc"])
	}
}

func TestTwoRepos(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc, client")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Waiting != "human" {
		t.Fatalf("want waiting human, got %s: %s", st.Waiting, st.Reason)
	}
	for _, k := range []string{"intake", "propose", "apply--svc", "apply--client", "build--svc", "build--client", "qa--svc", "qa--client"} {
		if st.Runs[k] != 1 {
			t.Errorf("runs[%s] = %d, want 1", k, st.Runs[k])
		}
	}
	if g.exists("results/intake--svc-r1.json") {
		t.Error("per-change step ran per repo")
	}
}

func TestBackToOnlyFailingRepo(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc, client")
	g.fail = " client"
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Waiting != "human" || st.Runs["apply--svc"] != 1 || st.Runs["apply--client"] != 2 || st.Runs["code-review--svc"] != 1 {
		t.Fatalf("want only client rerun, got %+v", st)
	}
	if !strings.Contains(readFile(t, g, "logs/apply--client-r2.log"), "undefined: x") {
		t.Error("build error not fed back to apply")
	}
}

func readFile(t *testing.T, g *rig, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(g.store, "changes", "c", name))
	must(t, err)
	return string(b)
}

func TestAgentDefaultModel(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	g.r.F.Agents["copilot"] = config.Agent{BudgetCredits: 50, Model: "cheap"}
	var got string
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		got = s.Model
		return sandbox.FakeRun(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if got != "cheap" {
		t.Fatalf("intake model: want cheap from factory.yaml, got %q", got)
	}
}

func TestFoundChecks(t *testing.T) {
	g := newRig(t, "svc")
	must(t, os.MkdirAll(filepath.Join(g.store, "changes", "c"), 0o755))
	must(t, os.WriteFile(filepath.Join(g.store, "changes", "c", "checks.yaml"),
		[]byte("svc: { build: found-build, test: found-test }\n"), 0o644))
	got := cj.Checks(g.r.F, "c", "svc")
	if got["test"] != "found-test" || got["build"] != "go build ./..." {
		t.Fatalf("want found test and factory.yaml build, got %v", got)
	}
	if c := expand("{checks.lint}", cj.Ctx{Change: "c", Repo: "svc", Checks: got}); !strings.Contains(c, "exit 2") {
		t.Fatalf("missing check must fail, got %q", c)
	}
}

func TestAccept(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "qa=not-verified")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	if st := g.state(t); st.Waiting != "escalate" {
		t.Fatalf("want escalate at qa, got %+v", st)
	}
	if err := g.r.Accept(ctx, "c", "build", "x"); err == nil {
		t.Fatal("accept of a step not in the waiting unit must fail")
	}
	if err := g.r.Accept(ctx, "c", "qa", ""); err == nil {
		t.Fatal("accept without why must fail")
	}
	must(t, g.r.Accept(ctx, "c", "qa", "no staging; checked by hand"))
	st := g.state(t)
	if st.Waiting != "human" || st.Runs["qa--svc"] != 2 {
		t.Fatalf("after accept: want waiting human (merge) and qa round 2, got %+v", st)
	}
	if !strings.Contains(readFile(t, g, "results/qa--svc-r2.json"), "accepted by human") {
		t.Error("accept result not written")
	}
	if !strings.Contains(readFile(t, g, "answers.md"), "Accepted qa as pass") {
		t.Error("accept not recorded in answers.md")
	}
}

func TestTicketRepos(t *testing.T) {
	for in, want := range map[string]string{
		"Id: T-1\nTitle: x\nRepos: a, b\n\nbody": "a,b",
		"Id: T-1\nTitle: x\n\nbody":              "",
		"Repos:\nRepos: c\n":                     "c", // an empty line does not count
	} {
		if got := strings.Join(TicketRepos(in), ","); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestQuickFlow(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	must(t, os.WriteFile(filepath.Join(g.store, "tickets", "T-1.md"),
		[]byte("Id: T-1\nTitle: Add version to health\nRepos: svc\nSize: quick\n\nBody.\n"), 0o644))
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Size != "quick" || st.Waiting != "human" {
		t.Fatalf("want quick flow waiting at merge, got size %q waiting %q", st.Size, st.Waiting)
	}
	for _, f := range []string{"results/apply--svc-r1.json", "results/build--svc-r1.json", "results/qa--svc-r1.json"} {
		if !g.exists(f) {
			t.Errorf("missing %s", f)
		}
	}
	for _, f := range []string{"results/propose-r1.json", "results/plan-review-r1.json", "results/code-review--svc-r1.json"} {
		if g.exists(f) {
			t.Errorf("quick flow ran %s", f)
		}
	}
	// a new runner (resume, TUI) must read the size from the state, not use the default
	r2 := New(g.r.F, g.r.Full, g.r.H)
	must(t, r2.open("c"))
	if got := r2.stepAt(1); got != "apply" || r2.P.Find("propose") >= 0 {
		t.Errorf("reopened change uses the wrong flow: step 1 = %s", got)
	}
}

// An agent at its credit cap exits 0 with no result: the runner writes needs-human at once and escalates.
func TestCreditCap(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	g.r.PollFor = time.Hour // must not wait for a result that never comes
	fake := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if !strings.Contains(s.Prompt, "/apply/") {
			return fake(ctx, s)
		}
		log := `{"type":"assistant.message","data":{"content":"STATUS: BLOCKED, 3/5 tasks"}}
{"type":"session.info","data":{"infoType":"session_limits","message":"Session limits: 46/50 AI credits used. If this session continues, the next model call is final; tools will be disabled."}}
`
		return sandbox.Outcome{}, os.WriteFile(s.LogPath, []byte(log), 0o644)
	}
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	st := g.state(t)
	if st.Waiting != "escalate" || !strings.Contains(st.Reason, "credit cap") {
		t.Fatalf("want escalate for the credit cap, got %s: %s", st.Waiting, st.Reason)
	}
	if res := readFile(t, g, "results/apply--svc-r1.json"); !strings.Contains(res, "needs-human") || !strings.Contains(res, "3/5 tasks") {
		t.Errorf("result: %s", res)
	}
	if st.PID != 0 {
		t.Errorf("a waiting change keeps no pid, got %d", st.PID)
	}
}

func TestPruneWhenDone(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	n := 0
	g.r.H.Prune = func(_ context.Context, out io.Writer) error {
		n++
		_, err := io.WriteString(out, "freed\n")
		return err
	}
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	if n != 0 {
		t.Fatal("pruned before done")
	}
	must(t, g.r.Resume(ctx, "c", "", "merged"))
	if n != 1 || !strings.Contains(readFile(t, g, "logs/prune.log"), "freed") || !strings.Contains(readFile(t, g, "events.jsonl"), `"prune"`) {
		t.Fatalf("want one prune at done with its log and event, got %d", n)
	}
}

// A PR merged on GitHub before the pipeline gets there ends the change: no more steps run.
func TestMergedPRFinishes(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "qa=not-verified")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	if st := g.state(t); st.Waiting != "escalate" {
		t.Fatalf("want escalate at qa, got %s %s", st.Status, st.Waiting)
	}
	pruned := 0
	g.r.H.Prune = func(context.Context, io.Writer) error { pruned++; return nil }
	gh := g.r.H.GH
	g.r.H.GH = func(ctx context.Context, a ...string) ([]byte, error) {
		if a[0] == "pr" && a[1] == "view" {
			return []byte("MERGED\n"), nil
		}
		return gh(ctx, a...)
	}
	runs := len(g.cmds)
	must(t, g.r.Resume(ctx, "c", "", "go on"))
	st := g.state(t)
	if st.Status != "done" || len(g.cmds) != runs || pruned != 1 || !strings.Contains(readFile(t, g, "answers.md"), "Finished: PR merged on GitHub") {
		t.Fatalf("want done with no new step and one prune, got %s, %d new cmds, %d prunes", st.Status, len(g.cmds)-runs, pruned)
	}
	if err := g.r.Finish(ctx, "c", "again"); err == nil {
		t.Error("finish of a done change must fail")
	}
}

func TestFinishByHand(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "qa=not-verified")
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	must(t, g.r.Approve(ctx, "c", ""))
	if err := g.r.Finish(ctx, "c", ""); err == nil {
		t.Error("finish without why must fail")
	}
	must(t, g.r.Finish(ctx, "c", "PR closed: done elsewhere"))
	if st := g.state(t); st.Status != "done" || st.Cursor != len(g.r.P.Units) {
		t.Fatalf("want done at the end, got %s at %d", st.Status, st.Cursor)
	}
}

func TestModeModelForStep(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	g.r.F.Agents["copilot"] = config.Agent{BudgetCredits: 50, Model: "cheap"}
	g.r.F.Models = map[string]string{"intake": "mode-model"}
	var got string
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		got = s.Model
		return sandbox.FakeRun(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if got != "mode-model" {
		t.Fatalf("intake model: want mode-model, got %q", got)
	}
}

func TestChangeKeepsItsMode(t *testing.T) {
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	g.r.F.ModeName = "claude"
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if got := SavedMode(g.r.F.Dir, "c"); got != "claude" {
		t.Fatalf("saved mode = %q, want claude", got)
	}
	if got := SavedMode(g.r.F.Dir, "nope"); got != "" {
		t.Fatalf("unknown change: got %q", got)
	}
}

// consultRig makes intake unclear in round 1 and gives the ticket an explorer session whose reply is reply.
func consultRig(t *testing.T, reply string) (*rig, *int) {
	t.Helper()
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "intake=unclear")
	g := newRig(t, "svc")
	calls := new(int)
	fake := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if !strings.HasPrefix(s.Session, "explore/") && !strings.HasPrefix(s.Session, "consult/") {
			return fake(ctx, s)
		}
		*calls++
		if !strings.Contains(s.Prompt, "fake feedback from intake") {
			t.Errorf("prompt lacks the question: %s", s.Prompt)
		}
		return sandbox.Outcome{CostUSD: 0.5}, os.WriteFile(filepath.Join(g.store, "changes", "c", "consult", "1.json"), []byte(reply), 0o644)
	}
	return g, calls
}

func addExplorer(t *testing.T, g *rig) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(g.store, "explore.json"), []byte(`{"sessions":[{"n":1,"ticket":"T-1"}]}`), 0o644))
}

func TestConsultAnswerContinues(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"use the v2 route"}`)
	addExplorer(t, g)
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	st := g.state(t)
	if *calls != 1 || st.Consults != 1 || st.Waiting != "approve" || st.Runs["intake"] != 2 {
		t.Fatalf("want 1 consult and intake rerun to its gate, got calls=%d consults=%d waiting=%s runs=%v", *calls, st.Consults, st.Waiting, st.Runs)
	}
	if a := readFile(t, g, "answers.md"); !strings.Contains(a, "explorer") || !strings.Contains(a, "use the v2 route") {
		t.Errorf("answers.md: %s", a)
	}
	if st.CostUSD < 0.5 {
		t.Errorf("consult cost not counted: %v", st.CostUSD)
	}
}

func TestConsultAskHumanWaits(t *testing.T) {
	g, _ := consultRig(t, `{"ask_human":"which tenant?"}`)
	addExplorer(t, g)
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	st := g.state(t)
	if st.Waiting != "halt" || !strings.Contains(st.Reason, "Explorer asks: which tenant?") || st.Consults != 0 {
		t.Fatalf("got %s: %s (consults %d)", st.Waiting, st.Reason, st.Consults)
	}
}

func TestConsultNoExplorerWaits(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"x"}`)
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if st := g.state(t); st.Waiting != "halt" || *calls != 0 {
		t.Fatalf("got %s, calls %d", st.Waiting, *calls)
	}
}

func TestConsultLimit(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"x"}`)
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil)) // no explorer yet: waits
	st := g.state(t)
	st.Consults = maxConsults
	must(t, writeState(filepath.Join(g.store, "changes", "c"), st))
	addExplorer(t, g)
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "intake=unclear,intake=unclear")
	must(t, g.r.Resume(ctx, "c", "intake", ""))
	if st := g.state(t); st.Waiting != "halt" || *calls != 0 {
		t.Fatalf("got %s, calls %d", st.Waiting, *calls)
	}
}

func TestConsultSkipsCreditCap(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"x"}`)
	addExplorer(t, g)
	fake := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if strings.Contains(s.Prompt, "/intake/") {
			res := `{"step":"intake","round":1,"verdict":"needs-human","summary":"agent stopped at its credit cap (50)","feedback":"last message"}`
			return sandbox.Outcome{}, os.WriteFile(strings.Replace(strings.Replace(s.LogPath, "logs", "results", 1), ".log", ".json", 1), []byte(res), 0o644)
		}
		return fake(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if st := g.state(t); st.Waiting != "escalate" || *calls != 0 {
		t.Fatalf("got %s, calls %d", st.Waiting, *calls)
	}
}

// copilot cannot fork: with the conversation open elsewhere, the consult uses its own session and reads the history.
func TestConsultCopilotOpenConversation(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"use the v2 route"}`)
	addExplorer(t, g)
	g.r.F.Sandboxes = map[string]config.Sandbox{"thinker": {Agent: "copilot"}}
	must(t, os.MkdirAll(filepath.Join(g.store, "explore"), 0o755))
	must(t, os.WriteFile(filepath.Join(g.store, "explore", "1.lock"), []byte(strconv.Itoa(os.Getppid())+"\n"), 0o644))
	var step sandbox.Step
	run := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if strings.HasPrefix(s.Session, "consult/") {
			step = s
		}
		return run(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if *calls != 1 || step.Session != "consult/1/c" || step.History != "explore/1" || step.Fork || !strings.Contains(step.Prompt, "{history}") {
		t.Fatalf("want own consult session reading explore/1, got calls=%d %+v", *calls, step)
	}
}

// scripts/evidence.sh says "ready" and sets the label only when every check of the QA report is proven, or the owner
// accepted QA (D50). gh is a fake that prints the comment.
func TestEvidenceScript(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\necho \"gh $*\" >&2\ncase \"$*\" in \"pr comment\"*) while [ \"$1\" != --body-file ]; do shift; done; cat \"$2\";; esac\n"), 0o755))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	const head = "STATUS: x\n\nRESULTS\n- a\n- b\n- c\n- d\n- e\n- sixth\n\nYOUR CHECKS\n%s\n\nHUMAN PROOF\n%s\n\nPROOF\n| Check | Command | Result | Evidence |\n|---|---|---|---|\n| AC1 | `a | b` | PASS | ok |\n"
	const open = "| Check | Command | Result | Evidence |\n|---|---|---|---|\n| step | `x` | NOT VERIFIED | no access |"
	for name, c := range map[string]struct {
		result, report string
		ready          bool
		want           string
	}{
		"proven":     {`{"verdict":"pass"}`, fmt.Sprintf(head, "None.", "None."), true, "1 of 1 checks proven"},
		"open":       {`{"verdict":"not-verified"}`, fmt.Sprintf(head, "- run x", open), false, "- run x"},
		"open, pass": {`{"verdict":"pass"}`, fmt.Sprintf(head, "None.", open), false, "- step"},
		"accepted":   {`{"verdict":"pass","summary":"accepted by human: seen"}`, fmt.Sprintf(head, "- run x", open), true, "accepted by the owner: seen"},
		"no checks":  {`{"verdict":"pass","summary":"s"}`, "STATUS: pass\n", false, "See the QA report"},
	} {
		d := t.TempDir()
		must(t, os.MkdirAll(filepath.Join(d, "results"), 0o755))
		must(t, os.MkdirAll(filepath.Join(d, "reviews"), 0o755))
		must(t, os.WriteFile(filepath.Join(d, "results", "qa--svc-r9.json"), []byte(`{"verdict":"changes"}`), 0o644))
		must(t, os.WriteFile(filepath.Join(d, "results", "qa--svc-r10.json"), []byte(c.result), 0o644)) // r10 is newer than r9
		must(t, os.WriteFile(filepath.Join(d, "reviews", "qa--svc.md"), []byte(c.report), 0o644))
		b, err := exec.Command("sh", "../../skillsets/spec-driven/scripts/evidence.sh", "o/r", "7", d, "svc").CombinedOutput()
		out := string(b)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if strings.Contains(out, "Ready to merge") != c.ready || strings.Contains(out, "--add-label ai-factorio:ready") != c.ready || !strings.Contains(out, c.want) || strings.Contains(out, "sixth") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
}

// a consult holds the lock of the conversation while the explorer answers, and gives it back: another change of the
// same conversation then uses its own session (D48).
func TestConsultHoldsLock(t *testing.T) {
	g, calls := consultRig(t, `{"answer":"use the v2 route"}`)
	addExplorer(t, g)
	lock := filepath.Join(g.store, "explore", "1.lock")
	held := ""
	run := g.r.H.Run
	g.r.H.Run = func(ctx context.Context, s sandbox.Step) (sandbox.Outcome, error) {
		if strings.HasPrefix(s.Session, "explore/") {
			b, _ := os.ReadFile(lock)
			held = strings.TrimSpace(string(b))
		}
		return run(ctx, s)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	if *calls != 1 || held != strconv.Itoa(os.Getpid()) {
		t.Fatalf("want the lock held during the consult, got calls=%d lock=%q", *calls, held)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the lock must be released after the consult: %v", err)
	}
}

// the explorer decides some points and asks about the rest: the decided part is kept in answers.md, the human gets the rest.
func TestConsultPartialAnswer(t *testing.T) {
	g, _ := consultRig(t, `{"answer":"default limit 20","ask_human":"negative offset?"}`)
	addExplorer(t, g)
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	st := g.state(t)
	if st.Waiting != "halt" || !strings.Contains(st.Reason, "Explorer asks: negative offset?") || st.Consults != 1 {
		t.Fatalf("want a halt with the open question, got waiting=%s consults=%d reason=%q", st.Waiting, st.Consults, st.Reason)
	}
	if a := readFile(t, g, "answers.md"); !strings.Contains(a, "default limit 20") || strings.Contains(a, "negative offset") {
		t.Errorf("answers.md must hold only the decided part: %s", a)
	}
}

// preflight runs build and lint on the base branch after intake. A failure sends the log back to intake once.
const preflightYAML = `version: 1
steps:
  - { id: intake, per: change, kind: agent, skill: intake, agent: copilot, sandbox: thinker, gate: auto,
      done: { result: true }, verdict: { pass: next, unclear: halt } }
  - { id: preflight, per: repo, kind: cmd, run: "{checks.build} && {checks.lint}", sandbox: builder, gate: approve,
      done: { cmd: true }, on_fail: { back_to: intake, max_rounds: 1 } }
  - { id: merge, per: repo, kind: human, gate: human }
`

func preflightRig(t *testing.T) *rig {
	t.Helper()
	t.Setenv("AI_FACTORIO_FAKE_VERDICTS", "")
	g := newRig(t, "svc")
	pp := filepath.Join(g.store, "pipeline.yaml")
	must(t, os.WriteFile(pp, []byte(preflightYAML), 0o644))
	p, err := config.LoadPipeline(pp)
	must(t, err)
	g.r.Full, g.r.P = p, p
	return g
}

func TestPreflightFailsOnceIntakeFixes(t *testing.T) {
	g := preflightRig(t)
	g.fail = "go build" // the first run fails, the second passes
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	st := g.state(t)
	if st.Waiting != "approve" || st.Runs["intake"] != 2 || st.Runs["preflight--svc"] != 2 {
		t.Fatalf("want intake rerun and the approve gate after preflight, got waiting=%s runs=%v", st.Waiting, st.Runs)
	}
}

func TestPreflightFailsTwiceEscalates(t *testing.T) {
	g := preflightRig(t)
	g.r.H.Exec = func(_ context.Context, _, _, _, logPath string) (int, error) {
		return 1, os.WriteFile(logPath, []byte("setup failed\n"), 0o644)
	}
	must(t, g.r.Start(context.Background(), "T-1", "c", nil))
	st := g.state(t)
	if st.Waiting != "escalate" || st.Runs["intake"] != 2 || !strings.Contains(st.Reason, "max_rounds") {
		t.Fatalf("want an escalation after one intake rerun, got waiting=%s runs=%v reason=%q", st.Waiting, st.Runs, st.Reason)
	}
}

func TestEditedTicketRestarts(t *testing.T) {
	g := newRig(t, "svc")
	ctx := context.Background()
	must(t, g.r.Start(ctx, "T-1", "c", nil))
	ticket := filepath.Join(g.store, "tickets", "T-1.md")
	must(t, os.WriteFile(ticket, []byte("Id: T-1\nTitle: Add version to health\nRepos: svc\n\nNew rule.\n"), 0o644))
	if err := g.r.Approve(ctx, "c", ""); err == nil {
		t.Fatal("approve took an outdated ticket")
	}
	must(t, g.r.Resume(ctx, "c", "", ""))
	got, _ := os.ReadFile(filepath.Join(g.store, "changes", "c", "ticket.md"))
	notes, _ := os.ReadFile(filepath.Join(g.store, "changes", "c", "answers.md"))
	if !strings.Contains(string(got), "New rule.") || !strings.Contains(string(notes), "- Body.\n+ New rule.") {
		t.Fatalf("ticket %q, answers %q", got, notes)
	}
	if st := g.state(t); st.Runs["intake"] != 2 || st.Waiting != "approve" {
		t.Fatalf("runs %v, waiting %s", st.Runs, st.Waiting)
	}
}
