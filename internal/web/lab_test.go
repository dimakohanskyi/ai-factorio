package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLab(t *testing.T) {
	s := newServer(t)
	type answer struct {
		Busy    bool
		Skills  []string
		Reports []labReport
	}
	get := func() (a answer) {
		t.Helper()
		w := do(t, s, "GET", "/api/lab", nil)
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != 200 || a.Skills == nil || a.Reports == nil {
			t.Fatalf("lab: %d %v %s", w.Code, err, w.Body)
		}
		return a
	}
	if a := get(); a.Busy || len(a.Skills)+len(a.Reports) != 0 {
		t.Errorf("no lab: %+v", a)
	}

	s.Lab = t.TempDir()
	put := func(name, body string) {
		t.Helper()
		p := filepath.Join(s.Lab, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(to, name string) {
		t.Helper()
		if err := os.Symlink(to, filepath.Join(s.Lab, name)); err != nil {
			t.Fatal(err)
		}
	}
	const secret = "s3cret"
	put(".github/skills/scan/SKILL.md", "")
	put(".agents/skills/scan/SKILL.md", "")
	put(".agents/skills/audit/SKILL.md", "")
	put(".agents/skills/not-a-skill/README.md", "")
	put("reports/scan/app-2026-12-20.md", "old")
	put("reports/audit/app-2026-12-22.md", "new")
	put(".local/connections.json", secret)
	put(".local/notes/pass.md", secret)
	put("secret.md", secret)
	put("reports/top.md", secret)
	put("reports/scan/data.json", secret)
	put("reports/scan/.hidden.md", secret)
	put("reports/.local/pass.md", secret)
	link("../../.local/connections.json", "reports/scan/link.md")
	link("../.local/notes", "reports/linked")
	link("../scan/data.json", "reports/scan/inside.md")

	a := get()
	if got := strings.Join(a.Skills, " "); got != "audit scan" {
		t.Errorf("skills: %q", got)
	}
	if len(a.Reports) != 2 || a.Reports[0].File != "audit/app-2026-12-22.md" || a.Reports[0].Skill != "audit" || a.Reports[0].Date != "2026-12-22" || a.Reports[1].File != "scan/app-2026-12-20.md" {
		t.Errorf("reports: %+v", a.Reports)
	}
	if w := do(t, s, "GET", "/api/lab/reports/scan/app-2026-12-20.md", nil); w.Code != 200 || w.Body.String() != "old" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("report: %d %q", w.Code, w.Body)
	}
	for _, p := range []string{
		"", "scan", "top.md", "scan/data.json", "scan/.hidden.md", ".local/pass.md", "scan/link.md", "scan/inside.md", "linked/pass.md",
		"..%2Fsecret.md", "..%2F.local%2Fconnections.json", "..%2F.local%2Fnotes%2Fpass.md", "scan%2F..%2F..%2Fsecret.md",
		"%2F" + strings.ReplaceAll(strings.TrimPrefix(filepath.Join(s.Lab, "secret.md"), "/"), "/", "%2F"),
	} {
		if w := do(t, s, "GET", "/api/lab/reports/"+p, nil); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), secret) {
			t.Errorf("%q: got %d, want 404", p, w.Code)
		}
	}

	// reports/ itself is a link to the passwords
	if err := os.Rename(filepath.Join(s.Lab, "reports"), filepath.Join(s.Lab, "old")); err != nil {
		t.Fatal(err)
	}
	link(".local", "reports")
	if a := get(); len(a.Reports) != 0 {
		t.Errorf("linked reports/: %+v", a.Reports)
	}
	if w := do(t, s, "GET", "/api/lab/reports/notes/pass.md", nil); w.Code != http.StatusNotFound {
		t.Errorf("linked reports/: got %d, want 404", w.Code)
	}

	if err := os.WriteFile(filepath.Join(s.F.Dir, "lab.lock"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a := get(); !a.Busy {
		t.Error("a live lab session: busy is false")
	}
}
