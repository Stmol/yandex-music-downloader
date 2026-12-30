package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type collectionModel struct {
	uid       int
	cursor    int // Zero is Liked Tracks. Section headings are never selectable.
	playlists []collectionPlaylist
}

type collectionPlaylist struct {
	title string
	count *int
}

func (m SourceModel) updateCollection(msg tea.Msg) (SourceModel, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	c := &m.collection
	if c.uid == 0 {
		if key.String() == "enter" {
			return m.switchTab()
		}
		return m, nil
	}
	switch key.String() {
	case "down", "j":
		c.cursor = min(len(c.playlists), c.cursor+1)
	case "up", "k":
		c.cursor = max(0, c.cursor-1)
	}
	return m, nil
}

func (m SourceModel) renderCollection() string {
	c := m.collection
	if c.uid == 0 {
		return m.theme.primary.Render(ansi.Wrap("Sign in to browse your collection.", m.width, "")) + "\n" +
			m.theme.muted.Render(ansi.Wrap("You can still paste a link.", m.width, "")) + "\n\n" +
			m.tabHints(m.theme.key.Render("Enter")+"  "+m.theme.active.Render("[ Paste URL ]"))
	}
	heading := func(title string) string {
		return m.theme.divider.Render("── ") + m.theme.key.Render(title) + m.theme.divider.Render(" "+strings.Repeat("─", max(0, m.width-4-len(title))))
	}
	lines := []string{heading("FAVORITES"), m.collectionRow(0, "♥", "Liked Tracks", nil), "", heading("MY PLAYLISTS")}
	for i, p := range c.playlists {
		lines = append(lines, m.collectionRow(i+1, "♪", p.title, p.count))
	}
	if len(c.playlists) == 0 {
		lines = append(lines, m.theme.muted.Render("    —"))
	}
	lines = append(lines, m.theme.divider.Render(strings.Repeat("─", m.width)), m.tabHints(m.theme.key.Render("↑ ↓")+"  Move"))
	return strings.Join(lines, "\n")
}

func (m SourceModel) collectionRow(index int, icon, title string, count *int) string {
	pointer, style := "  ", m.theme.primary
	if index == m.collection.cursor {
		pointer, style = "> ", m.theme.focusedControl
	}
	suffix := "—"
	if count != nil {
		suffix = fmt.Sprintf("%d tracks", *count)
		if *count == 1 {
			suffix = "1 track"
		}
	}
	prefix := pointer + icon + "  "
	width := m.width - lipgloss.Width(prefix) - lipgloss.Width(suffix)
	title = ansi.Truncate(title, width-1, "…")
	return style.Render(prefix + title + strings.Repeat(" ", max(0, width-lipgloss.Width(title))) + suffix)
}
