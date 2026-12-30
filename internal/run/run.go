// Package run walks pipeline.yaml for one change: steps, done checks, verdict loop, gates, budgets, state.
// No step names live here (D22): everything comes from the pipeline.
package run

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
	"ai-factorio/internal/inbox"
	"ai-factorio/internal/sandbox"
	"ai-factorio/internal/stats"

	"gopkg.in/yaml.v3"
)

// Hooks are the outside world. Tests replace them; --fake-agent replaces Run.
type Hooks struct {
	Run         func(context.Context, sandbox.Step) (sandbox.Outcome, error)
	Exec        func(ctx context.Context, sb, workDir, command, logPath string) (int, error)
	EnsureClone func(ctx context.Context, sb, repo, change string, pr int, sha string) (string, error)
	GH          func(ctx context.Context, args ...string) ([]byte, error)
	Notify      func(n Note)
	Prune       func(ctx context.Context, out io.Writer) error // nil: no docker cleanup when a change is done
	Record      func(stats.Row) error                          // nil: no statistics (fake agent, tests)
}

// Note is one notification. Icon is a status symbol, Change the change it is about, Text the message.
type Note struct{ Icon, Change, Text string }

func DefaultHooks(fakeAgent bool, f *config.Factory) Hooks {
	h := Hooks{
		Run: sandbox.Run, Exec: sandbox.Exec, EnsureClone: sandbox.EnsureClone,
		GH: func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "gh", args...).Output()
		},
		Notify: func(n Note) {
			tgSend("https://api.telegram.org", f.Telegram, n)
		},
	}
	if fakeAgent {
		h.Run = sandbox.FakeRun
	} else {
		h.Prune = sandbox.PruneIfFull
		h.Record = func(row stats.Row) error { return stats.Add(config.StatsFile(), row) }
	}
	return h
}

type Runner struct {
	F         *config.Factory
	Full      *config.Pipeline // every step of pipeline.yaml
	P         *config.Pipeline // the steps of the open change's size
	H         Hooks
	PollEvery time.Duration // done-check poll interval
	PollFor   time.Duration // how long to poll after the agent exits

	mu   sync.Mutex // guards st
	evMu sync.Mutex // guards events.jsonl
	st   *State
	dir  string // host change dir

	consulted string // step names the explorer was asked about in the current visit; cleared when the cursor moves
}

func New(f *config.Factory, p *config.Pipeline, h Hooks) *Runner {
	return &Runner{F: f, Full: p, P: p.For(""), H: h, PollEvery: 10 * time.Second, PollFor: 2 * time.Minute}
}

func (r *Runner) changeDir(change string) string { return filepath.Join(r.F.Dir, "changes", change) }

func (r *Runner) open(change string) error {
	r.dir = r.changeDir(change)
	st, err := loadState(r.dir)
	if err != nil {
		return fmt.Errorf("%s: %w", change, err)
	}
	r.st = st
	r.P = r.Full.For(st.Size)
	return nil
}

// ---- commands ----

// TicketRepos is the repos named by the first non-empty `Repos:` line of a ticket.
func TicketRepos(ticket string) []string {
	for _, l := range strings.Split(ticket, "\n") {
		if k, v, _ := strings.Cut(l, ":"); strings.TrimSpace(k) == "Repos" {
			var out []string
			for _, x := range strings.Split(v, ",") {
				if x = strings.TrimSpace(x); x != "" {
					out = append(out, x)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

// TicketSize is the flow named by the `Size:` line of a ticket, or "" for normal.
func TicketSize(ticket string) string {
	for _, l := range strings.Split(ticket, "\n") {
		if k, v, _ := strings.Cut(l, ":"); strings.TrimSpace(k) == "Size" {
			if v = strings.ToLower(strings.TrimSpace(v)); v != "" && v != config.Sizes[0] {
				return v
			}
		}
	}
	return ""
}

var (
	prLine = regexp.MustCompile(`(?m)^PR:[ \t]*(?:https://github\.com/)?([\w.-]+/[\w.-]+?)(?:#|/pull/)(\d+)/?[ \t\r]*$`)
	// `Range: owner/repo base..head`: commits without a PR, e.g. main since the last release.
	rangeLine = regexp.MustCompile(`(?m)^Range:[ \t]*(?:https://github\.com/)?([\w.-]+/[\w.-]+)[ \t]+([\w./-]+?)\.\.\.?([\w./-]+)[ \t\r]*$`)
	fullSHA   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// review is what a review ticket targets, one target per repo.
type review struct {
	repos     []string
	prs       map[string]int    // 0 for a range
	sha, base map[string]string // the head under review; base is set for a range only
}

// reviewTargets reads the `PR:` and `Range:` lines and pins their commits: a review is valid only for these.
func (r *Runner) reviewTargets(ctx context.Context, ticket string) (*review, error) {
	v := &review{prs: map[string]int{}, sha: map[string]string{}, base: map[string]string{}}
	add := func(github string) (string, error) {
		for name, c := range r.F.Repos {
			if !strings.EqualFold(c.GitHub, github) {
				continue
			}
			if _, ok := v.prs[name]; ok {
				return "", fmt.Errorf("two targets for %s: one `PR:` or `Range:` line per repo. For several merged PRs use one `Range: %s base..head`", name, c.GitHub)
			}
			v.prs[name] = 0
			v.repos = append(v.repos, name)
			return name, nil
		}
		return "", fmt.Errorf("%s is not a repo in factory.yaml", github)
	}
	for _, m := range prLine.FindAllStringSubmatch(ticket, -1) {
		name, err := add(m[1])
		if err != nil {
			return nil, err
		}
		v.prs[name], _ = strconv.Atoi(m[2])
		b, err := r.H.GH(ctx, "pr", "view", m[2], "--repo", r.F.Repos[name].GitHub, "--json", "headRefOid")
		if err != nil {
			return nil, fmt.Errorf("gh pr view %s#%s: %w", name, m[2], err)
		}
		var pr struct{ HeadRefOid string }
		if err := json.Unmarshal(b, &pr); err != nil || !fullSHA.MatchString(pr.HeadRefOid) {
			return nil, fmt.Errorf("gh pr view %s#%s: no head commit", name, m[2])
		}
		v.sha[name] = pr.HeadRefOid
	}
	for _, m := range rangeLine.FindAllStringSubmatch(ticket, -1) {
		name, err := add(m[1])
		if err != nil {
			return nil, err
		}
		for _, x := range []struct {
			ref  string
			into map[string]string
		}{{m[2], v.base}, {m[3], v.sha}} {
			b, err := r.H.GH(ctx, "api", "repos/"+r.F.Repos[name].GitHub+"/commits/"+x.ref, "--jq", ".sha")
			if err != nil || !fullSHA.MatchString(strings.TrimSpace(string(b))) {
				return nil, fmt.Errorf("Range: %s: no commit %q on GitHub", name, x.ref)
			}
			x.into[name] = strings.TrimSpace(string(b))
		}
		if v.base[name] == v.sha[name] {
			return nil, fmt.Errorf("Range: %s: %s and %s are the same commit, nothing to review", name, m[2], m[3])
		}
	}
	if len(v.repos) == 0 {
		return nil, errors.New("a review ticket needs a `PR: owner/repo#n` or `Range: owner/repo base..head` line")
	}
	return v, nil
}

// Start creates the change folder from tickets/<id>.md and runs until a gate.
func (r *Runner) Start(ctx context.Context, ticketID, change string, repos []string) error {
	ticket, err := os.ReadFile(filepath.Join(r.F.Dir, "tickets", ticketID+".md"))
	if err != nil {
		return err
	}
	title := ""
	for _, l := range strings.Split(string(ticket), "\n") {
		k, v, _ := strings.Cut(l, ":")
		switch strings.TrimSpace(k) {
		case "Title":
			title = strings.TrimSpace(v)
		}
	}
	size := TicketSize(string(ticket))
	if size != "" && !slices.Contains(config.Sizes, size) {
		return fmt.Errorf("Size: %q in the ticket, want one of %s", size, strings.Join(config.Sizes, ", "))
	}
	if size == config.StageQA {
		return errors.New("Size: stage is not for tickets: use `factory stage run`")
	}
	var rv *review
	if size == config.Review {
		if len(r.Full.For(size).Units) == 0 {
			return errors.New("pipeline.yaml has no review steps (sizes: [review])")
		}
		// the PR and Range lines say which repos, not --repos or Repos:
		if rv, err = r.reviewTargets(ctx, string(ticket)); err != nil {
			return err
		}
		repos = rv.repos
	}
	if len(repos) == 0 {
		repos = TicketRepos(string(ticket))
	}
	if change == "" {
		change = kebab(title)
		if change == "" {
			change = kebab(ticketID)
		}
	}
	if change != kebab(change) || change == "" {
		return fmt.Errorf("change name %q is not kebab-case", change)
	}
	if len(repos) == 0 {
		return errors.New("no repos: give --repos or a Repos: line in the ticket")
	}
	for _, x := range repos {
		if _, ok := r.F.Repos[x]; !ok {
			return fmt.Errorf("repo %q is not in factory.yaml", x)
		}
	}
	r.dir = r.changeDir(change)
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		return fmt.Errorf("change %s: %w", change, err)
	}
	meta, _ := yaml.Marshal(struct {
		Ticket  string   `yaml:"ticket"`
		Repos   []string `yaml:"repos"`
		Created string   `yaml:"created"`
	}{ticketID, repos, time.Now().Format("2006-01-02")})
	for name, b := range map[string][]byte{"ticket.md": ticket, "meta.yaml": meta} {
		if err := os.WriteFile(filepath.Join(r.dir, name), b, 0o644); err != nil {
			return err
		}
	}
	r.st = newState(change, ticketID, repos)
	r.st.Mode = r.F.ModeName
	r.st.Size, r.P = size, r.Full.For(size)
	if rv != nil {
		r.st.PR, r.st.SHA, r.st.Base = rv.prs, rv.sha, rv.base
	}
	if err := writeState(r.dir, r.st); err != nil {
		return err
	}
	r.event("", "", 0, "start", "ticket "+ticketID)
	fmt.Printf("change %s started (repos: %s, flow: %s)\n", change, strings.Join(repos, ", "), cmp.Or(size, config.Sizes[0]))
	return r.loop(ctx)
}

// Approve passes an approve gate and continues.
func (r *Runner) Approve(ctx context.Context, change, note string) error {
	if err := r.open(change); err != nil {
		return err
	}
	if err := r.busy(); err != nil {
		return err
	}
	if r.st.Waiting != "approve" {
		return fmt.Errorf("%s is not waiting for approval (status %s %s)", change, r.st.Status, r.st.Waiting)
	}
	if t, err := r.newTicket(); err != nil {
		return err
	} else if t != nil {
		return fmt.Errorf("the ticket changed after this run read it: run `factory resume %s`, then approve", change)
	}
	r.st.Note = note
	r.event("", "", 0, "approve", note)
	if err := r.recordAnswer(note); err != nil {
		return err
	}
	return r.continueRun(ctx)
}

// recordAnswer appends a note to answers.md, the agreed intent every later step reads,
// so a reviewer sees what was decided, not only the step that got the note in its prompt.
// source is "human" or "explorer". answers.md survives a rerun of intake, unlike intake.md.
func (r *Runner) recordAnswer(note string) error { return r.recordFrom(note, "human") }

func (r *Runner) recordFrom(note, source string) error {
	if strings.TrimSpace(note) == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(r.dir, "answers.md"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "\n## %s %s\n%s\n", time.Now().Format("2006-01-02 15:04"), source, note)
	return err
}

// newTicket is tickets/<id>.md when it differs from the change's copy, else nil.
func (r *Runner) newTicket() ([]byte, error) {
	now, err := os.ReadFile(filepath.Join(r.F.Dir, "tickets", r.st.Ticket+".md"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	old, err := os.ReadFile(filepath.Join(r.dir, "ticket.md"))
	if err != nil || bytes.Equal(old, now) {
		return nil, err
	}
	return now, nil
}

// refreshTicket takes an edited ticket into the change and records the difference in answers.md.
// The flow and the repos are fixed at start, so a change of those is refused.
func (r *Runner) refreshTicket() (bool, error) {
	now, err := r.newTicket()
	if now == nil || err != nil {
		return false, err
	}
	path := filepath.Join(r.dir, "ticket.md")
	old, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	sizeChanged := TicketSize(string(now)) != TicketSize(string(old))
	newRepo := slices.ContainsFunc(TicketRepos(string(now)), func(x string) bool { return !slices.Contains(r.st.Repos, x) })
	if sizeChanged || newRepo {
		return false, errors.New("the ticket changed its Size or Repos: start a new change (--change <name>)")
	}
	note := "Ticket changed. This is newer than the ticket notes above and replaces any that disagree.\n" +
		lineDiff(string(old), string(now))
	if err := r.recordFrom(note, "ticket"); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, now, 0o644)
}

// lineDiff lists removed (-) and added (+) lines.
// ponytail: compares line sets, so moved and repeated lines are not shown; the full ticket is in ticket.md.
func lineDiff(old, now string) string {
	var b strings.Builder
	only := func(sign, in, other string) {
		have := strings.Split(other, "\n")
		for _, l := range strings.Split(in, "\n") {
			if strings.TrimSpace(l) != "" && !slices.Contains(have, l) {
				fmt.Fprintf(&b, "%s %s\n", sign, l)
			}
		}
	}
	only("-", old, now)
	only("+", now, old)
	return b.String()
}

// Resume continues after a halt, escalation, human step or stop. from restarts at a step; answer is the human note.
func (r *Runner) Resume(ctx context.Context, change, from, answer string) error {
	if err := r.open(change); err != nil {
		return err
	}
	if r.st.Status == "done" {
		return fmt.Errorf("%s is done", change)
	}
	if err := r.busy(); err != nil {
		return err
	}
	changed, err := r.refreshTicket()
	if err != nil {
		return err
	}
	if changed {
		from = r.P.Units[0][0].ID // new requirements: plan again from the first step, on the same branch
		fmt.Printf("the ticket changed: start again from %s\n", from)
	}
	switch {
	case from != "":
		i := r.P.Find(from)
		if i < 0 {
			return fmt.Errorf("no step %q in the pipeline", from)
		}
		r.st.Cursor, r.st.Only = i, nil
		r.st.Note = answer
		// New commits count only when the checks run again: never re-pin for a later step.
		if r.st.Size == config.Review && i <= r.P.Find("ci") {
			ticket, err := os.ReadFile(filepath.Join(r.dir, "ticket.md"))
			if err != nil {
				return err
			}
			rv, err := r.reviewTargets(ctx, string(ticket))
			if err != nil {
				return err
			}
			r.st.SHA, r.st.Base = rv.sha, rv.base
		}
	case r.st.Waiting == "human" && r.st.Cursor < len(r.P.Units):
		// A human step is done: write its result files ourselves (CONTRACTS section 3).
		for _, s := range r.P.Units[r.st.Cursor] {
			for _, repo := range r.reposFor(s) {
				name := cj.Name(s.ID, repo)
				r.st.Runs[name]++
				res := Result{Step: s.ID, Repo: repo, Round: r.st.Runs[name], Verdict: "pass", Summary: answer, PR: r.st.PR[repo]}
				if err := writeJSON(filepath.Join(r.dir, "results", cj.File(s.ID, repo, res.Round, ".json")), res); err != nil {
					return err
				}
			}
		}
		r.st.Cursor++
	default:
		r.st.Note = answer
	}
	r.st.Rounds = map[string]int{} // a human looked at it: round limits start over
	r.event("", "", 0, "resume", answer)
	if err := r.recordAnswer(answer); err != nil {
		return err
	}
	return r.continueRun(ctx)
}

// Accept counts a failing step of a waiting change as pass, on the human's word (why).
// The step must be in the unit the change waits at. When every step and repo of that unit then has
// a pass, the run goes on after the unit (an approve gate still waits); else it keeps waiting.
func (r *Runner) Accept(ctx context.Context, change, step, why string) error {
	if err := r.open(change); err != nil {
		return err
	}
	if err := r.busy(); err != nil {
		return err
	}
	if r.st.Status != "waiting" || (r.st.Waiting != "escalate" && r.st.Waiting != "halt") {
		return fmt.Errorf("%s waits for no verdict (status %s %s)", change, r.st.Status, r.st.Waiting)
	}
	if strings.TrimSpace(why) == "" {
		return errors.New("accept: say why (--why)")
	}
	if r.st.Cursor >= len(r.P.Units) {
		return fmt.Errorf("%s is past the last step", change)
	}
	unit := r.P.Units[r.st.Cursor]
	var ids, still []string
	found := false
	for _, s := range unit {
		ids = append(ids, s.ID)
		for _, repo := range r.reposFor(s) {
			name := cj.Name(s.ID, repo)
			res, _ := readResult(filepath.Join(r.dir, "results", cj.File(s.ID, repo, r.st.Runs[name], ".json")))
			pass := res != nil && res.Verdict == "pass"
			switch {
			case s.ID == step && !pass:
				found = true
				r.st.Runs[name]++
				res := Result{Step: s.ID, Repo: repo, Round: r.st.Runs[name], Verdict: "pass", Summary: "accepted by human: " + why, PR: r.st.PR[repo]}
				if err := writeJSON(filepath.Join(r.dir, "results", cj.File(s.ID, repo, res.Round, ".json")), res); err != nil {
					return err
				}
				r.event(s.ID, repo, res.Round, "accept", why)
			case s.ID == step:
				found = true
			case !pass:
				still = append(still, name)
			}
		}
	}
	if !found {
		return fmt.Errorf("%s waits at %s, not at %s", change, strings.Join(ids, " + "), step)
	}
	if err := r.recordAnswer("Accepted " + step + " as pass: " + why); err != nil {
		return err
	}
	if len(still) > 0 {
		fmt.Printf("accepted %s; still failing: %s. Accept those too, or resume --from %s\n", step, strings.Join(still, ", "), ids[0])
		return r.save()
	}
	r.st.Cursor++
	r.st.Rounds = map[string]int{}
	for _, s := range unit {
		if s.Gate == "approve" || s.Gate == "human" {
			return r.wait("approve", fmt.Sprintf("%s accepted. Run `factory approve %s` to continue.", s.ID, r.st.Change))
		}
	}
	return r.continueRun(ctx)
}

func (r *Runner) continueRun(ctx context.Context) error {
	r.st.Status, r.st.Waiting, r.st.Reason = "running", "", ""
	if err := writeState(r.dir, r.st); err != nil {
		return err
	}
	return r.loop(ctx)
}

// Finish marks a change done outside the pipeline, for example when its PR was merged on GitHub
// before the last step. why goes to intake.md and the events. Docker is pruned as at a normal end.
func (r *Runner) Finish(ctx context.Context, change, why string) error {
	if err := r.open(change); err != nil {
		return err
	}
	if r.st.Status == "done" {
		return fmt.Errorf("%s is done already", change)
	}
	if err := r.busy(); err != nil {
		return err
	}
	if strings.TrimSpace(why) == "" {
		return errors.New("finish: say why (--why)")
	}
	return r.finish(ctx, why)
}

func (r *Runner) finish(ctx context.Context, why string) error {
	if err := r.recordAnswer("Finished: " + why); err != nil {
		return err
	}
	r.st.Status, r.st.Waiting, r.st.Reason, r.st.PID, r.st.Cursor = "done", "", "", 0, len(r.P.Units)
	r.event("", "", 0, "done", why)
	r.H.Notify(Note{"✅", r.st.Change, "done: " + firstLine(why)})
	fmt.Println("done:", why)
	if err := r.save(); err != nil {
		return err
	}
	r.toStage(ctx)
	r.prune(ctx)
	return nil
}

// prsMerged: every repo of the change has a PR, and GitHub says each one is merged. Any error = false.
func (r *Runner) prsMerged(ctx context.Context) bool {
	if len(r.st.PR) == 0 {
		return false
	}
	for _, repo := range r.st.Repos {
		n, gh := r.st.PR[repo], r.F.Repos[repo].GitHub
		if n == 0 || gh == "" {
			return false
		}
		b, err := r.H.GH(ctx, "pr", "view", strconv.Itoa(n), "--repo", gh, "--json", "state", "--jq", ".state")
		if err != nil || strings.TrimSpace(string(b)) != "MERGED" {
			return false
		}
	}
	return true
}

// Stop marks the change stopped and interrupts the runner process of the change, if one runs: its
// agent is killed in the sandbox and the step counts as not done. A runner from before state.json had
// a pid only stops before its next unit.
func (r *Runner) Stop(change string) error {
	if err := r.open(change); err != nil {
		return err
	}
	pid := r.st.PID
	r.st.Status = "stopped"
	r.event("", "", 0, "stop", "")
	if err := writeState(r.dir, r.st); err != nil {
		return err
	}
	if pid != 0 && pid != os.Getpid() && runnerAlive(pid) {
		if err := syscall.Kill(pid, syscall.SIGINT); err == nil {
			fmt.Printf("stopping the running step (factory pid %d)\n", pid)
		}
	}
	return nil
}

// busy refuses a second runner for one change: two agents would work in the same clone.
func (r *Runner) busy() error {
	if p := r.st.PID; p != 0 && p != os.Getpid() && runnerAlive(p) {
		return fmt.Errorf("%s: a factory process (pid %d) still runs this change; wait for it, or `factory stop %s` and retry in a few seconds", r.st.Change, p, r.st.Change)
	}
	return nil
}

// runnerAlive: pid is a live factory process. The name check guards against a reused pid.
func runnerAlive(pid int) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	return err == nil && strings.Contains(string(out), "factory")
}

// ---- the loop ----

func (r *Runner) loop(ctx context.Context) error {
	r.mu.Lock()
	r.st.PID = os.Getpid()
	r.mu.Unlock()
	for {
		if d, err := loadState(r.dir); err == nil && d.Status == "stopped" {
			fmt.Println("stopped")
			return nil
		}
		if r.st.Cursor >= len(r.P.Units) {
			r.st.Status, r.st.PID = "done", 0
			r.event("", "", 0, "done", "")
			icon, text := "✅", r.doneText()
			if strings.HasPrefix(text, "on stage: broken") {
				icon = "❌"
			}
			r.H.Notify(Note{icon, r.st.Change, text})
			fmt.Println(text)
			if err := r.save(); err != nil {
				return err
			}
			if r.st.Size == config.StageQA { // it used no docker, and it is in the list already
				return nil
			}
			r.toStage(ctx)
			r.prune(ctx)
			return nil
		}
		if r.prsMerged(ctx) {
			// merged on GitHub before the pipeline got there: more steps would only spend credits
			return r.finish(ctx, "PR merged on GitHub")
		}
		unit := r.P.Units[r.st.Cursor]
		if unit[0].Kind == "human" {
			return r.wait("human", fmt.Sprintf("%s: human step. Run `factory resume %s` when done.", unit[0].ID, r.st.Change))
		}
		if r.st.Only != nil && r.st.Cursor > r.st.OnlyUntil {
			r.st.Only = nil
		}
		outs := r.runUnit(ctx, unit)
		r.st.Note = ""
		act, why := r.decide(unit, outs)
		overBudget := false
		box, _ := inbox.Load(r.dir) // the triage of PR comments counts too
		usd, credits := r.st.CostUSD+box.CostUSD, r.st.Credits+box.Credits
		if b := r.F.Budget; act.Do != "escalate" &&
			((b.ChangeUSD > 0 && usd > b.ChangeUSD) || (b.ChangeCredits > 0 && credits > b.ChangeCredits)) {
			act, why = config.Action{Do: "escalate"}, fmt.Sprintf("change budget spent: $%.2f, %.0f credits", usd, credits)
			overBudget = true
		}
		r.event("", "", 0, "decision", strings.TrimSpace(act.Do+" "+why))
		switch act.Do {
		case "next":
			r.st.Cursor++
			r.consulted = ""
			for _, s := range unit {
				if s.Gate == "approve" || s.Gate == "human" {
					return r.wait("approve", fmt.Sprintf("%s passed. Run `factory approve %s` to continue.", s.ID, r.st.Change))
				}
			}
		case "halt", "escalate":
			// a review stops for the human: the explorer must not decide what a teammate's PR should do
			if overBudget || r.st.Size == config.Review || r.st.Size == config.StageQA || r.asksHuman(outs) || strings.Contains(why, "over max_rounds") || r.st.Consults >= maxConsults {
				return r.wait(act.Do, why)
			}
			answer, ask, ok := r.consult(ctx, unit, outs)
			if !ok {
				return r.wait(act.Do, why)
			}
			if answer != "" { // an answer may come with a question: keep the decided part either way
				r.event("", "", 0, "consult", answer)
				if err := r.recordFrom(answer, "explorer"); err != nil {
					return err
				}
				r.st.Consults++
			}
			if ask != "" {
				return r.wait(act.Do, why+"\nExplorer asks: "+ask)
			}
			r.st.Note = answer
			r.H.Notify(Note{"💬", r.st.Change, "explorer answered: " + firstLine(answer)})
			// same unit runs again; Resume would reset Rounds
		case "back_to":
			r.consulted = ""
			r.st.Cursor = r.P.Find(act.BackTo)
			r.event(act.BackTo, "", r.st.Rounds[act.BackTo], "back_to", why)
			r.H.Notify(Note{"↩️", r.st.Change, fmt.Sprintf("back to %s (round %d): %s", act.BackTo, r.st.Rounds[act.BackTo], firstLine(why))})
		}
		if err := r.save(); err != nil {
			return err
		}
	}
}

// asksHuman: a step with a question for the person says so with `ask:` (D55). The explorer wrote the ticket, so it
// must not judge a check that disagrees with the ticket. human-on-rework: only when the step ran before.
func (r *Runner) asksHuman(outs []outcome) bool {
	return slices.ContainsFunc(outs, func(o outcome) bool {
		if o.res == nil || (o.res.Verdict != "needs-human" && o.res.Verdict != "unclear") {
			return false
		}
		return o.step.Ask == "human" || (o.step.Ask == "human-on-rework" && r.st.Runs[cj.Name(o.step.ID, o.repo)] > 1)
	})
}

type outcome struct {
	step config.Step
	repo string
	res  *Result
	err  error
}

// runUnit runs one step or parallel group. Steps of a group run at once.
// ponytail: the repos of one per-repo step run in sequence; run them at once if multi-repo changes get slow.
func (r *Runner) runUnit(ctx context.Context, unit []config.Step) []outcome {
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		outs []outcome
	)
	for _, s := range unit {
		repos := r.reposFor(s)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, repo := range repos {
				res, err := r.runJob(ctx, s, repo)
				if err != nil {
					r.event(s.ID, repo, 0, "error", err.Error())
				}
				mu.Lock()
				outs = append(outs, outcome{s, repo, res, err})
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return outs
}

func (r *Runner) reposFor(s config.Step) []string {
	if s.Per != "repo" {
		return []string{""}
	}
	if r.st.Only != nil {
		return r.st.Only
	}
	return r.st.Repos
}

var rank = map[string]int{"next": 0, "back_to": 1, "halt": 2, "escalate": 3}

// decide folds the outcomes of a unit into one action: escalate > halt > back_to (earliest target) > next.
func (r *Runner) decide(unit []config.Step, outs []outcome) (config.Action, string) {
	best, why := config.Action{Do: "next"}, ""
	acts := make([]config.Action, len(outs))
	for i, o := range outs {
		a, w := config.Action{Do: "escalate"}, ""
		if o.err != nil {
			w = fmt.Sprintf("%s: %v", cj.Name(o.step.ID, o.repo), o.err)
		} else {
			a = o.step.Action(o.res.Verdict)
			w = fmt.Sprintf("%s %s: %s", cj.Name(o.step.ID, o.repo), o.res.Verdict, o.res.Summary)
			if (a.Do == "halt" || o.res.Verdict == "needs-human") && o.res.Feedback != "" { // the question itself
				w += "\n" + o.res.Feedback
			}
		}
		acts[i] = a
		if rank[a.Do] > rank[best.Do] || (a.Do == "back_to" && best.Do == "back_to" && r.P.Find(a.BackTo) < r.P.Find(best.BackTo)) {
			best, why = a, w
		} else if a.Do == best.Do && a.Do != "next" {
			why += "\n" + w
		}
	}
	if best.Do != "back_to" {
		return best, why
	}

	target, _ := r.P.Step(best.BackTo)
	r.st.Rounds[target.ID]++
	if n := r.st.Rounds[target.ID]; n > best.MaxRounds {
		return config.Action{Do: "escalate"}, fmt.Sprintf("%s sent back %d times, over max_rounds %d:\n%s", target.ID, n-1, best.MaxRounds, why)
	}
	var only []string
	allRepos := false
	for i, o := range outs {
		if acts[i].Do != "back_to" || acts[i].BackTo != target.ID {
			continue
		}
		fb := o.res.Feedback
		if fb == "" {
			fb = o.res.Summary
		}
		fb = fmt.Sprintf("%s (%s): %s", cj.Name(o.step.ID, o.repo), o.res.Verdict, fb)
		repos := []string{""}
		if target.Per == "repo" {
			repos = r.st.Repos
			if o.repo != "" {
				repos = []string{o.repo}
				only = append(only, o.repo)
			} else {
				allRepos = true
			}
		}
		for _, repo := range repos {
			k := cj.Name(target.ID, repo)
			r.st.Feedback[k] = append(r.st.Feedback[k], fb)
		}
	}
	if target.Per == "repo" && !allRepos {
		if r.st.Only == nil || r.st.Cursor > r.st.OnlyUntil {
			r.st.OnlyUntil = r.st.Cursor
		}
		r.st.Only = only
	} else {
		r.st.Only = nil
	}
	return best, why
}

// ---- one step for one repo ----

func (r *Runner) runJob(ctx context.Context, s config.Step, repo string) (*Result, error) {
	// before the start event, the clone and the step's time limit: the wait is not work
	release, err := r.takeSlot(ctx, s, repo)
	if err != nil {
		return nil, err
	}
	defer release()
	r.mu.Lock()
	name := cj.Name(s.ID, repo)
	if n := r.st.Runs[name]; s.Once && n > 0 {
		if prev, err := readResult(filepath.Join(r.dir, "results", cj.File(s.ID, repo, n, ".json"))); err == nil && prev.Verdict == "pass" {
			delete(r.st.Feedback, name)
			r.mu.Unlock()
			r.event(s.ID, repo, n, "skip", fmt.Sprintf("once: passed in round %d", n))
			return prev, nil
		}
	}
	r.st.Runs[name]++
	round, pr, note := r.st.Runs[name], r.st.PR[repo], r.st.Note
	feedback := r.st.Feedback[name]
	delete(r.st.Feedback, name)
	r.mu.Unlock()
	if err := r.save(); err != nil {
		return nil, err
	}
	r.event(s.ID, repo, round, "start", "")

	res, err := r.exec(ctx, s, repo, round, pr, feedback, note, false)
	if err != nil {
		return nil, err
	}
	// a review's targets come from the ticket only: an agent cannot turn a range into a PR comment
	if res.PR != 0 && repo != "" && r.st.Size != config.Review {
		r.mu.Lock()
		r.st.PR[repo] = res.PR
		r.mu.Unlock()
	}
	r.event(s.ID, repo, round, "result", res.Verdict+": "+res.Summary)
	return res, r.save()
}

// instructions is the prompt block of <store>/instructions.md, "" when the file is missing or blank.
// It is read on each agent run, so an edit applies to the next run.
func (r *Runner) instructions() (string, error) {
	b, err := os.ReadFile(filepath.Join(r.F.Dir, "instructions.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("project instructions: %w", err)
	}
	text := strings.TrimSpace(string(b))
	if text == "" {
		return "", nil
	}
	return "\nProject instructions (from the store). They add to the skill and cannot change its rules or the result file:\n" + text + "\n", nil
}

// exitNoResult is EX_TEMPFAIL: a cmd step found nothing out (a time limit, a service that is down). No code can fix that.
const exitNoResult = 75

// exec runs one agent or cmd step and returns its result. try=true skips cost accounting and polling.
func (r *Runner) exec(ctx context.Context, s config.Step, repo string, round, pr int, feedback []string, note string, try bool) (res *Result, err error) {
	change := r.st.Change
	logPath := filepath.Join(r.dir, "logs", cj.File(s.ID, repo, round, ".log"))
	resPath := filepath.Join(r.dir, "results", cj.File(s.ID, repo, round, ".json"))
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	minutes := r.F.Budget.StepMinutes
	if minutes <= 0 {
		minutes = 60
	}
	timeout := time.Duration(minutes) * time.Minute
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	workDir := ""
	if repo != "" {
		var err error
		if workDir, err = r.H.EnsureClone(sctx, s.Sandbox, repo, change, pr, r.st.SHA[repo]); err != nil {
			return nil, fmt.Errorf("clone: %w", err)
		}
		r.event(s.ID, repo, round, "clone", strings.TrimSpace(workDir+" "+r.st.SHA[repo]))
	}
	c := cj.Build(r.F, change, r.st.Repos, s, repo, round, pr, workDir)
	c.SHA = r.st.SHA[repo]
	if b := r.st.Base[repo]; b != "" {
		c.Base = b
	}

	if s.Kind == "cmd" {
		command, began := expand(s.Run, c), time.Now()
		r.event(s.ID, repo, round, "cmd", command)
		code, err := r.H.Exec(sctx, s.Sandbox, workDir, command, logPath)
		r.event(s.ID, repo, round, "exit", fmt.Sprintf("exit %d · %s", code, time.Since(began).Round(time.Second)))
		if err != nil {
			return nil, fmt.Errorf("exec: %w", err)
		}
		res := &Result{Step: s.ID, Repo: repo, Round: round, Verdict: "pass", Summary: "exit 0"}
		if code != 0 {
			res.Verdict, res.Summary, res.Feedback = "changes", fmt.Sprintf("exit %d", code), tail(logPath, 200)
		}
		if code == exitNoResult {
			res.Verdict = "needs-human"
		}
		return res, writeJSON(resPath, res)
	}

	ctxPath, err := cj.Write(r.dir, c)
	if err != nil {
		return nil, err
	}
	prompt := fmt.Sprintf("Follow %s/SKILL.md exactly.\nYour context: %s. Read it first.\nWrite your result to %s as the skill says.\n",
		c.SkillDir, ctxPath, c.ResultFile)
	project, err := r.instructions()
	if err != nil {
		return nil, err
	}
	prompt += project
	if len(feedback) > 0 {
		prompt += "\nFeedback from the last round, fix these:\n" + strings.Join(feedback, "\n") + "\n"
	}
	if note != "" {
		prompt += "\nNote from the human: " + note + "\n"
	}
	a := r.F.Agents[s.Agent]
	model := r.F.Models[s.ID] // the mode's model for this step, then the pipeline's, then the agent's default
	if model == "" {
		model = s.Model
	}
	if model == "" {
		model = a.Model
	}
	r.event(s.ID, repo, round, "context", ctxPath)
	r.event(s.ID, repo, round, "prompt", prompt)
	r.event(s.ID, repo, round, "agent", fmt.Sprintf("%s · %s · ai-factorio-%s · timeout %s · log %s", s.Agent, model, s.Sandbox, timeout, logPath))
	began := time.Now()
	out, err := r.H.Run(sctx, sandbox.Step{
		Sandbox: s.Sandbox, Agent: s.Agent, Model: model, Prompt: prompt, WorkDir: workDir,
		Session:   fmt.Sprintf("%s/%s/%s/r%d", change, s.ID, repo, round),
		BudgetUSD: a.BudgetUSD, BudgetCredits: a.BudgetCredits, Timeout: timeout, LogPath: logPath,
	})
	r.event(s.ID, repo, round, "exit", fmt.Sprintf("exit %d · %s · $%.2f · %.0f credits", out.ExitCode, time.Since(began).Round(time.Second), out.CostUSD, out.Credits))
	// recorded at the end: the verdict is known only after the done check
	defer func() {
		row := stats.Row{Step: s.ID, Repo: repo, Round: round, Agent: s.Agent, Model: model, Exit: out.ExitCode, Log: logPath}
		if res != nil {
			row.Verdict = res.Verdict
		}
		r.record(row, out, began)
	}()
	if !try {
		r.mu.Lock()
		r.st.CostUSD += out.CostUSD
		r.st.Credits += out.Credits
		r.mu.Unlock()
	}
	if err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	if try {
		return readResult(resPath)
	}
	if out.ExitCode == 0 {
		// An agent at its credit cap exits 0 without a result: say so now, not after PollFor.
		if _, err := readResult(resPath); err != nil {
			b, _ := os.ReadFile(logPath)
			if hit, last := sandbox.CapHit(s.Agent, b); hit {
				res := &Result{Step: s.ID, Repo: repo, Round: round, Verdict: "needs-human", PR: pr,
					Summary:  fmt.Sprintf("agent stopped at its credit cap (%v): raise agents.%s.budget_credits in factory.yaml, then resume", a.BudgetCredits, s.Agent),
					Feedback: "The agent's last message:\n" + last}
				return res, writeJSON(resPath, res)
			}
		}
	}
	deadline := time.Now().Add(r.PollFor)
	if out.ExitCode != 0 {
		deadline = time.Now() // a failed agent gets one look, no polling
	}
	for polls := 0; ; polls++ {
		res, err := r.checkDone(ctx, s, repo, round, resPath)
		if err == nil {
			found := "result " + resPath
			if res.PR != 0 {
				found += fmt.Sprintf(" · PR #%d", res.PR)
			}
			r.event(s.ID, repo, round, "check", found)
			return res, nil
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("done check (agent exit %d): %w", out.ExitCode, err)
		}
		if polls == 0 {
			r.event(s.ID, repo, round, "check", "not done yet, polling: "+err.Error())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(r.PollEvery):
		}
	}
}

// checkDone returns the step's result when its done check is true (CONTRACTS section 5).
func (r *Runner) checkDone(ctx context.Context, s config.Step, repo string, round int, resPath string) (*Result, error) {
	gh := r.F.Repos[repo].GitHub
	switch {
	case s.Done.PROpen && round == 1: // later rounds: the PR exists already, fall through to the result file
		b, err := r.H.GH(ctx, "pr", "list", "--repo", gh, "--head", r.st.Change, "--state", "open", "--json", "number")
		if err != nil {
			return nil, fmt.Errorf("gh pr list: %w", err)
		}
		var prs []struct{ Number int }
		if err := json.Unmarshal(b, &prs); err != nil || len(prs) == 0 {
			return nil, errors.New("no open PR yet")
		}
		res, err := readResult(resPath)
		if err != nil {
			res = &Result{Step: s.ID, Repo: repo, Round: round, Verdict: "pass", Summary: fmt.Sprintf("PR #%d open", prs[0].Number)}
		}
		res.PR = prs[0].Number
		return res, nil
	default:
		return readResult(resPath)
	}
}

// ---- helpers ----

func (r *Runner) wait(kind, why string) error {
	r.st.Status, r.st.Waiting, r.st.Reason, r.st.PID = "waiting", kind, why, 0
	ev := kind
	if kind == "approve" { // "approve" is your approval
		ev = "wait-approve"
	}
	r.event("", "", 0, ev, why)
	icon := "✋" // human or approve: you act
	if kind == "halt" || kind == "escalate" {
		icon = "⚠️" // the run is stuck
	}
	r.H.Notify(Note{icon, r.st.Change, firstLine(why)})
	fmt.Printf("waiting (%s): %s\n", kind, why)
	return r.save()
}

// save writes state.json, keeping a stop written by `factory stop` meanwhile.
func (r *Runner) save() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, err := loadState(r.dir); err == nil && d.Status == "stopped" {
		r.st.Status = "stopped"
	}
	return writeState(r.dir, r.st)
}

// prune frees docker space in the sandboxes after a change is done (D40). Output: logs/prune.log.
// A failed prune is only an event: the change is done either way.
func (r *Runner) prune(ctx context.Context) {
	if r.H.Prune == nil {
		return
	}
	f, err := openFile(filepath.Join(r.dir, "logs", "prune.log"))
	if err != nil {
		return
	}
	defer f.Close()
	detail := "docker images and volumes cleaned, see logs/prune.log"
	if err := r.H.Prune(ctx, f); err != nil {
		detail = "prune: " + err.Error()
	}
	r.event("", "", 0, "prune", detail)
}

func openFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.Create(path)
}

func (r *Runner) event(step, repo string, round int, ev, detail string) {
	r.evMu.Lock()
	defer r.evMu.Unlock()
	b, _ := json.Marshal(map[string]any{"ts": time.Now().UTC().Format(time.RFC3339), "step": step, "repo": repo,
		"round": round, "event": ev, "detail": detail})
	f, err := os.OpenFile(filepath.Join(r.dir, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

var placeholder = regexp.MustCompile(`\{(checks\.[\w-]+|change|repo|pr|sha|base|github)\}`)

// expand fills cmd placeholders from the ctx JSON (CONTRACTS section 3). A missing check becomes a command that fails with a clear message.
func expand(cmd string, c cj.Ctx) string {
	return placeholder.ReplaceAllStringFunc(cmd, func(m string) string {
		k := m[1 : len(m)-1]
		switch k {
		case "change":
			return c.Change
		case "repo":
			return c.Repo
		case "pr":
			return strconv.Itoa(c.PR)
		case "sha":
			return c.SHA
		case "base":
			return c.Base
		case "github":
			return c.GitHub
		}
		name := strings.TrimPrefix(k, "checks.")
		if v, ok := c.Checks[name]; ok {
			return v
		}
		return fmt.Sprintf("{ echo 'no %s check for %s: intake writes it to changes/%s/checks.yaml, or set it in factory.yaml' >&2; exit 2; }", name, c.Repo, c.Change)
	})
}

func tail(path string, n int) string {
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func kebab(s string) string {
	s = strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 50 {
		s = strings.Trim(s[:50], "-")
	}
	return s
}

// record adds one agent run to the statistics. A failure is only an event: it must not stop the step.
func (r *Runner) record(row stats.Row, out sandbox.Outcome, began time.Time) {
	if r.H.Record == nil {
		return
	}
	u := out.Usage
	if u.Model != "" {
		row.Model = u.Model // what ran, not what was asked for ("auto")
	}
	row.At, row.Seconds = began, time.Since(began).Seconds()
	row.Project, row.Change, row.Mode = stats.Project(r.F.Dir), r.st.Change, r.st.Mode
	row.Offset, row.USD, row.Credits = u.Offset, out.CostUSD, out.Credits
	row.Input, row.Output, row.CacheRead, row.CacheWrite = u.Input, u.Output, u.CacheRead, u.CacheWrite
	if err := r.H.Record(row); err != nil {
		r.event(row.Step, row.Repo, row.Round, "stats", "not recorded: "+err.Error())
	}
}
