package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ai-factorio/internal/config"
	cj "ai-factorio/internal/ctx"
)

// Status returns a text status of one change, or one line per change when change is empty.
func (r *Runner) Status(change string) (string, error) {
	var b strings.Builder
	if change == "" {
		dirs, err := os.ReadDir(filepath.Join(r.F.Dir, "changes"))
		if err != nil {
			return "", err
		}
		for _, d := range dirs {
			if st, err := loadState(filepath.Join(r.F.Dir, "changes", d.Name())); err == nil && st.Size != config.StageQA { // those are in `factory stage`
				fmt.Fprintf(&b, "%-40s %-8s %-8s at %s\n", d.Name(), st.Status, st.Waiting, r.stepAt(st.Cursor))
			}
		}
		return b.String(), nil
	}
	if err := r.open(change); err != nil {
		return "", err
	}
	st := r.st
	fmt.Fprintf(&b, "change:  %s (ticket %s, repos %s)\nstatus:  %s %s\nat:      %s\ncost:    $%.2f, %.0f credits\n",
		st.Change, st.Ticket, strings.Join(st.Repos, ", "), st.Status, st.Waiting, r.stepAt(st.Cursor), st.CostUSD, st.Credits)
	if st.Reason != "" {
		fmt.Fprintf(&b, "reason:  %s\n", st.Reason)
	}
	files, _ := filepath.Glob(filepath.Join(r.dir, "results", "*.json"))
	sort.Strings(files)
	for _, f := range files {
		if res, err := readResult(f); err == nil {
			fmt.Fprintf(&b, "  %-40s %-12s %s\n", strings.TrimSuffix(filepath.Base(f), ".json"), res.Verdict, res.Summary)
		}
	}
	return b.String(), nil
}

func (r *Runner) stepAt(i int) string {
	if i >= len(r.P.Units) {
		return "end"
	}
	ids := []string{}
	for _, s := range r.P.Units[i] {
		ids = append(ids, s.ID)
	}
	return strings.Join(ids, "+")
}

// Ctx returns the ctx JSON of the step the change is at, for repo (empty: per-change view).
// ponytail: work_dir is the builder clone path from CONTRACTS section 8; checker steps use pr<n>-<step>.
func (r *Runner) Ctx(change, repo string) ([]byte, error) {
	if err := r.open(change); err != nil {
		return nil, err
	}
	s := config.Step{}
	if r.st.Cursor < len(r.P.Units) {
		s = r.P.Units[r.st.Cursor][0]
	}
	workDir := ""
	if repo != "" {
		workDir = "/work/" + repo + "/" + change
	}
	c := cj.Build(r.F, change, r.st.Repos, s, repo, r.st.Runs[cj.Name(s.ID, repo)], r.st.PR[repo], workDir)
	return json.MarshalIndent(c, "", "  ")
}

// Try runs one agent step alone, round 0, with the same prompt shape. State is not changed.
// The step's settings come from the first pipeline step that uses the skill, else copilot in the thinker.
func (r *Runner) Try(ctx context.Context, skill, change, repo string) (*Result, error) {
	if err := r.open(change); err != nil {
		return nil, err
	}
	s := config.Step{ID: skill, Skill: skill, Kind: "agent", Agent: "copilot", Sandbox: "thinker"}
	found := false
	for _, u := range r.P.Units {
		for _, x := range u {
			if x.Kind == "agent" && x.Skill == skill && !found {
				s, found = x, true
			}
		}
	}
	if repo != "" {
		if _, ok := r.F.Repos[repo]; !ok {
			return nil, fmt.Errorf("repo %q is not in factory.yaml", repo)
		}
	}
	return r.exec(ctx, s, repo, 0, r.st.PR[repo], nil, "", true)
}
