package stats

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Table is one table of the report, as plain lines for the terminal.
type Table struct {
	Title, Head string
	Rows        []string
}

type sum struct {
	runs, pricedUSD, pricedCr, tasks, firstOK, judged, rounds int
	usd, credits, seconds                                     float64
}

// Report groups the runs by project, by step, and by step and model.
//
// "1st try" is the share of tasks (one step of one repo of one change) that needed nothing more after
// round 1. apply gives its own verdict, so for apply it means that ci or qa never sent it back; for the
// other steps it is the verdict of round 1. For qa and plan-review a low share can mean a strict reviewer.
// ponytail: a change that still runs counts as not sent back until it is.
func Report(rows []Row) []Table {
	type task struct{ project, change, step, repo string }
	last := map[task]int{}
	for _, r := range rows {
		k := task{r.Project, r.Change, r.Step, r.Repo}
		last[k] = max(last[k], r.Round)
	}
	group := func(key func(Row) string) (map[string]*sum, []string) {
		g := map[string]*sum{}
		seen := map[task]bool{}
		var keys []string
		for _, r := range rows {
			k := key(r)
			s := g[k]
			if s == nil {
				s = &sum{}
				g[k], keys = s, append(keys, k)
			}
			s.runs++
			s.usd, s.credits, s.seconds = s.usd+r.USD, s.credits+r.Credits, s.seconds+r.Seconds
			if r.USD > 0 {
				s.pricedUSD++
			}
			if r.Credits > 0 {
				s.pricedCr++
			}
			t := task{r.Project, r.Change, r.Step, r.Repo}
			if r.Round != 1 || seen[t] || r.Step == "consult" {
				continue
			}
			seen[t] = true
			s.tasks, s.rounds = s.tasks+1, s.rounds+last[t]
			switch {
			case r.Step == "apply":
				s.judged++
				if last[t] == 1 {
					s.firstOK++
				}
			case r.Verdict != "":
				s.judged++
				if r.Verdict == "pass" {
					s.firstOK++
				}
			}
		}
		slices.SortFunc(keys, cmp.Compare[string])
		return g, keys
	}
	num := func(format string, v float64, n int) string {
		if n == 0 {
			return "—"
		}
		return fmt.Sprintf(format, v/float64(n))
	}
	money := func(format string, v float64) string {
		if v == 0 {
			return "—"
		}
		return fmt.Sprintf(format, v)
	}
	table := func(title, name string, key func(Row) string, quality bool) Table {
		g, keys := group(key)
		head := fmt.Sprintf("%-34s %5s %9s %8s %8s %8s %7s", name, "runs", "credits", "cr/run", "$", "$/run", "min/run")
		if quality {
			head += fmt.Sprintf(" %9s %7s", "1st try", "rounds")
		}
		t := Table{Title: title, Head: head}
		for _, k := range keys {
			s := g[k]
			line := fmt.Sprintf("%-34s %5d %9s %8s %8s %8s %7s", strings.ReplaceAll(k, "\x00", " "), s.runs,
				money("%.0f", s.credits), num("%.1f", s.credits, s.pricedCr),
				money("%.2f", s.usd), num("%.2f", s.usd, s.pricedUSD), num("%.1f", s.seconds/60, s.runs))
			if quality {
				first := "—"
				if s.judged > 0 {
					first = fmt.Sprintf("%d/%d", s.firstOK, s.judged)
				}
				line += fmt.Sprintf(" %9s %7s", first, num("%.1f", float64(s.rounds), s.tasks))
			}
			t.Rows = append(t.Rows, line)
		}
		return t
	}
	return []Table{
		table("Projects", "project", func(r Row) string { return r.Project }, false),
		table("Cost for each step", "step", func(r Row) string { return r.Step }, true),
		table("Models for each step", "step          model", func(r Row) string { return fmt.Sprintf("%-13s\x00%s", r.Step, r.Model) }, true),
	}
}
