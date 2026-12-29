package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefreshFilesAcrossPagesAndFilter(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Red", Available: true},
		{ID: "2", Title: "Blue A", Available: true},
		{ID: "3", Title: "Blue B", Available: true},
		{ID: "4", Title: "Green", Available: true},
		{ID: "5", Title: "Orange", Available: true},
	})
	m, _ = m.Update(keyText("o"))
	rows := m.tracksProgress
	for _, row := range rows[:3] {
		row.status, row.format = TrackStatusDownloaded, "MP3"
		row.filename = filepath.Join(m.downloadDir, row.track.Title+".mp3")
	}
	require.NoError(t, os.WriteFile(rows[1].filename, nil, 0600))
	rows[2].status, rows[2].errMsg = TrackStatusAlreadyExists, "already exists"
	rows[3].status, rows[3].errMsg = TrackStatusError, "failed"
	m.marked[rows[4].uid] = true
	m.recountQueue()
	m.sessionCompletedCount, m.sessionTotal = 3, 3
	m.trackList.SetHeight(1)
	m.trackList.SetFilterText("Blue")
	m.trackList.Select(1)
	require.Equal(t, 1, m.trackList.Paginator.Page)
	before := snapshotTracks(rows)
	m, cmd := m.Update(keyText("R"))
	require.NotNil(t, cmd)
	m, cmd = m.Update(cmd())
	require.Nil(t, cmd)
	assert.True(t, m.bySource)
	assert.Equal(t, "Blue", m.trackList.FilterValue())
	assert.Equal(t, rows[2].uid, m.trackList.SelectedItem().(TrackListItem).uid)
	assert.Contains(t, m.selectedTrackInfo, "Blue B")
	for _, i := range []int{0, 2} {
		assert.Equal(t, TrackProgress{uid: before[i].uid, track: before[i].track, status: TrackStatusReady}, *rows[i])
	}
	for _, i := range []int{1, 3, 4} {
		assert.Equal(t, before[i], *rows[i])
	}
	assert.Equal(t, 1, m.downloadedCount)
	assert.Equal(t, 3, m.downloadableCount)
	assert.Equal(t, 1, m.errorCount)
	assert.Zero(t, m.sessionProgress())
	m, _ = m.Update(keyCode(tea.KeySpace))
	m.client = selectionClient{}
	m, cmd = m.Update(keyText("s"))
	require.True(t, m.isDownloading)
	require.NotNil(t, cmd)
	assert.Equal(t, map[string]bool{rows[2].uid: true, rows[4].uid: true}, m.sessionSelection)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	assert.Equal(t, "Blue B.mp3", rows[2].filename)
	assert.Equal(t, TrackStatusDownloaded, rows[2].status)
	assert.Equal(t, TrackStatusReady, rows[0].status)
}

func TestRefreshFilesIgnoresStaleResults(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	addReadyTracks(&m, 1)
	row := m.tracksProgress[0]
	row.status, row.filename = TrackStatusDownloaded, filepath.Join(m.downloadDir, "song.mp3")
	m.recountQueue()
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("R"))
	require.Equal(t, "R", m.trackList.FilterValue())
	m, _ = m.Update(keyCode(tea.KeyEsc))
	m, refresh := m.Update(keyText("R"))
	require.NotNil(t, refresh)
	stale := refresh()
	current := *row
	m, _ = m.Update(keyText("D"))
	require.True(t, m.isDownloading)
	m, cmd := m.Update(keyText("R"))
	require.Nil(t, cmd)
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: current, completed: true})
	m, _ = m.Update(DownloadEndMsg{})
	m, _ = m.Update(stale)
	assert.Equal(t, current, *row)
	assert.Equal(t, 1.0, m.sessionProgress())
}

func TestDownloadHelpReflowsOnCancel(t *testing.T) {
	for _, width := range []int{45, 46, 48, 50, 77, 80, 82, 90, 138} {
		m := NewDownloadModel(nil)
		addReadyTracks(&m, 40)
		m.isDownloading = true
		m.Resize(width, 24-rootTopPadding)
		m, _ = m.Update(keyText("q"))
		require.True(t, m.shutdownRequested)
		view := ansi.Strip(m.render())
		assert.LessOrEqual(t, lipgloss.Height(view), m.windowHeight, "width %d", width)
		assert.LessOrEqual(t, lipgloss.Width(view), width)
		assert.Regexp(t, `[?] (more )?help`, view)
		assert.Regexp(t, `q (quit/cancel|cancelling\.\.\.)`, view)
	}
}

func TestDownloadHelpReflows(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 16)
	m.Resize(80, 24-rootTopPadding)
	assert.LessOrEqual(t, lipgloss.Height(m.render()), m.windowHeight)
	m.Resize(138, 24-rootTopPadding)
	assert.Equal(t, 1, lipgloss.Height(m.renderDownloadHelp(134)))

	m.Resize(80, 24-rootTopPadding)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("zzz"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Empty(t, m.trackList.VisibleItems())
	m, _ = m.Update(keyCode(tea.KeyEsc))
	assert.LessOrEqual(t, lipgloss.Height(m.render()), m.windowHeight)
	m, _ = m.Update(keyText("t"))
	require.Len(t, m.trackList.VisibleItems(), 1)
	m, _ = m.Update(keyText("t"))
	require.Len(t, m.trackList.VisibleItems(), 16)
	assert.LessOrEqual(t, lipgloss.Height(m.render()), m.windowHeight)
	assert.Equal(t, m.tracksProgress[0].uid, m.trackList.SelectedItem().(TrackListItem).uid)

	// With five rows, expanded help introduces pagination at 45 columns.
	m.Reset()
	addReadyTracks(&m, 5)
	m.tracksProgress[0].status = TrackStatusError
	m.tracksProgress[1].status = TrackStatusDownloaded
	m.recountQueue()
	for _, width := range []int{45, 80, 125, 145} {
		m.Resize(width, 24-rootTopPadding)
		for range 2 {
			for range 2 {
				view := ansi.Strip(renderActionBar(m))
				plain := strings.Join(strings.Fields(view), " ")
				for _, label := range []string{"R refresh files", "r retry failed (1)", "tab", "q quit"} {
					require.Contains(t, plain, label, "width %d", width)
				}
				if m.help.ShowAll {
					assert.Contains(t, plain, "shift+tab previous control")
					assert.Contains(t, plain, "? more help")
					assert.Contains(t, plain, "q quit/cancel")
				} else {
					assert.Regexp(t, `[?] (more )?help`, plain)
				}
				if m.focusedView == viewList {
					assert.Contains(t, plain, "space mark")
					assert.Contains(t, plain, "s download selected")
				} else {
					assert.Contains(t, plain, "enter/space select action")
				}
				assert.LessOrEqual(t, lipgloss.Width(m.render()), width)
				assert.LessOrEqual(t, lipgloss.Height(m.render()), m.windowHeight, "width %d\n%s", width, view)
				m, _ = m.Update(keyText("?"))
			}
			m, _ = m.Update(keyCode(tea.KeyTab))
		}
	}
}
