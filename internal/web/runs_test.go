package web

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"dwizard-factory/internal/config"
	"dwizard-factory/internal/stats"
)

func TestRuns(t *testing.T) {
	t.Setenv("DWIZARD_HOME", t.TempDir())
	s := newServer(t)
	w := do(t, s, "GET", "/api/runs", nil)
	want := `{"project":"` + stats.Project(s.F.Dir) + `","runs":[]}` + "\n"
	if w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatalf("no database: %d %q", w.Code, w.Body)
	}
	if _, err := os.Stat(config.StatsFile()); !os.IsNotExist(err) {
		t.Fatalf("reading created the database: %v", err)
	}
	old := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i, p := range []string{"one", "two"} {
		r := stats.Row{At: old.Add(time.Duration(i) * time.Hour), Project: p, Step: "apply", Log: "/secret/" + p + ".log", Offset: 7}
		if err := stats.Add(config.StatsFile(), r); err != nil {
			t.Fatal(err)
		}
	}
	w = do(t, s, "GET", "/api/runs", nil)
	var got struct{ Runs []map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Runs) != 2 {
		t.Fatalf("runs: %v %s", err, w.Body)
	}
	if got.Runs[0]["project"] != "two" || got.Runs[1]["project"] != "one" {
		t.Errorf("want all projects, newest first: %s", w.Body)
	}
	fields := strings.Fields("agent at cache_read cache_write change credits exit input mode model output project repo round seconds step usd verdict")
	if k := slices.Sorted(maps.Keys(got.Runs[0])); !slices.Equal(k, fields) {
		t.Errorf("fields: %v", k)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Errorf("a log path is in the reply: %s", w.Body)
	}
	if err := os.WriteFile(config.StatsFile(), []byte("not a database, long enough to be read as one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := do(t, s, "GET", "/api/runs", nil); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "stats.db") {
		t.Errorf("read error: %d %q", w.Code, w.Body)
	}
}
