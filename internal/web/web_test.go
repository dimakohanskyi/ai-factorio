package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-factorio/internal/config"
)

const pipelineYAML = `version: 1
steps:
  - { id: intake, per: change, kind: agent, skill: intake, agent: copilot, sandbox: thinker, gate: approve,
      done: { result: true }, verdict: { pass: next, unclear: halt } }
  - { id: apply, per: repo, kind: agent, skill: apply, agent: copilot, sandbox: builder, done: { result: true } }
  - { id: merge, per: repo, kind: human, gate: human }
`

// fixture: files as the runner writes them (CONTRACTS section 4), in the style of the TUI tests.
var fixture = map[string]string{
	"factory.yaml":   "version: 1\nskillsets: s\nskillset: x\nrepos: { dwizard-mock: { path: ../m, github: o/dwizard-mock } }\n",
	"tickets/T-1.md": "Id: T-1\n", "tickets/T-2.md": "Id: T-2\n",
	"changes/delete-a-note/state.json": `{"change":"delete-a-note","ticket":"T-1","repos":["dwizard-mock"],"status":"waiting",
		"waiting":"escalate","reason":"apply failed","cursor":1,"runs":{"intake":1,"apply--dwizard-mock":2},
		"cost_usd":0.4,"credits":2.5,"updated":"2026-12-17T10:00:00Z"}`,
	"changes/delete-a-note/results/intake-r1.json":              `{"step":"intake","round":1,"verdict":"pass","summary":"ok"}`,
	"changes/delete-a-note/results/apply--dwizard-mock-r2.json": `{"step":"apply","repo":"dwizard-mock","round":2,"verdict":"fail","summary":"tests fail"}`,
	"changes/delete-a-note/intake.md":                           "# Intake\n",
	"changes/delete-a-note/events.jsonl":                        `{"ts":"2026-12-17T09:00:00Z","step":"","repo":"","round":0,"event":"start","detail":"ticket T-1"}` + "\n",
	"changes/no-state/intake.md":                                "not started\n",
}

func newServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	for name, body := range fixture {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "pipeline.yaml"), []byte(pipelineYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := config.LoadFactory(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := config.LoadPipeline(filepath.Join(dir, "pipeline.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return &Server{F: f, P: p, CLI: []string{"/bin/false"}, Token: "secret"}
}

func do(t *testing.T, s *Server, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	req.Host = "127.0.0.1:7070"
	if _, ok := hdr["Cookie"]; !ok { // logged in, if the test does not say otherwise
		req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.cookieValue()})
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		}
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestGuard(t *testing.T) {
	s := newServer(t)
	for _, c := range []struct {
		name string
		hdr  map[string]string
	}{
		{"no token", nil},
		{"wrong token", map[string]string{"X-Factory-Token": "nope"}},
		{"other origin", map[string]string{"X-Factory-Token": "secret", "Origin": "http://evil.example"}},
	} {
		if w := do(t, s, "POST", "/api/changes/delete-a-note/stop", c.hdr); w.Code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", c.name, w.Code)
		}
	}
	if w := do(t, s, "GET", "/api/changes", map[string]string{"Host": "evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("foreign Host: got %d, want 403", w.Code)
	}
	// with the token the action passes the guard; an unknown verb is then a 400, not a spawn
	if w := do(t, s, "POST", "/api/changes/delete-a-note/explode", map[string]string{"X-Factory-Token": "secret"}); w.Code != http.StatusBadRequest {
		t.Errorf("unknown verb: got %d, want 400", w.Code)
	}
}

func TestChanges(t *testing.T) {
	s := newServer(t)
	w := do(t, s, "GET", "/api/changes", nil)
	var got []summary
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 1 {
		t.Fatalf("changes: %v %s", err, w.Body)
	}
	c := got[0]
	if c.Change != "delete-a-note" || c.Waiting != "escalate" || c.Step != "apply" || strings.Join(c.Marks, " ") != "pass fail pending" {
		t.Errorf("summary: %+v", c)
	}
	if w := do(t, s, "GET", "/api/store", nil); w.Body.String() != `{"name":"`+filepath.Base(s.F.Dir)+`"}`+"\n" {
		t.Errorf("store: only the folder name, got %q", w.Body)
	}
	if w := do(t, s, "GET", "/api/changes/delete-a-note/docs/..%2Fstate.json", nil); w.Code != http.StatusNotFound {
		t.Errorf("path traversal: got %d, want 404", w.Code)
	}
	if w := do(t, s, "GET", "/api/changes/delete-a-note/docs/intake.md", nil); w.Body.String() != "# Intake\n" {
		t.Errorf("doc: %d %q", w.Code, w.Body)
	}
}

func TestInboxAPI(t *testing.T) {
	s := newServer(t)
	p := filepath.Join(s.F.Dir, "changes", "delete-a-note", "inbox.json")
	if err := os.WriteFile(p, []byte(`{"items":[{"id":"ic1","kind":"comment","body":"why?","status":"open"},{"id":"ic2","status":"ignored"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	w := do(t, s, "GET", "/api/changes/delete-a-note", nil)
	var d struct {
		Inbox int
		Items []struct{ ID string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || d.Inbox != 1 || len(d.Items) != 1 || d.Items[0].ID != "ic1" {
		t.Fatalf("detail: %v %+v", err, d)
	}
	token := map[string]string{"X-Factory-Token": "secret"}
	// no items in the body: refused before a process starts
	for _, verb := range []string{"fix", "reply", "ignore"} {
		if w := do(t, s, "POST", "/api/changes/delete-a-note/"+verb, token); w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", verb, w.Code)
		}
	}
}
