package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-factorio/internal/config"
)

var stageFixture = map[string]string{
	"stage.json": `{"items":[
{"id":"tags","change":"tags","ticket":"T-2","title":"Filter notes by tag","prs":{"dwizard-mock":7,"dwizard-mock-client":3},"status":"open","added":"2026-12-17T08:00:00Z"},
{"id":"dwizard-mock-8","title":"Faster list query","author":"ann","prs":{"dwizard-mock":8},"status":"open","added":"2026-12-17T08:10:00Z","check":{"state":"unreleased","text":"dwizard-mock#8 is merged, but no release contains it yet. Latest: v0.2.0","at":"2026-12-17T11:00:00Z"}},
{"id":"version","change":"version","ticket":"T-3","title":"Add GET /version","prs":{"dwizard-mock":1},"status":"open","added":"2026-12-17T08:20:00Z","fix":"T-9","check":{"state":"on-stage","text":"dwizard-mock#1 is on stage (mock v0.2.0)","at":"2026-12-17T11:00:00Z"}},
{"id":"dwizard-mock-9","title":"Count archived notes","prs":{"dwizard-mock":9},"status":"open","added":"2026-12-17T08:30:00Z"},
{"id":"dwizard-mock-10","title":"Sort notes by date","prs":{"dwizard-mock":10},"status":"open","added":"2026-12-17T08:40:00Z"},
{"id":"dwizard-mock-11","title":"Skipped","prs":{"dwizard-mock":11},"status":"skipped","added":"2026-12-17T08:50:00Z"}]}`,
	"changes/version/reviews/qa--dwizard-mock.md": "| Check | Command | Result | Evidence |\n|---|---|---|---|\n| Starts | make run | PASS | ok |\n| Version of a released image | curl /version | NOT VERIFIED | no image |\n",

	"changes/stage-version/state.json":                       `{"change":"stage-version","repos":["dwizard-mock"],"status":"done","size":"stage","cursor":1,"runs":{"stage-qa":1},"updated":"2026-12-17T11:30:00Z"}`,
	"changes/stage-version/results/stage-qa-r1.json":         `{"step":"stage-qa","round":1,"verdict":"changes","summary":"/version returns \"dev\" on stage","feedback":"FAIL: want v0.2.0"}`,
	"changes/stage-version/logs/stage-qa-r1.log":             copilotLog,
	"changes/stage-version/reviews/stage-qa.md":              "STATUS: broken\n\nCHECKS\n| Check | Result | Expected | On stage | Source of the expected value |\n|---|---|---|---|---|\n| /version is the released version | FAIL | v0.2.0 | dev | release tag |\n| /health still works | PASS | 200 | 200 | docs |\n",
	"changes/stage-dwizard-mock-9/state.json":                `{"change":"stage-dwizard-mock-9","repos":["dwizard-mock"],"status":"waiting","waiting":"halt","size":"stage","runs":{"stage-qa":1},"updated":"2026-12-17T11:40:00Z"}`,
	"changes/stage-dwizard-mock-9/results/stage-qa-r1.json":  `{"step":"stage-qa","round":1,"verdict":"unclear","summary":"The intent is not known","feedback":"Must archived notes count in the total?"}`,
	"changes/stage-dwizard-mock-10/state.json":               `{"change":"stage-dwizard-mock-10","repos":["dwizard-mock"],"status":"done","size":"stage","cursor":1,"runs":{"stage-qa":1},"updated":"2026-12-17T11:50:00Z"}`,
	"changes/stage-dwizard-mock-10/results/stage-qa-r1.json": `{"step":"stage-qa","round":1,"verdict":"pass","summary":"Notes come newest first"}`,
}

func stageRig(t *testing.T) *model {
	t.Helper()
	m := rig(t)
	for name, body := range stageFixture {
		p := filepath.Join(m.f.Dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := config.LoadPipeline("../../pipeline.yaml") // the one with the stage step
	if err != nil {
		t.Fatal(err)
	}
	m.p, m.cli = p, []string{"factory"}
	m.reload()
	m.w, m.h = 120, 34
	m.press("3")
	return m
}

func (m *model) press(keys ...string) {
	for _, s := range keys {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		switch s {
		case " ":
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(s)}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		case "enter":
			k = tea.KeyMsg{Type: tea.KeyEnter}
		}
		m.Update(k) // the commands are not run
	}
}

func TestStageGolden(t *testing.T) {
	m := stageRig(t)
	if len(m.changes) != 3 {
		t.Errorf("%d changes on the board: stage runs must not be there", len(m.changes))
	}
	for _, sz := range [][2]int{{90, 30}, {120, 34}} {
		m.w, m.h = sz[0], sz[1]
		for i, l := range strings.Split(m.View(), "\n") {
			if lipgloss.Width(l) != m.w {
				t.Errorf("%dx%d line %d is %d wide", m.w, m.h, i, lipgloss.Width(l))
			}
		}
	}
	m.press("j") // the broken one
	golden(t, "stage.golden", m.View())
	m.w, m.h = 60, 12
	_ = m.View() // must not panic
}

func TestStageKeys(t *testing.T) {
	m := stageRig(t)
	m.press("j") // after the newer one that can't tell
	m.press("f") // the ticket dialog on the drafted fix
	if m.modal == nil || m.modal.kind != "start" || m.modal.list[m.modal.pick] != "T-9" {
		t.Fatalf("f: %+v", m.modal)
	}
	m.press("esc", "l")
	if m.lv == nil {
		t.Fatal("l opens the agent log")
	}
	m.press("esc", "k", "A")
	if m.modal == nil || m.modal.kind != "stageanswer" || m.modal.step != "dwizard-mock-9" ||
		!strings.Contains(m.View(), "Must archived notes count") {
		t.Fatalf("A: %+v", m.modal)
	}
	m.press("esc", "j", "j", " ", "j", " ") // the two TO CHECK items
	if v := m.View(); !strings.Contains(v, "run 2 picked") || strings.Count(v, "[x]") != 2 {
		t.Fatalf("picks:\n%s", v)
	}
	m.press("enter")
	if len(m.stage.sent) != 2 || len(m.stage.picked) != 0 || !strings.Contains(m.View(), "reading the version on stage") {
		t.Fatalf("enter: sent %v picked %v", m.stage.sent, m.stage.picked)
	}
	m.press("s") // it runs: nothing to skip
	if m.ask != "" {
		t.Error("s asks to skip an item that runs")
	}
	m.Update(stageMsg{[]string{"tags", "dwizard-mock-8"}, done{"stage run: 2 started", false}})
	if len(m.stage.sent) != 0 {
		t.Errorf("still sent: %v", m.stage.sent)
	}
	m.press("s")
	if m.ask != "stageskip" || !strings.Contains(m.View(), "out of the list") {
		t.Errorf("s: ask %q", m.ask)
	}
	m.press("n", "+")
	if m.modal == nil || m.modal.kind != "stageadd" {
		t.Errorf("+: %+v", m.modal)
	}
}

func TestStageEmpty(t *testing.T) {
	m := rig(t)
	m.w, m.h = 100, 30
	m.press("3", " ", "enter", "s", "f", "A", "x", "o", "l", "tab", "up", "down")
	if v := m.View(); m.screen != stageScreen || !strings.Contains(v, "no stage: settings") {
		t.Errorf("empty:\n%s", v)
	}
}
