package tui

import (
	"dwizard-factory/internal/config"
	"dwizard-factory/internal/stats"
)

// ── Stats screen ────────────────────────────────────────────────────────────

type statsState struct {
	tables []stats.Table
	err    error
	scroll int
}

func (m *model) loadStats() {
	rows, err := stats.Load(config.StatsFile())
	m.stats.tables, m.stats.err = nil, err
	if len(rows) > 0 {
		m.stats.tables = stats.Report(rows)
	}
}

func (m *model) statsKey(k string) bool {
	d, ok := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -10, "b": -10, "pgdown": 10, " ": 10}[k]
	if ok {
		m.stats.scroll = max(0, m.stats.scroll+d)
	}
	return ok
}

// statsView shows all stores: unlike Costs, which shows the changes of this one.
func (m *model) statsView(w, h int) []string {
	out := []string{fg(cDim, fit("All agent runs of all projects: claude in $, copilot in credits. 1st try: nothing more needed after round 1.", w))}
	switch {
	case m.stats.err != nil:
		return append(out, "", "  "+m.stats.err.Error())
	case len(m.stats.tables) == 0:
		return append(out, "", fg(cDim, "  no runs yet: `factory stats import` reads the old agent logs"))
	}
	var body []string
	for _, t := range m.stats.tables {
		body = append(body, "", bold(t.Title), fg(cDim, fit("  "+t.Head, w)))
		for _, r := range t.Rows {
			body = append(body, fit("  "+r, w))
		}
	}
	m.stats.scroll = max(0, min(m.stats.scroll, len(body)-(h-1)))
	return append(out, body[m.stats.scroll:]...)
}
