package ui

import (
	"strconv"
	"strings"
	"testing"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestHelpScrollPreservesFilteredQueue(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(40)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(strconv.Itoa(i + 1))
		tracks[i].Title += strconv.Itoa(i)
	}
	m.AddTracks(tracks)
	m.Resize(64, 20)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.True(t, m.isFiltering())
	require.NotContains(t, ansi.Strip(renderActionBar(m)), "enter apply filter")
	for _, ch := range "?q" {
		m, _ = m.Update(keyText(string(ch)))
	}
	require.Equal(t, "?q", m.trackList.FilterValue())
	require.False(t, m.help.ShowAll)
	hints := ansi.Strip(renderActionBar(m))
	require.Contains(t, hints, "enter apply filter")
	require.Contains(t, hints, "esc cancel")
	require.NotContains(t, hints, "q Quit")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Track"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m.trackList.Select(21)
	m, _ = m.Update(keyCode(tea.KeySpace))
	uid := m.trackList.SelectedItem().(TrackListItem).uid
	for _, focus := range []focusable{viewList, viewFormatFLAC} {
		if focus != viewList {
			m, _ = m.Update(keyCode(tea.KeyTab))
			m, _ = m.Update(keyCode(tea.KeyRight))
		}
		m, _ = m.Update(keyText("?"))
		m.Resize(36, 12)
		var seen strings.Builder
		for range 8 {
			view := ansi.Strip(m.render())
			require.LessOrEqual(t, lipgloss.Height(view), 12)
			require.LessOrEqual(t, lipgloss.Width(view), 36)
			require.Contains(t, view, "?/esc")
			seen.WriteString(view)
			if m.helpPage.AtBottom() {
				break
			}
			m, _ = m.Update(keyCode(tea.KeyPgDown))
		}
		for _, label := range []string{"change pages", "]  next visible error", "sort by title", "Ready matches", "MP3 / FLAC", "D  download marked tracks", "all if none marked", "retry failed", "refresh files", "previous control", "cancel download"} {
			require.Contains(t, seen.String(), label)
		}
		for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 64, Height: 20}} {
			m, _ = m.Update(size)
			view := ansi.Strip(m.render())
			require.Contains(t, view, "ctrl+c")
			require.LessOrEqual(t, lipgloss.Height(view), size.Height)
			require.LessOrEqual(t, lipgloss.Width(view), size.Width)
		}
		m, _ = m.Update(keyCode(tea.KeyUp))
		m, _ = m.Update(keyCode(tea.KeyTab))
		m, _ = m.Update(keyCode(tea.KeyEsc))
		require.False(t, m.help.ShowAll)
		require.Equal(t, focus, m.focusedView)
		require.Equal(t, "Track", m.trackList.FilterValue())
		require.Equal(t, uid, m.trackList.SelectedItem().(TrackListItem).uid)
		require.True(t, m.marked[uid])
	}
}

func TestHelpTracksReadyMatches(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "1", Title: "Another", Available: true},
	})
	m.Resize(36, 12)
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyText("t"))
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Another"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Empty(t, m.trackList.VisibleItems())
	m, _ = m.Update(keyText("t"))
	require.Len(t, m.trackList.VisibleItems(), 1)
	view := ansi.Strip(m.render())
	require.LessOrEqual(t, lipgloss.Height(view), 12, view)
	require.NotContains(t, view, "space mark")
	require.NotContains(t, view, "a matches")
	require.Contains(t, view, "D Download selected")

	m, _ = m.Update(keyCode(tea.KeyEsc))
	m.Resize(45, 16)
	m, _ = m.Update(keyCode(tea.KeyDown))
	view = ansi.Strip(m.render())
	require.NotContains(t, view, "space mark")
	require.Contains(t, view, "a matches")
	require.Equal(t, 16, lipgloss.Height(view))
	m, _ = m.Update(keyCode(tea.KeyUp))
	require.Contains(t, ansi.Strip(m.render()), "space mark")
	require.Equal(t, 16, lipgloss.Height(m.render()))
}

func TestHelpShowsProgressAndAllowsCancel(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(2)
	tracks[1].ID = "2"
	tracks[1].Title = "Track two"
	m.AddTracks(tracks)
	m.downloadDir = t.TempDir()
	m.Resize(64, 20)
	m, _ = m.Update(keyText("D"))
	defer m.cancelSession()
	m, _ = m.Update(keyText("?"))
	row := *m.tracksProgress[0]
	row.status = TrackStatusDownloaded
	row.filename = "first.mp3"
	m, cmd := m.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
	require.NotNil(t, cmd)
	view := ansi.Strip(m.render())
	require.Contains(t, view, "1/2 processed")
	require.Contains(t, view, "q cancel")
	m, _ = m.Update(keyText("q"))
	require.True(t, m.shutdownRequested)
	require.True(t, m.help.ShowAll)
	m, _ = m.Update(DownloadEndMsg{})
	require.Contains(t, ansi.Strip(m.render()), "q quit")
	m, _ = m.Update(keyText("?"))
	require.Contains(t, ansi.Strip(m.render()), "Downloaded: first.mp3")
}
