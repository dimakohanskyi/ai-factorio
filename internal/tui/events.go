package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	cj "dwizard-factory/internal/ctx"
	"dwizard-factory/internal/run"
)

// awaits: the runner waits for an approval. Old logs used "approve" for this and for your approval.
func awaits(e event) bool {
	return e.Event == "wait-approve" || e.Event == "approve" && strings.Contains(e.Detail, "Run `factory approve")
}

// verdictOf splits a result detail; agents often repeat the verdict at the start of the summary.
func verdictOf(detail string) (verdict, summary string) {
	verdict, summary, _ = strings.Cut(detail, ": ")
	return verdict, strings.TrimPrefix(summary, verdict+": ")
}

var undouble = strings.NewReplacer("changes: changes: ", "changes: ", "not-verified: not-verified: ", "not-verified: ", "pass: pass: ", "pass: ", "pass: pass, ", "pass: ")

// eventRow is the mark and the words of one event.
func eventRow(e event) (string, string) {
	n := cj.Name(e.Step, e.Repo)
	if e.Step != "" && e.Round > 0 {
		n += fmt.Sprintf(" r%d", e.Round)
	}
	named := func(s string) string { return strings.TrimSpace(n + "  " + s) }
	switch {
	case awaits(e):
		return "✋", "waiting for your approval"
	case e.Event == "start" && e.Step != "":
		return "▸", named("started")
	case e.Event == "result":
		v, s := verdictOf(e.Detail)
		mark := map[string]string{"pass": "✓", "not-verified": "?"}[v]
		if mark == "" {
			mark = "✗"
		}
		return mark, named(v + " · " + s)
	case e.Event == "queue":
		return "…", named(e.Detail)
	case e.Event == "back_to":
		return "↩", eventText(e)
	case e.Event == "escalate" || e.Event == "halt" || e.Event == "human":
		return "⚠", eventText(e)
	case e.Event == "error":
		return "✗", named("error: " + e.Detail)
	case e.Event == "approve" || e.Event == "resume" || e.Event == "accept" || e.Event == "stop":
		return "●", eventText(e)
	case e.Event == "done":
		return "✓", eventText(e)
	case e.Event == "prompt":
		return "◆", named(fmt.Sprintf("prompt sent (%d characters)", len(e.Detail)))
	}
	return "◆", strings.TrimSpace(n + "  " + e.Event + "  " + e.Detail)
}

// eventDoc is every event, oldest first, one line each with clock time and, for a result, how long
// the step took. full adds the whole detail and the feedback of a result under its line.
func eventDoc(dir string, events []event, full, all bool) []string {
	var out []string
	day := ""
	began := map[string]time.Time{}
	for _, e := range events {
		if d := e.TS.Local().Format("Mon 2 Jan"); d != day {
			day = d
			out = append(out, "── "+d+" ──")
		}
		mark, text := eventRow(e)
		key := fmt.Sprint(e.Step, "/", e.Repo, "/", e.Round)
		switch e.Event {
		case "start":
			began[key] = e.TS
		case "result":
			if t, ok := began[key]; ok {
				text += " · " + longDur(e.TS.Sub(t))
			}
		}
		out = append(out, clock(e.TS)+"  "+mark+" "+clean(undouble.Replace(text), 300))
		if !full {
			continue
		}
		// a short detail is already whole on its line
		if strings.Contains(e.Detail, "\n") || len(e.Detail) > 200 || e.Event == "prompt" {
			out = append(out, fold(e.Detail, all)...)
		}
		if e.Event == "result" && e.Step != "" {
			var r run.Result
			p := filepath.Join(dir, "results", cj.File(e.Step, e.Repo, e.Round, ".json"))
			if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &r) == nil && r.Feedback != "" {
				out = append(out, fold(r.Feedback, all)...)
			}
		}
	}
	return out
}
