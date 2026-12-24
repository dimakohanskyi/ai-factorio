package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestMarkdownFollowsTheme(t *testing.T) {
	was := lipgloss.HasDarkBackground()
	defer lipgloss.SetHasDarkBackground(was)
	render := func(dark bool) string {
		lipgloss.SetHasDarkBackground(dark)
		return strings.Join(mdLines("plain `code`", 40), "\n")
	}
	if render(true) == render(false) {
		t.Fatal("markdown renders the same on light and dark terminals")
	}
}
