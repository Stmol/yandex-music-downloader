package ui

import (
	"fmt"
	"strings"
	"testing"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrderHintBelowActions(t *testing.T) {
	for _, width := range []int{36, 41, 57, 120} {
		m := NewDownloadModel(nil)
		addReadyTracks(&m, 20)
		m.Resize(width, 24)
		for _, focus := range []focusable{viewList, viewFormatMP3} {
			height := m.trackList.Height()
			for _, order := range []string{"o By title", "o By source"} {
				view := ansi.Strip(m.render())
				controls, hints, ok := strings.Cut(view, "? help")
				require.True(t, ok, view)
				require.Contains(t, controls, "MP3")
				require.Contains(t, controls, "FLAC")
				require.NotContains(t, controls, order)
				require.Contains(t, hints, order)
				require.Equal(t, focus, m.focusedView)
				require.Equal(t, height, m.trackList.Height())
				require.LessOrEqual(t, lipgloss.Width(view), width)
				require.Equal(t, 24, lipgloss.Height(view))
				m, _ = m.Update(keyText("o"))
			}
			m, _ = m.Update(keyCode(tea.KeyTab))
		}
	}
}

func TestTrackOrderPreservesOccurrencesAndMarks(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(45, 25)
	tracks := []model.Track{
		{ID: "1", Title: "Z", DurationMS: 180000, Available: true},
		{ID: "2", Title: "A", Available: true},
		{ID: "3", Title: "Z", DurationMS: 181000, Available: true},
		{ID: "1", Title: "Z", Available: true},
	}
	m.AddTracks(tracks)
	visible := func() []string {
		var ids []string
		for _, row := range m.trackList.VisibleItems() {
			ids = append(ids, row.(TrackListItem).uid)
		}
		return ids
	}
	initial := visible()
	require.Len(t, initial, 4)
	a, z, sameTitle, sameID := initial[0], initial[1], initial[2], initial[3]
	assert.NotEqual(t, sameTitle, sameID)
	assert.Equal(t, "A", m.trackList.SelectedItem().FilterValue())
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "o By title")
	m.trackList.Select(1)
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, cmd := m.Update(keyText("o"))
	assert.Nil(t, cmd)
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "o By source")
	assert.Equal(t, []string{z, a, sameTitle, sameID}, visible())
	for i, row := range m.trackList.VisibleItems() {
		assert.Equal(t, tracks[i].ID, row.(TrackListItem).track.ID)
	}
	assert.Equal(t, z, m.trackList.SelectedItem().(TrackListItem).uid)
	assert.True(t, m.trackList.SelectedItem().(TrackListItem).marked)
	assert.Equal(t, TrackStatusDuplicate, m.tracksProgress[2].status)
	assert.Equal(t, TrackStatusDuplicate, m.tracksProgress[3].status)
	m, _ = m.Update(keyText("t"))
	assert.Equal(t, []string{z, a}, visible())
	m, _ = m.Update(keyText("o"))
	assert.Equal(t, []string{a, z}, visible())
	assert.Equal(t, a, m.trackList.SelectedItem().(TrackListItem).uid)
	assert.True(t, m.trackList.VisibleItems()[1].(TrackListItem).marked)
	m, _ = m.Update(keyText("t"))
	assert.Equal(t, initial, visible())
	m, _ = m.Update(keyText("o"))
	assert.Equal(t, []string{z, a, sameTitle, sameID}, visible())
	m.Reset()
	m.AddTracks(tracks[:2])
	assert.Len(t, visible(), 2)
	assert.Equal(t, "A", m.trackList.SelectedItem().FilterValue())
}

func TestTrackOrderAcrossFilterAndActiveSession(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	m.concurrency = 1
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Zoo", Available: true},
		{ID: "2", Title: "Away", Available: true},
		{ID: "3", Title: "Ocean", Available: true},
	})
	away, ocean, zoo := m.tracksProgress[0], m.tracksProgress[1], m.tracksProgress[2]
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	require.Equal(t, "o", m.trackList.FilterValue())
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m, _ = m.Update(keyText("a"))
	m, _ = m.Update(keyText("o"))
	rows := m.trackList.VisibleItems()
	require.Len(t, rows, 2)
	assert.Equal(t, zoo.uid, rows[0].(TrackListItem).uid)
	assert.Equal(t, zoo.uid, m.trackList.SelectedItem().(TrackListItem).uid)
	m, _ = m.Update(keyCode(tea.KeyEsc))
	rows = m.trackList.VisibleItems()
	require.Len(t, rows, 3)
	assert.Equal(t, zoo.uid, rows[0].(TrackListItem).uid)
	assert.Equal(t, away.uid, rows[1].(TrackListItem).uid)
	m.trackList.Select(0)

	run := func() []string {
		selected := len(m.marked) > 0
		var started []string
		updated, cmd := m.Update(keyText("D"))
		m = updated
		require.NotNil(t, cmd)
		for cmd != nil {
			msg := cmd()
			m, cmd = m.Update(msg)
			if event, ok := msg.(DownloadProgressUpdateMsg); ok && !event.completed {
				started = append(started, event.progress.uid)
				if len(started) == 1 {
					m, _ = m.Update(keyText("o"))
					if selected {
						rows := m.trackList.VisibleItems()
						assert.Equal(t, "Ready", rows[0].(TrackListItem).statusLabel(0))
						assert.Equal(t, "Queued", rows[1].(TrackListItem).statusLabel(0))
						assert.Equal(t, "◐ Downloading", rows[2].(TrackListItem).statusLabel(0))
					}
				}
			}
		}
		return started
	}
	assert.Equal(t, []string{zoo.uid, ocean.uid}, run())
	assert.Equal(t, TrackStatusReady, away.status)
	assert.Equal(t, TrackStatusDownloaded, zoo.status)
	assert.Equal(t, "Zoo.mp3", zoo.filename)
	assert.Contains(t, m.selectedTrackInfo, "Away")
	assert.Equal(t, []string{away.uid}, run())
}

func TestOrderStartsAtTopOfCurrentPage(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(1001)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(fmt.Sprint(i))
		tracks[i].Title = fmt.Sprintf("Live %04d", len(tracks)-i)
	}
	tracks[0].Title = "Other"
	m.AddTracks(tracks)
	m.Resize(120, 34)
	m, _ = m.Update(keyText("i"))
	m.trackList.SetFilterText("Live")
	for _, page := range []int{9, m.trackList.Paginator.TotalPages - 1} {
		first := page * m.trackList.Paginator.PerPage
		m.trackList.Select(min(first+3, len(m.trackList.VisibleItems())-1))
		m, _ = m.Update(keyText("o"))
		require.Equal(t, "Live", m.trackList.FilterValue())
		require.Equal(t, page, m.trackList.Paginator.Page)
		require.Equal(t, first, m.trackList.Index())
		row := m.trackList.VisibleItems()[first].(TrackListItem)
		require.Contains(t, m.selectedTrackInfo, row.track.Title)
		require.Contains(t, ansi.Strip(m.renderDetails()), row.track.Title)
	}
}

func TestOrderAcrossReadyAndUnavailableRows(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(150)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(fmt.Sprint(i))
		tracks[i].Title = fmt.Sprintf("Song %03d", len(tracks)-i)
		tracks[i].Available = i < 75
	}
	m.AddTracks(tracks)
	for _, width := range []int{38, 64} {
		m.Resize(width, 20)
		for range 2 {
			m.trackList.Select(m.trackList.Paginator.PerPage)
			m, _ = m.Update(keyText("o"))
			require.Equal(t, m.trackList.Paginator.PerPage, m.trackList.Index(), "width %d", width)
			require.LessOrEqual(t, lipgloss.Height(m.render()), 20, "width %d", width)
		}
	}
}
