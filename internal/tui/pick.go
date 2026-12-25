package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Choice is one store in the start picker.
type Choice struct{ Name, Path, Note string }

type picker struct {
	cs     []Choice
	pick   int
	chosen string
	msg    string
	w, h   int
}

// PickStore asks which store (project) the board opens. def is the highlighted choice.
func PickStore(cs []Choice, def int) (string, error) {
	p := &picker{cs: cs, pick: max(0, min(def, len(cs)-1)), w: 100, h: 30}
	if _, err := tea.NewProgram(p, tea.WithAltScreen()).Run(); err != nil {
		return "", err
	}
	if p.chosen == "" {
		return "", errors.New("no store chosen")
	}
	return p.chosen, nil
}

func (p *picker) Init() tea.Cmd { return nil }

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.w, p.h = msg.Width, msg.Height
	case tea.KeyMsg:
		p.msg = ""
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return p, tea.Quit
		case "up", "k":
			p.pick = max(p.pick-1, 0)
		case "down", "j":
			p.pick = min(p.pick+1, len(p.cs)-1)
		case "enter":
			if _, err := os.Stat(p.cs[p.pick].Path); err != nil {
				p.msg = "this store folder does not exist"
				return p, nil
			}
			p.chosen = p.cs[p.pick].Path
			return p, tea.Quit
		}
	}
	return p, nil
}

func (p *picker) View() string {
	lines := []string{"", bold("  ai-factorio · choose a store"), fg(cDim, "  A store is one project: its repos, tickets and changes."), ""}
	for i, c := range p.cs {
		note := c.Note
		if _, err := os.Stat(c.Path); err != nil {
			note = "missing"
		}
		row := fmt.Sprintf("  %-18s %s", c.Name, c.Path)
		if note != "" {
			row += fg(cDim, "  "+note)
		}
		if i == p.pick {
			row = lipgloss.NewStyle().Reverse(true).Render(fit(row, max(p.w-2, 20)))
		}
		lines = append(lines, row)
	}
	lines = append(lines, "")
	if p.msg != "" {
		lines = append(lines, fg(cOrange, "  ! "+p.msg))
	}
	lines = append(lines, fg(cDim, "  ↑↓ move   enter open   q quit"))
	return strings.Join(lines, "\n")
}
