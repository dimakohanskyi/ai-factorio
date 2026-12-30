package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestInbox(t *testing.T) {
	m := rig(t)
	m.w, m.h = 120, 34
	c := m.curChange()
	body := `{"items":[{"id":"rc1","repo":"dwizard-mock","kind":"line","author":"ann","path":"api/ping.go","line":14,"body":"What if the DB is down?","status":"open","suggest":"fix","why":"no DB check"},` +
		`{"id":"ic4","repo":"dwizard-mock","kind":"comment","author":"bo","body":"Why not /health?","status":"open","draft":"It needs auth."}]}`
	if err := os.WriteFile(filepath.Join(m.dir(c), "inbox.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reload()
	key := func(s string) {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		switch s {
		case " ":
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(s)}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		}
		m.Update(k)
	}
	if v := m.View(); !strings.Contains(v, "2 new on the PR") {
		t.Fatalf("the board does not show the items:\n%s", v)
	}
	key("i")
	v := m.View()
	t.Log("\n" + v)
	for _, s := range []string{"PR inbox", "@ann · api/ping.go:14", "→ fix", "no DB check"} {
		if !strings.Contains(v, s) {
			t.Errorf("the inbox lacks %q", s)
		}
	}
	key("j")
	key("p")
	if m.modal == nil || m.modal.kind != "reply" || m.modal.text != "It needs auth." {
		t.Fatalf("p opens the draft, got %+v", m.modal)
	}
	key("esc")
	key("i")
	key(" ")
	key("j")
	key(" ")
	key("f")
	if m.modal == nil || m.modal.kind != "fix" || strings.Join(m.modal.ids, ",") != "rc1,ic4" {
		t.Fatalf("f takes the chosen items, got %+v", m.modal)
	}
}
