package stats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A resumed session reports its total: the second run costs the difference. A second import adds nothing.
func TestImport(t *testing.T) {
	store := filepath.Join(t.TempDir(), "demo-store")
	logs := filepath.Join(store, "changes", "c", "logs")
	os.MkdirAll(logs, 0o755)
	run := func(at, nano string) string {
		return `{"type":"assistant.message","data":{"model":"m","outputTokens":7}}
{"type":"session.usage_checkpoint","data":{"totalNanoAiu":` + nano + `}}
{"type":"result","timestamp":"2026-12-01T10:` + at + `:00Z","sessionId":"s"}
`
	}
	os.WriteFile(filepath.Join(logs, "consult-1.log"), []byte(run("00", "12000000000")), 0o644)
	os.WriteFile(filepath.Join(logs, "consult-2.log"), []byte(run("05", "25000000000")), 0o644)
	os.WriteFile(filepath.Join(logs, "ci--r-r1.log"), []byte("ok\n"), 0o644)

	db := filepath.Join(t.TempDir(), "stats.db")
	for i, want := range []int{2, 0} {
		if n, err := Import(db, store); err != nil || n != want {
			t.Fatalf("import %d: %d new, %v; want %d", i, n, err, want)
		}
	}
	rows, err := Load(db)
	if err != nil || len(rows) != 2 || rows[0].Credits != 12 || rows[1].Credits != 13 || rows[0].Project != "demo" || rows[0].Output != 7 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
}

func TestReportFirstTry(t *testing.T) {
	rows := []Row{
		{Change: "a", Step: "apply", Round: 1, Model: "m", Verdict: "pass"},
		{Change: "a", Step: "apply", Round: 2, Model: "m", Verdict: "pass"}, // sent back: not a first try
		{Change: "b", Step: "apply", Round: 1, Model: "m", Verdict: "pass"},
	}
	if line := Report(rows)[1].Rows[0]; !strings.Contains(line, "1/2") || !strings.HasSuffix(line, "1.5") {
		t.Errorf("apply: %q", line)
	}
}
