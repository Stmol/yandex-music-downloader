package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type collectionModel struct {
	uid        int
	cursor     int                  // Zero is Liked Tracks. Section headings are never selectable.
	playlists  []collectionPlaylist // Immutable for the session. Nil until the first successful read.
	listRead   *playlistListRead
	listFailed bool
	notice     string
}

type collectionPlaylist struct {
	ref   *source.Ref
	title string
	count *int
}

type playlistListRead struct {
	uid    int
	cancel context.CancelFunc
}

type playlistListMsg struct {
	read *playlistListRead
	rows []collectionPlaylist
	err  error
}

func (m *SourceModel) loadPlaylists() tea.Cmd {
	c := &m.collection
	if c.uid <= 0 || c.playlists != nil || c.listRead != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	read := &playlistListRead{uid: c.uid, cancel: cancel}
	c.listRead, c.listFailed = read, false
	client := m.client
	return func() tea.Msg {
		defer cancel()
		list, err := client.WithContext(ctx).UserPlaylists(read.uid)
		if err != nil {
			return playlistListMsg{read: read, err: err}
		}
		return playlistListMsg{read: read, rows: playlistRows(read.uid, list)}
	}
}

func (c *collectionModel) cancelList() {
	if c.listRead != nil {
		c.listRead.cancel()
		c.listRead = nil
	}
}

func playlistRows(uid int, list []model.PlaylistSummary) []collectionPlaylist {
	account := strconv.Itoa(uid)
	rows := make([]collectionPlaylist, 0, len(list))
	for _, p := range list {
		if p.IsSystem || p.IsFavorites || p.GeneratedPlaylistType != "" ||
			p.Type == "missedLikes" || p.Type == "recentTracks" ||
			(p.UID != "" && p.UID.String() != account) || (p.Owner.UID != "" && p.Owner.UID.String() != account) {
			continue
		}
		title := strings.Join(strings.Fields(utils.SanitizeTerminalText(ansi.Strip(p.Title))), " ")
		if title == "" {
			title = "Untitled"
		}
		row := collectionPlaylist{title: title, count: p.TrackCount}
		// Never infer a missing owner from the signed-in user or a title.
		if p.UUID != "" {
			row.ref, _ = source.PlaylistUUIDRef(p.UUID.String())
		} else if p.Owner.UID != "" || p.UID != "" {
			kind := p.Kind.String()
			if id, err := strconv.ParseUint(kind, 10, 64); err == nil && id > 0 && strconv.FormatUint(id, 10) == kind {
				row.ref = &source.Ref{Kind: source.KindLegacyPlaylist, Username: account, PlaylistID: kind}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (m SourceModel) updateCollection(msg tea.Msg) (SourceModel, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	c := &m.collection
	if c.uid <= 0 {
		if key.String() == "enter" {
			return m.switchTab()
		}
		return m, nil
	}
	switch key.String() {
	case "esc":
		c.cancelList()
	case "r":
		cmd := m.loadPlaylists()
		return m, cmd
	case "down", "j":
		c.notice = ""
		c.cursor = min(len(c.playlists), c.cursor+1)
	case "up", "k":
		c.notice = ""
		c.cursor = max(0, c.cursor-1)
	case "enter":
		if c.cursor > 0 {
			ref := c.playlists[c.cursor-1].ref
			if ref == nil {
				c.notice = "Playlist unavailable"
				return m, nil
			}
			c.notice = ""
			cmd := m.openRef(ref)
			return m, cmd
		}
	}
	return m, nil
}

func (m SourceModel) renderCollection() string {
	c := m.collection
	if c.uid <= 0 {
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
	switch {
	case c.listRead != nil:
		lines = append(lines, m.theme.muted.Render("    Loading..."))
	case c.listFailed:
		lines = append(lines, m.theme.failure.Render("Failed to load · r"))
	case c.playlists == nil:
		lines = append(lines, m.theme.muted.Render("r  Load playlists"))
	case len(c.playlists) == 0:
		lines = append(lines, m.theme.muted.Render("    No playlists yet"))
	}
	keys := m.theme.key.Render("↑ ↓") + "  Move  " + m.theme.key.Render("Enter") + " Open"
	if m.opening != nil || c.listRead != nil {
		keys = m.theme.key.Render("Esc") + "  Cancel"
	}
	if m.opening != nil {
		lines = append(lines, m.spinner.View()+" Loading...")
	} else if c.notice != "" {
		lines = append(lines, m.theme.failure.Render(ansi.Truncate(c.notice, m.width, "…")))
	}
	lines = append(lines, m.theme.divider.Render(strings.Repeat("─", m.width)), m.tabHints(keys))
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
