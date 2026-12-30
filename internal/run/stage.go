package run

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ai-factorio/internal/config"
	"ai-factorio/internal/sandbox"
	"ai-factorio/internal/stage"
)

// stagePRs are the PRs of a change in repos that deploy to stage.
func (r *Runner) stagePRs(st *State) map[string]int {
	out := map[string]int{}
	for _, repo := range st.Repos {
		if n := st.PR[repo]; n > 0 && len(r.F.Repos[repo].Stage) > 0 {
			out[repo] = n
		}
	}
	return out
}

type ghPR struct {
	State, Title string
	Author       struct{ Login string }
	MergeCommit  struct{ Oid string }
}

func (r *Runner) ghPR(ctx context.Context, repo string, n int) (ghPR, error) {
	var pr ghPR
	b, err := r.H.GH(ctx, "pr", "view", strconv.Itoa(n), "--repo", r.F.Repos[repo].GitHub, "--json", "state,title,author,mergeCommit")
	if err == nil {
		err = json.Unmarshal(b, &pr)
	}
	if err != nil {
		return pr, fmt.Errorf("gh pr view %s#%d: %w", repo, n, err)
	}
	return pr, nil
}

// toStage puts the change that just ended in the Stage QA list. A problem here never fails the change.
func (r *Runner) toStage(ctx context.Context) {
	prs := r.stagePRs(r.st)
	if r.F.Stage == nil || r.st.Size == config.Review || len(prs) == 0 {
		return
	}
	for repo, n := range prs { // finished without a merge: there is nothing to check
		if pr, err := r.ghPR(ctx, repo, n); err == nil && pr.State == "CLOSED" {
			return
		}
	}
	it := r.changeItem(r.st, prs)
	err := stage.Update(r.F.Dir, func(l *stage.List) error {
		if l.Find(it.ID) == nil {
			l.Items = append(l.Items, it)
		}
		return nil
	})
	if err != nil {
		fmt.Println("stage list:", err)
		return
	}
	fmt.Println("added to Stage QA")
}

func (r *Runner) changeItem(st *State, prs map[string]int) stage.Item {
	it := stage.Item{ID: st.Change, Change: st.Change, Ticket: st.Ticket, Title: st.Change, PRs: prs, Status: stage.Open, Added: time.Now().UTC()}
	b, _ := os.ReadFile(filepath.Join(r.changeDir(st.Change), "ticket.md"))
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, _ := strings.Cut(l, ":"); strings.TrimSpace(k) == "Title" && strings.TrimSpace(v) != "" {
			it.Title = strings.TrimSpace(v)
			break
		}
	}
	return it
}

// StageAdd puts a PR in the list by link. The PR of a factory change adds that whole change.
func (r *Runner) StageAdd(ctx context.Context, link string) error {
	if r.F.Stage == nil {
		return errNoStage
	}
	m := prLine.FindStringSubmatch("PR: " + strings.TrimSpace(link))
	if m == nil {
		return fmt.Errorf("stage add: %q, want a PR link or owner/repo#n", link)
	}
	repo := ""
	for name, c := range r.F.Repos {
		if strings.EqualFold(c.GitHub, m[1]) {
			repo = name
		}
	}
	if repo == "" {
		return fmt.Errorf("%s is not a repo in factory.yaml", m[1])
	}
	if len(r.F.Repos[repo].Stage) == 0 {
		return fmt.Errorf("%s has no stage: in factory.yaml, so it does not deploy to stage", repo)
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return err
	}
	pr, err := r.ghPR(ctx, repo, n)
	if err != nil {
		return err
	}
	if pr.State == "CLOSED" {
		return fmt.Errorf("%s#%d is closed without a merge", repo, n)
	}
	it := stage.Item{ID: fmt.Sprintf("%s-%d", repo, n), Title: pr.Title, Author: pr.Author.Login,
		PRs: map[string]int{repo: n}, Status: stage.Open, Added: time.Now().UTC()}
	ents, err := os.ReadDir(filepath.Join(r.F.Dir, "changes"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range ents {
		if st, err := loadState(r.changeDir(e.Name())); err == nil && st.Size != config.Review && st.PR[repo] == n {
			it = r.changeItem(st, r.stagePRs(st))
			break
		}
	}
	err = stage.Update(r.F.Dir, func(l *stage.List) error {
		if old := l.Find(it.ID); old == nil {
			l.Items = append(l.Items, it)
		} else if old.Status == stage.Skipped {
			old.Status = stage.Open
		} else {
			return fmt.Errorf("%s is in the list already", it.ID)
		}
		return nil
	})
	if err == nil {
		fmt.Printf("added %s: %s\n", it.ID, it.Title)
	}
	return err
}

var errNoStage = errors.New("this store has no stage: in factory.yaml (see factory.example.yaml)")

// StageSkip takes items out of the list. `stage add` with the PR link brings one back.
func (r *Runner) StageSkip(ids []string) error {
	return stage.Update(r.F.Dir, func(l *stage.List) error {
		for _, id := range ids {
			it := l.Find(id)
			if it == nil || it.Status != stage.Open {
				return fmt.Errorf("%q is not in the Stage QA list", id)
			}
			it.Status = stage.Skipped
		}
		return nil
	})
}

// StageCheck finds out if stage runs the picked items, and saves the answer in the list.
func (r *Runner) StageCheck(ctx context.Context, ids []string) ([]stage.Item, error) {
	if r.F.Stage == nil {
		return nil, errNoStage
	}
	l, err := stage.Load(r.F.Dir)
	if err != nil {
		return nil, err
	}
	var items []stage.Item
	for _, id := range ids { // all names first: a typo stops the batch before any work
		it := l.Find(id)
		if it == nil || it.Status != stage.Open {
			return nil, fmt.Errorf("%q is not in the Stage QA list", id)
		}
		items = append(items, *it)
	}
	pins := r.F.Stage
	rd := &stage.Reader{Pins: stage.Pins{Dir: r.F.RepoPath(pins.Repo), Base: cmp.Or(r.F.Repos[pins.Repo].Base, "main"),
		File: pins.File, Release: regexp.MustCompile(pins.Release)}}
	for i := range items {
		c := r.stageCheck(ctx, rd, items[i])
		items[i].Check = &c
	}
	return items, stage.Update(r.F.Dir, func(l *stage.List) error {
		for _, it := range items {
			if x := l.Find(it.ID); x != nil {
				x.Check = it.Check
			}
		}
		return nil
	})
}

// stageCheck joins the answers for the PRs of one item. All of them must be on stage. A clear "no" wins over
// "unknown": only an item that may be on stage can be run anyway.
func (r *Runner) stageCheck(ctx context.Context, rd *stage.Reader, it stage.Item) stage.Check {
	c := stage.Check{State: stage.OnStage, At: time.Now().UTC()}
	var texts []string
	for _, repo := range slices.Sorted(maps.Keys(it.PRs)) {
		n := it.PRs[repo]
		ref := fmt.Sprintf("%s#%d", repo, n)
		var state, text string
		pr, err := r.ghPR(ctx, repo, n)
		switch {
		case err != nil:
			state, text = stage.Unknown, err.Error()
		case pr.State != "MERGED":
			state, text = stage.NotMerged, ref+" is not merged"
		case !fullSHA.MatchString(pr.MergeCommit.Oid):
			state, text = stage.Unknown, ref+": GitHub gives no merge commit"
		default:
			state, text = rd.Look(ctx, ref, stage.Repo{Dir: r.F.RepoPath(repo), SHA: pr.MergeCommit.Oid, Services: r.F.Repos[repo].Stage})
		}
		texts = append(texts, text)
		if c.State == stage.OnStage || c.State == stage.Unknown && state != stage.OnStage {
			c.State = state
		}
	}
	c.Text = strings.Join(texts, "\n")
	return c
}

// StageText is the open list, for the terminal.
func (r *Runner) StageText() (string, error) {
	if r.F.Stage == nil {
		return "", errNoStage
	}
	items, err := StageItems(r.F.Dir)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, it := range items {
		if it.Phase == StageWorks {
			continue
		}
		var prs []string
		for _, repo := range slices.Sorted(maps.Keys(it.PRs)) {
			prs = append(prs, fmt.Sprintf("%s#%d", repo, it.PRs[repo]))
		}
		fmt.Fprintf(&b, "%s  %s\n  %s · %s\n", it.ID, it.Title, strings.Join(prs, ", "), it.Phase)
		for _, l := range strings.Split(strings.TrimSpace(it.Text+"\n"+it.Detail), "\n") {
			if l != "" {
				fmt.Fprintf(&b, "  %s\n", l)
			}
		}
		if it.Fix != "" {
			fmt.Fprintf(&b, "  fix ticket: %s\n", it.Fix)
		}
		if it.Check != nil {
			fmt.Fprintf(&b, "  %s (checked %s)\n", strings.ReplaceAll(it.Check.Text, "\n", "\n  "), it.Check.At.Local().Format("2006-01-02 15:04"))
		}
	}
	if b.Len() == 0 {
		return "Stage QA: nothing to check\n", nil
	}
	return b.String(), nil
}

// Phase of an item, worked out from its last run, so the list never disagrees with the run.
const (
	StageToCheck  = "to-check"
	StageRunning  = "running"
	StageBroken   = "broken"
	StageCantTell = "cant-tell"
	StageWorks    = "works"
)

// StageRun is the change folder of an item's stage runs. The finished change itself stays as it is.
func StageRun(id string) string { return "stage-" + id }

// StageView is an item with its last run.
type StageView struct {
	stage.Item
	Phase  string
	Text   string // the verdict in one line, or why the run stopped
	Detail string // the question for you, or the failed checks
	State  *State // nil before the first run
}

// StageItems is the list as you see it: open items, newest first.
func StageItems(store string) ([]StageView, error) {
	l, err := stage.Load(store)
	if err != nil {
		return nil, err
	}
	var out []StageView
	for _, it := range slices.Backward(l.Items) {
		if it.Status == stage.Open {
			out = append(out, stageView(store, it))
		}
	}
	return out, nil
}

func stageView(store string, it stage.Item) StageView {
	v := StageView{Item: it, Phase: StageToCheck}
	dir := filepath.Join(store, "changes", StageRun(it.ID))
	st, err := loadState(dir)
	if err != nil || st.Size != config.StageQA {
		return v
	}
	v.State = st
	if running(st) {
		v.Phase = StageRunning
		return v
	}
	res := lastStageResult(dir, st)
	switch {
	case st.Status == "done" && res != nil && res.Verdict == "pass":
		v.Phase, v.Text = StageWorks, res.Summary
	case st.Status == "done" && res != nil && res.Verdict == "changes":
		v.Phase, v.Text, v.Detail = StageBroken, res.Summary, res.Feedback
	case st.Status == "waiting" && res != nil && st.Waiting == "halt":
		v.Phase, v.Text, v.Detail = StageCantTell, res.Summary, res.Feedback
	case st.Status == "waiting":
		v.Phase, v.Text = StageCantTell, st.Reason
	case st.Status == "running":
		v.Text = "the last run stopped before it had a verdict"
	case st.Status == "stopped" && len(st.Runs) > 0:
		v.Text = "stopped"
	}
	return v
}

// lastStageResult is the result of the newest round of the one step of a stage run.
func lastStageResult(dir string, st *State) *Result {
	for name, n := range st.Runs {
		if res, err := readResult(filepath.Join(dir, "results", fmt.Sprintf("%s-r%d.json", name, n))); err == nil {
			return res
		}
	}
	return nil
}

// StagePrepare checks the picked items and makes the run folder of each one that is on stage. anyway also takes the
// items whose stage version cannot be read. It returns every item with its answer, and the ids that can run.
func (r *Runner) StagePrepare(ctx context.Context, ids []string, anyway bool) (items []stage.Item, ready []string, err error) {
	if len(r.Full.For(config.StageQA).Units) == 0 {
		return nil, nil, errors.New("pipeline.yaml has no stage steps (sizes: [stage])")
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, id := range ids {
		st, err := loadState(r.changeDir(StageRun(id)))
		if err != nil {
			if errors.Is(err, errNoState) {
				continue
			}
			return nil, nil, err
		}
		if st.Size != config.StageQA {
			return nil, nil, fmt.Errorf("the change %s uses the folder of this stage run", StageRun(id))
		}
		if running(st) {
			return nil, nil, fmt.Errorf("%s runs already", id)
		}
	}
	if items, err = r.StageCheck(ctx, ids); err != nil {
		return nil, nil, err
	}
	for _, it := range items {
		if it.Check.State != stage.OnStage && (it.Check.State != stage.Unknown || !anyway) {
			continue
		}
		if err := r.stageFolder(it); err != nil {
			return items, ready, err
		}
		ready = append(ready, it.ID)
	}
	return items, ready, nil
}

func (r *Runner) stageFolder(it stage.Item) error {
	name := StageRun(it.ID)
	dir := r.changeDir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	repos := slices.Sorted(maps.Keys(it.PRs))
	var b strings.Builder
	fmt.Fprintf(&b, "Title: Stage QA: %s\nRepos: %s\nSize: %s\n", it.Title, strings.Join(repos, ", "), config.StageQA)
	if it.Change != "" {
		fmt.Fprintf(&b, "Change: /store/changes/%s\n", it.Change)
	}
	for _, repo := range repos {
		fmt.Fprintf(&b, "PR: %s#%d\n", r.F.Repos[repo].GitHub, it.PRs[repo])
	}
	for _, l := range strings.Split(it.Check.Text, "\n") {
		fmt.Fprintf(&b, "Stage: %s\n", l)
	}
	// named here, because an agent that must find them itself used curl, which the sandbox network blocks
	var tools []string
	for name, boxes := range r.F.MCP {
		if slices.Contains(boxes, "checker") {
			tools = append(tools, name)
		}
	}
	slices.Sort(tools)
	fmt.Fprintf(&b, "Tools: %s\n", cmp.Or(strings.Join(tools, ", "), "none"))
	if err := os.WriteFile(filepath.Join(dir, "ticket.md"), []byte(b.String()), 0o644); err != nil {
		return err
	}
	// no ticket id and no PRs in the state: the PRs are merged, and a merged PR ends a normal run
	st, err := loadState(dir)
	if errors.Is(err, errNoState) {
		st, err = newState(name, "", repos), nil
	}
	if err != nil {
		return err
	}
	if st.Status == "done" { // a new check of the same item: its budget starts again, its rounds go on
		st.CostUSD, st.Credits = 0, 0
		if err := os.Remove(filepath.Join(dir, "fix-ticket.md")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	st.Repos, st.Size, st.Mode, st.Cursor = repos, config.StageQA, r.F.ModeName, 0
	st.Status, st.Waiting, st.Reason, st.PID = "stopped", "", "", 0
	return writeState(dir, st)
}

// StageGo runs the check of one prepared item. A broken one gets a drafted fix ticket, which nobody starts but you.
func (r *Runner) StageGo(ctx context.Context, id, answer string) error {
	if err := r.Resume(ctx, StageRun(id), "", answer); err != nil {
		return err
	}
	res := lastStageResult(r.dir, r.st)
	if r.st.Status != "done" || res == nil || res.Verdict != "changes" {
		return nil
	}
	fix, err := r.draftFix(id)
	if err != nil {
		return fmt.Errorf("fix ticket: %w", err)
	}
	if fix != "" {
		fmt.Println("fix ticket drafted:", fix)
	}
	return nil
}

// draftFix gives fix-ticket.md of a run an Id and puts it in tickets/. It never overwrites a ticket: a draft that
// you did not start yet stays the one of the item.
func (r *Runner) draftFix(id string) (string, error) {
	b, err := os.ReadFile(filepath.Join(r.dir, "fix-ticket.md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	l, err := stage.Load(r.F.Dir)
	if err != nil {
		return "", err
	}
	it := l.Find(id)
	if it == nil {
		return "", fmt.Errorf("%q is not in the Stage QA list", id)
	}
	if it.Fix != "" && !r.ticketStarted(it.Fix) {
		return it.Fix, nil
	}
	body := regexp.MustCompile(`(?m)^Id:.*\n?`).ReplaceAllString(string(b), "")
	dir := filepath.Join(r.F.Dir, "tickets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for k := 2; ; k++ {
		// T-34-2 belongs to the conversation that wrote T-34, so its explorer can answer questions (D48)
		fix := fmt.Sprintf("%s-%d", it.Ticket, k)
		if !baseTicket.MatchString(it.Ticket) {
			fix = sandbox.NextTicketID(r.F.Dir, r.F.Prefix)
		}
		f, err := os.OpenFile(filepath.Join(dir, fix+".md"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintf(f, "Id: %s\n%s", fix, body)
		if err := errors.Join(err, f.Close()); err != nil {
			return "", err
		}
		return fix, stage.Update(r.F.Dir, func(l *stage.List) error {
			if x := l.Find(id); x != nil {
				x.Fix = fix
			}
			return nil
		})
	}
}

// baseTicket is a ticket Id without a suffix.
var baseTicket = regexp.MustCompile(`^[A-Z][A-Z0-9]*-\d+$`)

func (r *Runner) ticketStarted(id string) bool {
	ents, _ := os.ReadDir(filepath.Join(r.F.Dir, "changes"))
	return slices.ContainsFunc(ents, func(e os.DirEntry) bool {
		st, err := loadState(r.changeDir(e.Name()))
		return err == nil && st.Ticket == id
	})
}

var stageWords = map[string]string{"pass": "works", "changes": "broken"}

// doneText is the last message of a run.
func (r *Runner) doneText() string {
	if r.st.Size == config.StageQA {
		if res := lastStageResult(r.dir, r.st); res != nil {
			return "on stage: " + cmp.Or(stageWords[res.Verdict], res.Verdict) + ". " + res.Summary
		}
	}
	return "done"
}
