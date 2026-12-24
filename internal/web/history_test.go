package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/stats"
)

// events turns "event step repo round detail" lines into events.jsonl, one second apart.
func events(lines ...string) string {
	var b strings.Builder
	for i, l := range lines {
		f := append(strings.SplitN(l, " ", 5), "", "", "", "")
		for j := 1; j <= 2; j++ {
			if f[j] == "-" {
				f[j] = ""
			}
		}
		round := 0
		fmt.Sscan(f[3], &round)
		e, _ := json.Marshal(map[string]any{"ts": time.Date(2026, 12, 17, 9, 0, i, 0, time.UTC), "event": f[0],
			"step": f[1], "repo": f[2], "round": round, "detail": f[4]})
		b.Write(append(e, '\n'))
	}
	return b.String()
}

func write(t *testing.T, s *Server, name, body string) {
	t.Helper()
	p := filepath.Join(s.F.Dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// brief is "step/repo r<round> lap<lap> state[ queued]" per run.
func brief(runs []stepRun) string {
	var out []string
	for _, r := range runs {
		s := fmt.Sprintf("%s/%s r%d lap%d %s", r.Step, r.Repo, r.Round, r.Lap, r.State)
		if r.Queued {
			s += " queued"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestHistory(t *testing.T) {
	for _, c := range []struct {
		name   string
		live   bool
		events []string
		want   string
		laps   int
	}{
		{"clean", false, []string{"start - - 0 ticket T-1", "start intake - 1", "result intake - 1 pass: ok", "done"},
			"intake/ r1 lap1 pass", 1},
		{"repair", false, []string{"start qa a 1", "result qa a 1 changes: bad", "back_to apply - 1 qa", "start apply a 2", "result apply a 2 pass: ok"},
			"qa/a r1 lap1 fail; apply/a r2 lap2 pass", 2},
		{"accept", false, []string{"start apply a 1", "result apply a 1 not-verified: x", "escalate", "accept apply a 2 fine", "skip apply a 2 once"},
			"apply/a r1 lap1 fail; apply/a r2 lap1 accepted", 1},
		{"stop", false, []string{"start apply a 1", "stop"}, "apply/a r1 lap1 stopped", 1},
		{"error", true, []string{"start apply a 1", "error apply a 0 boom"}, "apply/a r1 lap1 stopped", 1},
		{"dead runner", false, []string{"start apply a 1"}, "apply/a r1 lap1 stopped", 1},
		{"dead, then resumed", true, []string{"start apply a 1", "resume", "start apply a 2"},
			"apply/a r1 lap1 stopped; apply/a r2 lap1 running", 1},
		{"two repos", true, []string{"start qa a 1", "start qa b 1", "result qa b 1 pass: ok"},
			"qa/a r1 lap1 running; qa/b r1 lap1 pass", 1},
		{"queue", true, []string{"start qa a 1", "result qa a 1 pass: ok", "start review a 1", "queue qa a 0 waiting"},
			"qa/a r1 lap1 pass; review/a r1 lap1 running; qa/a r2 lap1 running queued", 1},
		{"queue done", true, []string{"queue qa a 0 waiting", "start qa a 1"}, "qa/a r1 lap1 running", 1},
		{"queue, stopped", false, []string{"queue qa a 0 waiting", "stop"}, "", 1},
	} {
		s := newServer(t)
		write(t, s, "changes/c/events.jsonl", events(c.events...))
		write(t, s, "changes/c/state.json", fmt.Sprintf(`{"change":"c","repos":["a","b"],"status":%q}`,
			map[bool]string{true: "running", false: "waiting"}[c.live]))
		d, err := s.load("c")
		if err != nil {
			t.Fatal(err)
		}
		if got := brief(d.Runs); got != c.want || d.Laps != c.laps {
			t.Errorf("%s: laps %d, runs %q, want %d %q", c.name, d.Laps, got, c.laps, c.want)
		}
		if d.Queued != strings.Contains(c.want, "queued") {
			t.Errorf("%s: queued %v", c.name, d.Queued)
		}
	}
}

func TestTicket(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ticket.md")
	for body, want := range map[string]ticketDoc{
		"Id: T-1\nTitle: Delete\nRepos: a\n\nUsers cannot\nremove.\n\nMore.\n\n## Acceptance criteria\n- one\n  and more\n- [ ] two\n\n## Proof\n- three\n": {
			ID: "T-1", Title: "Delete", Goal: "Users cannot remove.", Criteria: []string{"one and more", "two"}},
		"## Acceptance criteria\n- only\n": {Criteria: []string{"only"}},
		"just text":                        {Goal: "just text", Criteria: []string{}},
		"":                                 {Criteria: []string{}},
	} {
		os.WriteFile(p, []byte(body), 0o644)
		if got := readTicket(p); fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
			t.Errorf("%q: got %#v", body, got)
		}
	}
	if got := readTicket(p + ".none"); got.Title != "" || got.Criteria == nil {
		t.Errorf("no file: %#v", got)
	}
}

func TestLogRound(t *testing.T) {
	s := newServer(t)
	const dir = "changes/delete-a-note/"
	write(t, s, dir+"logs/apply--dwizard-mock-r1.log", "first")
	write(t, s, dir+"logs/apply--dwizard-mock-r2.log", "second")
	for query, want := range map[string]string{"": "second", "?round=1": "first", "?round=2": "second"} {
		if w := do(t, s, "GET", "/api/changes/delete-a-note/log/apply"+query, nil); w.Body.String() != want {
			t.Errorf("log%s: %d %q", query, w.Code, w.Body)
		}
	}
	for _, q := range []string{"0", "3", "-1", "x", ""} {
		if w := do(t, s, "GET", "/api/changes/delete-a-note/log/apply?round="+q, nil); w.Code != 400 {
			t.Errorf("round %q: got %d, want 400", q, w.Code)
		}
	}
	for _, p := range []string{"nope", "apply?repo=other", "..%2F..%2Fstate"} {
		if w := do(t, s, "GET", "/api/changes/delete-a-note/log/"+p, nil); w.Code != 404 {
			t.Errorf("%s: got %d, want 404", p, w.Code)
		}
	}
	// a step that left the pipeline, but the change ran it
	write(t, s, dir+"state.json", `{"change":"delete-a-note","repos":["dwizard-mock"],"status":"done","runs":{"build--dwizard-mock":1}}`)
	write(t, s, dir+"logs/build--dwizard-mock-r1.log", "old")
	if w := do(t, s, "GET", "/api/changes/delete-a-note/log/build?round=1", nil); w.Body.String() != "old" {
		t.Errorf("old step: %d %q", w.Code, w.Body)
	}
}

func TestCosts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DWIZARD_HOME", home)
	s := newServer(t)
	get := func() (got map[string][]costRow) {
		w := do(t, s, "GET", "/api/costs", nil)
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v %s", err, w.Body)
		}
		return
	}
	if got := get(); got["today"] == nil || got["all"] == nil || len(got["all"]) != 0 {
		t.Errorf("no database: %v", got)
	}
	if _, err := os.Stat(config.StatsFile()); !os.IsNotExist(err) {
		t.Fatalf("GET made the database: %v", err)
	}

	write(t, s, "changes/c/state.json", `{"change":"c","status":"done","repos":["a"]}`)
	write(t, s, "changes/c/events.jsonl", events("start apply a 1", "result apply a 1 pass: ok", "back_to apply - 1", "start apply a 2", "result apply a 2 pass: ok"))
	first := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	for i, r := range []stats.Row{
		{Change: "c", Step: "apply", Repo: "a", Round: 1, At: first, USD: 1},
		{Change: "c", Step: "apply", Repo: "a", Round: 2, At: time.Now(), USD: 2, Credits: 3},
		{Change: "gone", Step: "intake", Round: 1, At: first, USD: 4},
		{Change: "c", Step: "apply", Repo: "a", Round: 1, At: first, USD: 100, Project: "other"},
	} {
		if r.Project == "" {
			r.Project = stats.Project(s.F.Dir)
		}
		r.Log = fmt.Sprint(i)
		if err := stats.Add(config.StatsFile(), r); err != nil {
			t.Fatal(err)
		}
	}
	got := get()
	if want := "[{apply 3 3 2 3} {intake 4 0 0 0}]"; fmt.Sprint(got["all"]) != want {
		t.Errorf("all: %v", got["all"])
	}
	if want := "[{apply 2 3 2 3}]"; fmt.Sprint(got["today"]) != want {
		t.Errorf("today: %v", got["today"])
	}
	d, err := s.load("c")
	if err != nil {
		t.Fatal(err)
	}
	price("c", d.Events, d.Runs, s.statsRows())
	if d.Runs[0].CostUSD != 1 || d.Runs[1].CostUSD != 2 || d.Runs[1].Credits != 3 {
		t.Errorf("run cost: %+v", d.Runs)
	}
}
