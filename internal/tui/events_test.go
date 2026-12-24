package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestEventDoc(t *testing.T) {
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	got := strings.Join(eventDoc(t.TempDir(), []event{
		{TS: at, Event: "approve", Detail: "intake passed. Run `factory approve x` to continue."},
		{TS: at, Event: "approve"},
		{TS: at, Step: "qa", Round: 1, Event: "start"},
		{TS: at.Add(90 * time.Second), Step: "qa", Round: 1, Event: "result", Detail: "changes: changes: 2 findings"},
	}, false, false), "\n")
	for _, w := range []string{"✋ waiting for your approval", "● you approved", "▸ qa r1 started", "✗ qa r1 changes · 2 findings · 1m 30s"} {
		if !strings.Contains(got, w) {
			t.Errorf("want %q in\n%s", w, got)
		}
	}
}

func TestAgentDoc(t *testing.T) {
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(t.TempDir(), "a.log")
	log := `{"type":"tool.execution_start","timestamp":"2026-12-18T12:00:00Z","data":{"toolCallId":"1","toolName":"apply_patch","arguments":"*** Begin Patch\n*** Update File: /a/b/c.go\n"}}
{"type":"tool.execution_start","timestamp":"2026-12-18T12:00:00Z","data":{"toolCallId":"2","toolName":"view","arguments":{"path":"/x"}}}
{"type":"tool.execution_complete","timestamp":"2026-12-18T12:00:05Z","data":{"toolCallId":"1","success":true,"result":{"content":"l1\nl2\nl3\nl4\nl5"}}}
{"type":"tool.execution_complete","timestamp":"2026-12-18T12:00:01Z","data":{"toolCallId":"2","success":false,"error":{"message":"Path does not exist"}}}
`
	write(p, log)
	got := strings.Join(agentDoc(p, 1<<20, true, false), "\n")
	// each output stays under its own call, though the calls ran at once
	i, j, k := strings.Index(got, "▸ apply_patch .../b/c.go  5s"), strings.Index(got, "… 2 more lines"), strings.Index(got, "✗ view /x  1s")
	if i < 0 || j < i || k < j || !strings.Contains(got[k:], "! Path does not exist") {
		t.Errorf("order or content:\n%s", got)
	}
	// a read that starts inside a line drops the rest of that line
	line, _ := json.Marshal(map[string]any{"type": "x", "pad": strings.Repeat("a", 100)})
	write(p, string(line)+"\nplain\n")
	if got := agentDoc(p, 20, false, false); len(got) != 1 || got[0] != "plain" {
		t.Errorf("partial line: %q", got)
	}
}

func TestEventScreen(t *testing.T) {
	m := rig(t)
	m.View()
	m.pane = 1
	m.key("enter")
	if m.lv == nil || !strings.Contains(m.View(), "EVENTS") {
		t.Fatal("enter on the events tab must open all events")
	}
	n := len(m.lv.lines)
	for _, k := range []string{"o", "w"} {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m.View()
	}
	if n == 0 || !strings.HasPrefix(m.lv.lines[0], "{") {
		t.Errorf("w shows the file as it is: %d lines before, now %q", n, m.lv.lines)
	}
}

// A change that waits for a QA slot says so, until its step starts.
func TestQueueLabel(t *testing.T) {
	q := event{Step: "qa", Repo: "svc", Event: "queue", Detail: "waiting for a QA slot, 2 in use"}
	c := &change{events: []event{{Step: "ci", Round: 1, Event: "start"}, q}}
	if got := runningAt(c); got != "qa · waiting for a slot" {
		t.Errorf("waiting: %q", got)
	}
	if mark, text := eventRow(q); mark != "…" || text != "qa--svc  waiting for a QA slot, 2 in use" {
		t.Errorf("row: %q %q", mark, text)
	}
	c.events = append(c.events, event{Step: "qa", Round: 1, Event: "start"})
	if got := runningAt(c); got != "qa · round 1" {
		t.Errorf("started: %q", got)
	}
}
