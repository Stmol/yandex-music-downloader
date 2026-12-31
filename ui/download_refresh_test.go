package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ya-music/source"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefreshVerticalFocus(t *testing.T) {
	for _, tc := range []struct {
		width  int
		marked bool
	}{
		{36, false},
		{47, true},
	} {
		m := NewDownloadModel(nil)
		addReadyTracks(&m, 1)
		m.Resize(tc.width, 12)
		if tc.marked {
			m, _ = m.Update(keyCode(tea.KeySpace))
		}
		for _, code := range []rune{tea.KeyTab, tea.KeyDown, tea.KeyRight, tea.KeyDown} {
			m, _ = m.Update(keyCode(code))
		}
		require.Contains(t, ansi.Strip(m.render()), "▶R Refresh")
		m, _ = m.Update(keyCode(tea.KeyUp))
		require.Equal(t, viewBackButton, m.focusedView)
		m, _ = m.Update(keyCode(tea.KeyRight))
		require.Equal(t, viewQuitButton, m.focusedView)
		m, _ = m.Update(keyCode(tea.KeyDown))
		require.Equal(t, viewRefreshButton, m.focusedView)
		m.Resize(48, 12)
		m, _ = m.Update(keyCode(tea.KeyDown))
		require.Equal(t, viewQuitButton, m.focusedView)
	}
}

func TestRefreshAction(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyCode(tea.KeyEnter), keyCode(tea.KeySpace)} {
		m := NewDownloadModel(nil)
		m.AddTracks([]model.Track{
			{ID: "1", Title: "Alpha", Available: true},
			{ID: "2", Title: "Beta", Available: true},
			{ID: "3", Title: "Gamma", Available: true},
		})
		m.Resize(36, 12)
		require.Contains(t, ansi.Strip(m.render()), "R Refresh")
		m, _ = m.Update(keyCode(tea.KeySpace))
		m, _ = m.Update(keyCode(tea.KeyTab))
		m, _ = m.Update(keyCode(tea.KeyDown))
		m, _ = m.Update(keyCode(tea.KeyRight))
		row := m.tracksProgress[1]
		row.status, row.filename = TrackStatusDownloaded, filepath.Join(t.TempDir(), "missing.mp3")
		m.tracksProgress[2].status = TrackStatusError
		m.recountQueue()
		m.sessionTotal, m.sessionCompletedCount = 2, 2
		for _, size := range []tea.WindowSizeMsg{{Width: 36, Height: 12}, {Width: 120, Height: 34}} {
			m, _ = m.Update(size)
			for range 2 {
				view := ansi.Strip(m.render())
				for _, label := range []string{"▶R Refresh", "D Download selected", "b Back", "q Quit", "r retry failed (1)", "> ✓"} {
					require.Contains(t, view, label)
				}
				if m.showDetails {
					require.Contains(t, view, "Title: Alpha")
				}
				require.LessOrEqual(t, lipgloss.Width(view), size.Width)
				require.LessOrEqual(t, lipgloss.Height(view), size.Height)
				m, _ = m.Update(keyText("i"))
			}
		}
		m, cmd := m.Update(key)
		require.NotNil(t, cmd)
		m, _ = m.Update(cmd())
		require.Equal(t, TrackStatusReady, row.status)
		require.False(t, m.isDownloading)
		require.Contains(t, ansi.Strip(m.render()), "▶R Refresh")
	}
}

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
	m, cmd = m.Update(keyText("D"))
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
	m, refresh = m.Update(keyText("R"))
	m, _ = m.Update(keyText("D"))
	require.False(t, m.isDownloading)
	m, _ = m.Update(refresh())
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
	for _, width := range []int{36, 45, 46, 48, 50, 77, 80, 82, 90, 138} {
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
		assert.Contains(t, view, "q Cancelling...")
		assert.NotContains(t, view, "R Refresh")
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

	m.Reset()
	addReadyTracks(&m, 5)
	m.tracksProgress[0].status = TrackStatusError
	m.tracksProgress[1].status = TrackStatusDownloaded
	m.recountQueue()
	for _, width := range []int{36, 45, 80, 125, 145} {
		m.Resize(width, 24-rootTopPadding)
		for range 2 {
			view := ansi.Strip(m.render())
			for _, label := range []string{"R Refresh", "r retry failed (1)", "? help", "q Quit"} {
				require.Equal(t, 1, strings.Count(view, label), "%s at width %d\n%s", label, width, view)
			}
			assert.NotContains(t, view, "R refresh files")
			assert.NotContains(t, view, "space mark")
			if m.focusedView != viewList {
				assert.Contains(t, view, "enter/space select action")
			}
			assert.LessOrEqual(t, lipgloss.Width(view), width)
			assert.LessOrEqual(t, lipgloss.Height(view), m.windowHeight)
			m, _ = m.Update(keyCode(tea.KeyTab))
		}
	}
}

func TestQueueDiscoversFilesOnOpenAndReopen(t *testing.T) {
	dir := t.TempDir()
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, dir)
	tracks := []model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Beta", Available: true},
	}
	write := func(name string) {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("fixture"), 0600))
	}
	write("Alpha.mp3")
	root.downloadModel.client = retryClient{download: func(track model.Track, dir string, opts ya.DownloadOptions) (string, error) {
		path := filepath.Join(dir, track.Title+".mp3")
		return path, os.WriteFile(path, []byte("fixture"), 0600)
	}}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	open := func() {
		root.prepareSourceRead()
		check := update(sourceOpenMsg{read: root.sourceModel.opening, result: source.Result{Tracks: tracks}})
		require.NotNil(t, check)
		update(check())
	}
	d := &root.downloadModel
	open()
	require.Equal(t, 1, d.downloadedCount)
	for cmd := update(keyText("D")); cmd != nil; {
		cmd = update(cmd())
	}
	require.Equal(t, 1, d.sessionSavedCount)
	require.Equal(t, TrackStatusDownloaded, d.tracksProgress[1].status)
	back := update(keyText("b"))
	update(back())
	open()
	require.Equal(t, 2, d.downloadedCount)
	require.Zero(t, d.downloadableCount)
	require.Equal(t, 2, strings.Count(ansi.Strip(d.renderTrackList()), "On disk"))
	require.False(t, d.controlEnabled(viewDownloadButton))
	require.Nil(t, update(keyText("D")))
	require.Equal(t, viewList, d.focusedView)
	write("Alpha.m4a")
	check := update(keyText("2"))
	update(check())
	require.Equal(t, "M4A", d.tracksProgress[0].format)
	require.Equal(t, TrackStatusReady, d.tracksProgress[1].status)
	write("Beta.flac")
	check = update(keyText("R"))
	update(check())
	require.Equal(t, "FLAC", d.tracksProgress[1].format)
	d.focusedView = viewFormatMP3
	check = update(keyCode(tea.KeyEnter))
	update(check())
	for _, row := range d.tracksProgress {
		require.Equal(t, "MP3", row.format)
	}
}

func TestPendingSelectionCannotExpandWhenRefreshFindsMarkedFile(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Same", Available: true, DurationMS: 10000},
		{ID: "2", Title: "Same", Available: true, DurationMS: 20000},
		{ID: "2", Title: "Same", Available: true, DurationMS: 20000},
	})
	m, _ = m.Update(keyText("o"))
	m, _ = m.Update(keyCode(tea.KeySpace))
	require.NoError(t, os.WriteFile(filepath.Join(m.downloadDir, "Same [1].mp3"), nil, 0600))
	m, check := m.Update(keyText("R"))
	m, _ = m.Update(keyText("D"))
	m, cmd := m.Update(check())
	require.Nil(t, cmd)
	require.False(t, m.isDownloading)
	require.Empty(t, m.marked)
	require.Equal(t, TrackStatusAlreadyExists, m.sourceTracks[0].status)
	require.Equal(t, TrackStatusReady, m.sourceTracks[1].status)
	require.Equal(t, TrackStatusDuplicate, m.sourceTracks[2].status)
	require.Equal(t, viewList, m.focusedView)
	m, check = m.Update(keyText("2"))
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, cmd = m.Update(check())
	require.Nil(t, cmd)
	require.False(t, m.isDownloading)
	require.Equal(t, map[string]bool{m.sourceTracks[0].uid: true}, m.marked)
}

func TestQuickFormatSelectionSurvivesRepeatedRefresh(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	require.NoError(t, os.WriteFile(filepath.Join(m.downloadDir, "Alpha.mp3"), nil, 0600))
	m.AddTracks([]model.Track{{ID: "1", Title: "Alpha", Available: true}, {ID: "2", Title: "Beta", Available: true}})
	check := m.Init()
	m, _ = m.Update(check())
	require.Equal(t, TrackStatusAlreadyExists, m.tracksProgress[0].status)
	m, first := m.Update(keyText("2"))
	stale := first()
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyText("D"))
	m, second := m.Update(keyText("R"))
	m, _ = m.Update(stale)
	require.False(t, m.isDownloading)
	m, cmd := m.Update(second())
	require.Equal(t, 1, m.sessionTotal)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, TrackStatusDownloaded, m.tracksProgress[0].status)
	require.Equal(t, TrackStatusReady, m.tracksProgress[1].status)
}

func TestBackCancelsDownloadBeforeBackMessage(t *testing.T) {
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	root.initState = UiStateDownloading
	addReadyTracks(&root.downloadModel, 1)
	next, check := root.Update(keyText("R"))
	result := check()
	next, _ = next.Update(keyText("D"))
	next, back := next.Update(keyText("b"))
	next, cmd := next.Update(result)
	require.Nil(t, cmd)
	require.False(t, next.(Model).downloadModel.isDownloading)
	next, _ = next.Update(back())
	require.Equal(t, UiStateSelectSource, next.(Model).initState)
}

func TestFormatCheckReportsConflictAndRecovers(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(m.downloadDir, "Alpha.mp3"), nil, 0600))
	conflict := filepath.Join(m.downloadDir, "Alpha.flac")
	require.NoError(t, os.Mkdir(conflict, 0700))
	m.AddTracks([]model.Track{{ID: "1", Title: "Alpha", Available: true}})
	check := m.Init()
	m, _ = m.Update(check())
	row := m.tracksProgress[0]
	require.Equal(t, TrackStatusAlreadyExists, row.status)
	m, check = m.Update(keyText("2"))
	m, _ = m.Update(check())
	require.Equal(t, TrackStatusError, row.status)
	require.Empty(t, row.filename)
	require.Contains(t, row.errMsg, "not a regular file")
	require.Zero(t, m.downloadedCount)
	m.client = selectionClient{}
	m, cmd := m.Update(keyText("D"))
	require.NotNil(t, cmd)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, TrackStatusError, row.status)
	require.Contains(t, row.errMsg, "not a regular file")
	require.NoError(t, os.Remove(conflict))
	m, check = m.Update(keyText("R"))
	m, _ = m.Update(check())
	require.Equal(t, TrackStatusReady, row.status)
	require.Empty(t, row.errMsg)
}

func TestLastMarkRemovedBeforeDownloadRequiresConfirmation(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	m.AddTracks([]model.Track{{ID: "1", Title: "Alpha", Available: true}, {ID: "2", Title: "Beta", Available: true}})
	require.NoError(t, os.WriteFile(filepath.Join(m.downloadDir, "Alpha.mp3"), nil, 0600))
	check := m.Init()
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(check())
	m, cmd := m.Update(keyText("D"))
	require.Nil(t, cmd)
	require.Contains(t, m.errorMsg, "Press D again")
	m, cmd = m.Update(keyText("D"))
	require.True(t, m.isDownloading)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, 1, m.sessionSavedCount)
}

func TestRefreshUnicodeFilenameCollisions(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Café Σ", Available: true},
		{ID: "2", Title: "CAFE\u0301 ς", Available: true},
		{ID: "3", Title: "cafe\u0301 σ [1]", Available: true},
	})
	existing := filepath.Join(m.downloadDir, "Café Σ [1-2].mp3")
	require.NoError(t, os.WriteFile(existing, nil, 0600))
	m, _ = m.Update(m.Init()())
	require.Equal(t, existing, m.sourceTracks[0].filename)
	row := m.sourceTracks[1]
	m.marked[row.uid] = true
	m.client = retryClient{download: func(track model.Track, dir string, opts ya.DownloadOptions) (string, error) {
		return ya.TrackDestinations(track, dir, opts)[0], nil
	}}
	for cmd := m.startDownloadSession(downloadQueue); cmd != nil; {
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, filepath.Join(m.downloadDir, "CAFE\u0301 ς [2].mp3"), row.filename)
	require.Equal(t, TrackStatusReady, m.sourceTracks[2].status)
}

func TestChangingMarksCancelsPendingDownload(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	addReadyTracks(&m, 2)
	m, check := m.Update(keyText("R"))
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyText("D"))
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, cmd := m.Update(check())
	require.Nil(t, cmd)
	require.False(t, m.isDownloading)
	require.Empty(t, m.marked)
}

func TestPendingRetryKeepsOriginalFailures(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Fixed", Available: true},
		{ID: "2", Title: "Saved", Available: true},
		{ID: "3", Title: "New conflict", Available: true},
		{ID: "4", Title: "Marked", Available: true},
		{ID: "5", Title: "Hidden", Available: true},
	})
	fixed, saved, conflict, marked := m.sourceTracks[0], m.sourceTracks[1], m.sourceTracks[2], m.sourceTracks[3]
	hidden := m.sourceTracks[4]
	m.marked[hidden.uid] = true
	fixed.status, fixed.checkFailed = TrackStatusError, true
	saved.status = TrackStatusError
	m.recountQueue()
	m.trackList.SetFilterText("Marked")
	require.NoError(t, os.WriteFile(filepath.Join(m.downloadDir, "Saved.mp3"), nil, 0600))
	require.NoError(t, os.Mkdir(filepath.Join(m.downloadDir, "New conflict.mp3"), 0700))
	m, check := m.Update(keyText("R"))
	stale := check()
	m, _ = m.Update(keyText("r"))
	m, _ = m.Update(keyText("a"))
	m, check = m.Update(keyText("R"))
	m, _ = m.Update(stale)
	require.False(t, m.isDownloading)
	m, cmd := m.Update(check())
	assert.Equal(t, map[string]bool{fixed.uid: true}, m.sessionSelection)
	assert.Equal(t, 1, m.sessionTotal)
	assert.Equal(t, TrackStatusError, conflict.status)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, TrackStatusDownloaded, fixed.status)
	require.Equal(t, TrackStatusAlreadyExists, saved.status)
	require.Equal(t, TrackStatusError, conflict.status)
	require.Equal(t, TrackStatusReady, marked.status)
	require.Equal(t, map[string]bool{marked.uid: true, hidden.uid: true}, m.marked)
}
