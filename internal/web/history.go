// The history of a change, built from its files: the runs of events.jsonl, the ticket and the cost.
package web

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"dwizard-factory/internal/config"
	cj "dwizard-factory/internal/ctx"
	"dwizard-factory/internal/run"
	"dwizard-factory/internal/stats"
)

type stepRun struct {
	Step     string     `json:"step"`
	Repo     string     `json:"repo"`
	Round    int        `json:"round"`
	Lap      int        `json:"lap"`
	State    string     `json:"state"` // pass | fail | running | accepted | stopped
	Verdict  string     `json:"verdict"`
	Summary  string     `json:"summary"`
	Feedback string     `json:"feedback"`
	Start    time.Time  `json:"start"`
	End      *time.Time `json:"end,omitempty"`
	CostUSD  float64    `json:"cost_usd"`
	Credits  float64    `json:"credits"`
	Queued   bool       `json:"queued,omitempty"` // waits for a QA slot
}

// history folds events into runs, oldest first, and counts the laps. live: a runner process works on
// the change now; without one no run is running and none waits in the queue.
func history(dir string, events []run.Event, live bool) ([]stepRun, int) {
	runs, lap := []stepRun{}, 1
	var queued []run.Event // queue events with no start yet
	var prev time.Time     // the event before this one: the last sign of life of a runner that died
	// stop closes the running runs that match; an empty step matches all.
	stop := func(step, repo string, at time.Time) {
		for i := range runs {
			if r := &runs[i]; r.State == "running" && (step == "" || (r.Step == step && r.Repo == repo)) {
				r.State, r.End = "stopped", &at
			}
		}
	}
	unqueue := func(step, repo string) {
		queued = slices.DeleteFunc(queued, func(q run.Event) bool { return step == "" || (q.Step == step && q.Repo == repo) })
	}
	// finish gives a run its result: the file, or the event's "<verdict>: <summary>" when there is none.
	finish := func(r *stepRun, e run.Event) {
		r.Verdict, r.Summary, _ = strings.Cut(e.Detail, ": ")
		file := filepath.Join(dir, "results", cj.File(r.Step, r.Repo, r.Round, ".json"))
		// a step or repo name with a path in it is not one the runner wrote
		if res, err := run.ReadResult(file); err == nil && filepath.Base(file) == cj.File(r.Step, r.Repo, r.Round, ".json") {
			r.Verdict, r.Summary, r.Feedback = res.Verdict, res.Summary, res.Feedback
		}
		r.End = &e.TS
	}
	for _, e := range events {
		switch e.Event {
		case "queue":
			unqueue(e.Step, e.Repo)
			queued = append(queued, e)
		case "start":
			if e.Step == "" { // the start of the change
				break
			}
			stop(e.Step, e.Repo, prev)
			unqueue(e.Step, e.Repo)
			runs = append(runs, stepRun{Step: e.Step, Repo: e.Repo, Round: e.Round, Lap: lap, State: "running", Start: e.TS})
		case "result", "accept":
			i := len(runs) - 1
			for i >= 0 && (runs[i].Step != e.Step || runs[i].Repo != e.Repo || runs[i].Round != e.Round) {
				i--
			}
			if e.Event == "accept" { // a run of its own: the person's pass
				runs = append(runs, stepRun{Step: e.Step, Repo: e.Repo, Round: e.Round, Lap: lap, Start: e.TS})
				r := &runs[len(runs)-1]
				finish(r, run.Event{TS: e.TS, Detail: "pass: " + e.Detail})
				r.State = "accepted"
			} else if i >= 0 {
				r := &runs[i]
				finish(r, e)
				r.State = "fail"
				if r.Verdict == "pass" {
					r.State = "pass"
				}
			}
		case "back_to":
			lap++
		case "error":
			stop(e.Step, e.Repo, e.TS)
			unqueue(e.Step, e.Repo)
		case "stop", "done", "escalate", "halt", "human", "wait-approve":
			stop("", "", e.TS)
			unqueue("", "")
		case "resume":
			stop("", "", prev)
			unqueue("", "")
		}
		prev = e.TS
	}
	if !live {
		stop("", "", prev)
		return runs, lap
	}
	for _, q := range queued {
		round := 1
		for _, r := range runs {
			if r.Step == q.Step && r.Repo == q.Repo {
				round = max(round, r.Round+1)
			}
		}
		runs = append(runs, stepRun{Step: q.Step, Repo: q.Repo, Round: round, Lap: lap, State: "running", Start: q.TS, Queued: true})
	}
	return runs, lap
}

// since is when the change began to wait, or its oldest running (or queued) run started.
func since(status string, runs []stepRun, events []run.Event, updated time.Time) time.Time {
	if status == "running" {
		if i := slices.IndexFunc(runs, func(r stepRun) bool { return r.State == "running" }); i >= 0 {
			return runs[i].Start
		}
	}
	for _, e := range slices.Backward(events) {
		if e.Event != "prune" && e.Event != "stats" { // these come after the change is done
			return e.TS
		}
	}
	return updated
}

// ── Ticket ──────────────────────────────────────────────────────────────────

type ticketDoc struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Goal     string   `json:"goal"`
	Criteria []string `json:"criteria"`
}

var (
	headerLine = regexp.MustCompile(`^(Id|Title|Repos|Size|PR|Range|Jira|Type|Priority):\s*(.*)$`)
	listItem   = regexp.MustCompile(`^(?:[-*]|\d+\.)\s+(?:\[[ xX]\]\s+)?(.*)$`)
)

// readTicket parses a ticket.md. A missing file or part is empty.
func readTicket(path string) ticketDoc {
	d := ticketDoc{Criteria: []string{}}
	b, _ := os.ReadFile(path)
	var goal []string
	inCriteria, inHead, goalDone := false, true, false
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			inHead = inHead && !strings.HasPrefix(t, "##")
			goalDone = goalDone || len(goal) > 0
			inCriteria = strings.EqualFold(strings.TrimSpace(strings.TrimLeft(t, "#")), "acceptance criteria")
			continue
		}
		if m := headerLine.FindStringSubmatch(t); m != nil && inHead && len(goal) == 0 {
			switch m[1] {
			case "Id":
				d.ID = m[2]
			case "Title":
				d.Title = m[2]
			}
			continue
		}
		item := listItem.FindStringSubmatch(t)
		switch {
		case inCriteria && item != nil && line == strings.TrimLeft(line, " \t"):
			d.Criteria = append(d.Criteria, item[1])
		case inCriteria && t != "" && line != t && len(d.Criteria) > 0: // the indented rest of an item
			d.Criteria[len(d.Criteria)-1] += " " + t
		case inCriteria || goalDone:
		case t == "":
			goalDone = len(goal) > 0
		case item != nil && len(goal) == 0: // a list is not a paragraph
		default:
			goal = append(goal, t)
		}
	}
	d.Goal = strings.Join(goal, " ")
	return d
}

// ── Cost ────────────────────────────────────────────────────────────────────

// statsRows are the recorded agent runs of this store. No database, or one we cannot read, is no rows.
func (s *Server) statsRows() []stats.Row {
	all, _ := stats.Load(config.StatsFile()) // ponytail: all rows per request; query by project if the table gets big
	project := stats.Project(s.F.Dir)
	return slices.DeleteFunc(all, func(r stats.Row) bool { return r.Project != project })
}

// runOf is the run a row paid for, or -1. An accept run cost nothing.
func runOf(runs []stepRun, row stats.Row) int {
	return slices.IndexFunc(runs, func(r stepRun) bool {
		return r.State != "accepted" && !r.Queued && r.Step == row.Step && r.Repo == row.Repo && r.Round == row.Round
	})
}

// ofThisChange leaves out rows of an older change that had the same name.
func ofThisChange(events []run.Event, row stats.Row) bool {
	return len(events) == 0 || row.At.After(events[0].TS.Add(-time.Minute))
}

// price adds the recorded cost to the runs of one change.
func price(change string, events []run.Event, runs []stepRun, rows []stats.Row) {
	for _, row := range rows {
		if i := runOf(runs, row); row.Change == change && i >= 0 && ofThisChange(events, row) {
			runs[i].CostUSD += row.USD
			runs[i].Credits += row.Credits
		}
	}
}

type costRow struct {
	Step          string  `json:"step"`
	CostUSD       float64 `json:"cost_usd"`
	Credits       float64 `json:"credits"`
	ReworkUSD     float64 `json:"rework_usd"`
	ReworkCredits float64 `json:"rework_credits"`
}

// costs is GET /api/costs: the spend per step of this store, today (local time) and all. Rework is lap 2 or later.
func (s *Server) costs(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	type change struct {
		events []run.Event
		runs   []stepRun
	}
	changes := map[string]change{}
	today, all := map[string]costRow{}, map[string]costRow{}
	for _, row := range s.statsRows() {
		c, ok := changes[row.Change]
		if !ok && row.Change == filepath.Base(row.Change) {
			c.events, _ = run.ReadEvents(s.dir(row.Change))
			c.runs, _ = history(s.dir(row.Change), c.events, false)
			changes[row.Change] = c
		}
		// a row without a run (consult, a deleted change) counts, but not as rework
		i := runOf(c.runs, row)
		rework := i >= 0 && ofThisChange(c.events, row) && c.runs[i].Lap > 1
		add := func(m map[string]costRow) {
			t := m[row.Step]
			t.Step = row.Step
			t.CostUSD += row.USD
			t.Credits += row.Credits
			if rework {
				t.ReworkUSD += row.USD
				t.ReworkCredits += row.Credits
			}
			m[row.Step] = t
		}
		add(all)
		if !row.At.Before(midnight) {
			add(today)
		}
	}
	list := func(m map[string]costRow) []costRow {
		out := []costRow{}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			out = append(out, m[k])
		}
		return out
	}
	writeJSON(w, map[string][]costRow{"today": list(today), "all": list(all)})
}

// ── Runs ────────────────────────────────────────────────────────────────────

// runRow is one stats.Row for the Run table. Log and Offset stay here: paths on the owner's disk.
type runRow struct {
	At         time.Time `json:"at"`
	Project    string    `json:"project"`
	Change     string    `json:"change"`
	Step       string    `json:"step"`
	Repo       string    `json:"repo"`
	Round      int       `json:"round"`
	Agent      string    `json:"agent"`
	Model      string    `json:"model"`
	Mode       string    `json:"mode"`
	Verdict    string    `json:"verdict"`
	USD        float64   `json:"usd"`
	Credits    float64   `json:"credits"`
	Seconds    float64   `json:"seconds"`
	Input      int64     `json:"input"`
	Output     int64     `json:"output"`
	CacheRead  int64     `json:"cache_read"`
	CacheWrite int64     `json:"cache_write"`
	Exit       int       `json:"exit"`
}

// runs is GET /api/runs: the recorded agent runs of all projects (as in the TUI statistics), newest first.
func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	all, err := stats.Load(config.StatsFile()) // ponytail: all rows in one reply; page it if the table gets big
	if err != nil {
		http.Error(w, "cannot read the statistics", http.StatusInternalServerError) // err has the file path
		return
	}
	out := []runRow{}
	for _, x := range slices.Backward(all) {
		out = append(out, runRow{x.At, x.Project, x.Change, x.Step, x.Repo, x.Round, x.Agent, x.Model, x.Mode, x.Verdict,
			x.USD, x.Credits, x.Seconds, x.Input, x.Output, x.CacheRead, x.CacheWrite, x.Exit})
	}
	writeJSON(w, map[string]any{"project": stats.Project(s.F.Dir), "runs": out})
}
