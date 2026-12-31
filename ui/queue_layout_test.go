package ui

import (
	"fmt"
	"strings"
	"testing"
	"ya-music/source"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestQueueLayout(t *testing.T) {
	tracks := nTracks(19)
	// Exceed 120 display columns while keeping the filename below 255 bytes.
	longTitle := strings.Repeat("Длинное 👩‍💻", 4) + strings.Repeat(" long title", 8)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(fmt.Sprint(i))
		tracks[i].Title = fmt.Sprintf("Song %02d %s", i, longTitle)
		tracks[i].Artists = []model.Artist{{Name: "Исполнитель"}}
	}
	tracks[18] = tracks[0]
	m := StartUi(nil)
	m.prepareSourceRead()
	m.downloadModel.downloadDir = t.TempDir()
	root, check := m.Update(sourceOpenMsg{read: m.sourceModel.opening, result: source.Result{Tracks: tracks}})
	root, _ = root.Update(check())
	root, _ = root.Update(keyText("o"))
	root, _ = root.Update(keyText("/"))
	root, _ = root.Update(keyText("Song"))
	root, _ = root.Update(keyCode(tea.KeyEnter))
	root, _ = root.Update(keyCode(tea.KeyDown))
	root, _ = root.Update(keyCode(tea.KeySpace))
	uid := root.(Model).downloadModel.trackList.SelectedItem().(TrackListItem).uid
	for _, sz := range []struct{ w, h, minRows int }{
		{36, 12, 1}, {45, 16, 1}, {64, 20, 3}, {80, 24, 8}, {120, 34, 19}, {64, 20, 3},
	} {
		root, _ = root.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		view := ansi.Strip(root.View().Content)
		require.LessOrEqual(t, lipgloss.Width(view), sz.w)
		require.LessOrEqual(t, lipgloss.Height(view), sz.h)
		require.GreaterOrEqual(t, strings.Count(view, ". Song"), sz.minRows)
		require.Contains(t, view, "> ✓ 02. Song")
		require.Contains(t, view, "? ")
		require.Contains(t, view, "q Quit")
		if sz.w == 120 {
			require.Equal(t, 1, strings.Count(view, "╭"))
			require.Contains(t, view, "Исполнитель")
		}
		d := root.(Model).downloadModel
		require.Equal(t, uid, d.trackList.SelectedItem().(TrackListItem).uid)
		require.True(t, d.bySource)
		require.Equal(t, "Song", d.trackList.FilterValue())
	}

	root, _ = root.Update(keyText("f"))
	d := root.(Model).downloadModel
	require.Equal(t, 1, d.trackList.Paginator.Page)
	selected := d.trackList.SelectedItem().(TrackListItem)
	d.downloadDir = t.TempDir()
	d, _ = d.Update(keyText("D"))
	require.True(t, d.isDownloading)
	defer d.cancelSession()
	d.SetSkippedAlbums([]source.SkippedAlbum{{Title: strings.Repeat("Album ", 20)}})
	for _, size := range []tea.WindowSizeMsg{
		{Width: 120, Height: 34}, {Width: 64, Height: 20}, {Width: 36, Height: 12},
	} {
		d, _ = d.Update(size)
		view := ansi.Strip(d.render())
		require.LessOrEqual(t, lipgloss.Height(view), size.Height)
		require.LessOrEqual(t, lipgloss.Width(view), size.Width)
		require.Contains(t, view, "1 album could not be loaded")
		require.Contains(t, view, "q Cancel")
		require.Contains(t, view, fmt.Sprintf(">   %02d. Song", d.trackList.Index()+1))
		require.Equal(t, selected.uid, d.trackList.SelectedItem().(TrackListItem).uid)
		require.Equal(t, map[string]bool{uid: true}, d.sessionSelection)
	}
}

func TestProgressMatchesQueueEdgesOnResize(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 2)
	m.sessionTotal = 2
	for _, width := range []int{120, 80, 30, 120} {
		m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: 34})
		for _, done := range []int{1, 2} {
			m.sessionCompletedCount, m.sessionSavedCount = done, done
			line := m.renderProgress()
			require.Equal(t, width, lipgloss.Width(line))
			if width == 30 {
				require.Contains(t, line, fmt.Sprintf("%d/2 jobs %d saved %da 0q", done, done, 2-done))
			}
			require.Equal(t, lipgloss.Width(m.renderTrackList()), lipgloss.Width(line))
			require.Equal(t, lipgloss.Width(renderActionBar(m)), lipgloss.Width(line))
			if done == 2 {
				canvas := lipgloss.NewCanvas(width, 1).Compose(lipgloss.NewLayer(line))
				edge := canvas.CellAt(width-1, 0)
				require.Equal(t, "▌", edge.Content)
				require.Nil(t, edge.Style.Bg)
				require.NotNil(t, edge.Style.Fg)
				require.NotEqual(t, canvas.CellAt(width-5, 0).Style.Fg, edge.Style.Fg)
			} else {
				require.True(t, strings.HasSuffix(ansi.Strip(line), "░"))
			}
		}
	}
}

func TestQueueFocusWithoutColor(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)
	m.Resize(64, 20)
	before := ansi.Strip(m.render())
	require.Contains(t, before, ">   01.")
	require.NotContains(t, before, "▶")

	m, _ = m.Update(keyCode(tea.KeyTab))
	controls := ansi.Strip(m.render())
	require.Equal(t, 1, strings.Count(controls, ">"))
	require.Contains(t, controls, "▶1 ")

	m, _ = m.Update(keyCode(tea.KeyEsc))
	require.Equal(t, before, ansi.Strip(m.render()))
}

func TestTinyQueueKeepsExitAndHelp(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(20, 4)
	view := ansi.Strip(m.render())
	require.Contains(t, view, "? help  q quit")
	require.Contains(t, view, "Resize window")
	require.LessOrEqual(t, lipgloss.Width(view), 20)
	require.LessOrEqual(t, lipgloss.Height(view), 4)
}

func TestQueueFilterCursorSurvivesResize(t *testing.T) {
	const query = "0123456789abcdefghijklmnopqrstuvwxyzZZZZZZZ"
	for _, pos := range []int{len(query), strings.Index(query, "v")} {
		m := NewDownloadModel(nil)
		addReadyTracks(&m, 1)
		m.Resize(120, 12)
		m, _ = m.Update(keyText("/"))
		m, _ = m.Update(keyText(query))
		m.trackList.FilterInput.SetCursor(pos)
		cell := string((query + " ")[pos])
		cursor := lipgloss.NewStyle().Foreground(m.theme.input.Cursor.Color).Reverse(true).Render(cell)
		for _, width := range []int{36, 120} {
			m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: 12})
			input := m.trackList.FilterInput
			require.True(t, input.Focused())
			require.Equal(t, query, input.Value())
			require.Equal(t, pos, input.Position())
			header := m.headerBlock()
			require.Contains(t, header, cursor)
			if width == 120 {
				require.Contains(t, ansi.Strip(header), query)
			} else if pos == len(query) {
				require.Contains(t, ansi.Strip(header), "ZZZZZZZ")
			}
		}
	}
}
