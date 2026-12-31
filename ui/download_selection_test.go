package ui

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"ya-music/ya"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDuplicateDetectionKeepsAvailableTracksSelectable(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(80, 30)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha"},
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "1", Title: "Alpha"},
		{ID: "1", Title: "Alternate", Available: true},
		{Title: "Beta", Artists: []model.Artist{{Name: "First"}}, DurationMS: 180000, Available: true},
		{Title: "Beta", Artists: []model.Artist{{Name: "Second"}}, DurationMS: 180000, Available: true},
		{Title: "Beta", Artists: []model.Artist{{Name: "First"}}, DurationMS: 180000, Available: true},
	})
	for i, want := range []TrackStatus{
		TrackStatusNotAvailable, TrackStatusReady, TrackStatusNotAvailable,
		TrackStatusDuplicate, TrackStatusReady, TrackStatusReady, TrackStatusDuplicate,
	} {
		assert.Equal(t, want, m.sourceTracks[i].status, "source row %d", i)
	}

	m, _ = m.Update(keyText("t"))
	m, _ = m.Update(keyText("a"))
	assert.Equal(t, map[string]bool{
		m.sourceTracks[1].uid: true,
		m.sourceTracks[4].uid: true,
		m.sourceTracks[5].uid: true,
	}, m.marked)
	assert.Equal(t, 2, strings.Count(ansi.Strip(m.renderTrackList()), "Not available"))
}

func TestTrackMarksFollowRowsAcrossFilterAndDuplicates(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(50, 25)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "1", Title: "Another", Available: true},
		{ID: "2", Title: "Blue Sky", Available: true},
		{ID: "3", Title: "Cloud"},
	})
	help := ansi.Strip(renderActionBar(m))
	assert.Contains(t, help, "space mark")
	assert.Contains(t, help, "a matches")
	assert.Contains(t, help, "D Download all")
	for _, i := range []int{1, 3} {
		m.trackList.Select(i)
		m, _ = m.Update(keyCode(tea.KeySpace))
	}
	m, cmd := m.Update(keyText("s"))
	assert.Nil(t, cmd)
	assert.False(t, m.isDownloading)

	m.trackList.Select(2)
	m, _ = m.Update(keyCode(tea.KeyTab))
	m, _ = m.Update(keyText("a"))
	m, _ = m.Update(keyCode(tea.KeyRight))
	m, _ = m.Update(keyCode(tea.KeySpace))
	assert.Equal(t, ya.AudioFormatFLAC, m.downloadOptions.AudioFormat)
	assert.Empty(t, m.marked)
	m, _ = m.Update(keyCode(tea.KeyTab))
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m, _ = m.Update(keyText("t"))
	assert.True(t, m.marked[m.tracksProgress[2].uid])
	assert.Contains(t, ansi.Strip(m.renderTrackList()), "02. Blue Sky")
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Sky"))
	filtering := m.trackList
	lateMatches := filtering.SetItems(filtering.Items())
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m, _ = m.Update(keyText("t"))
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "1 selected")
	assert.Contains(t, ansi.Strip(m.renderTrackList()), "> ✓ 01. Blue Sky")
	m, _ = m.Update(keyCode(tea.KeySpace))
	assert.Empty(t, m.marked)
	m, _ = m.Update(lateMatches())
	assert.NotContains(t, ansi.Strip(m.renderTrackList()), "✓")
	assert.Contains(t, ansi.Strip(m.renderTrackList()), "01. Blue Sky")

	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyCode(tea.KeyEsc))
	assert.Contains(t, ansi.Strip(m.headerBlock()), "Alpha")
	m, _ = m.Update(keyText("/"))
	help = ansi.Strip(renderActionBar(m))
	assert.NotContains(t, help, "space mark")
	assert.NotContains(t, help, "a matches")
	assert.NotContains(t, help, "D Download")
	for _, char := range "as tD" {
		m, _ = m.Update(tea.KeyPressMsg{Code: char, Text: string(char)})
	}
	assert.Equal(t, "as tD", m.trackList.FilterValue())
	assert.False(t, m.hideDuplicates)
	assert.False(t, m.isDownloading)
	assert.Len(t, m.marked, 1)
	m.Reset()
	assert.Empty(t, m.marked)
}

func TestMarksReuseTrackMatches(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(120, 25)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Beta", Available: true},
		{ID: "3", Title: "Better", Available: true},
	})
	m, _ = m.Update(keyCode(tea.KeySpace))
	m.trackList.SetFilterText("Bet")
	m.trackList.Select(1)
	searches := 0
	filter := m.trackList.Filter
	m.trackList.Filter = func(query string, targets []string) []list.Rank {
		searches++
		return filter(query, targets)
	}

	m, _ = m.Update(keyCode(tea.KeySpace))
	assert.Zero(t, searches)
	assert.True(t, m.trackList.SelectedItem().(TrackListItem).marked)
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "2 selected · 1 hidden")

	m, _ = m.Update(keyText("a"))
	assert.Zero(t, searches)
	assert.True(t, m.trackList.VisibleItems()[0].(TrackListItem).marked)
	assert.Equal(t, m.tracksProgress[2].uid, m.trackList.SelectedItem().(TrackListItem).uid)
	assert.Equal(t, []int{0, 1, 2}, m.trackList.MatchesForItem(1))
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "3 selected · 1 hidden")

	m, _ = m.Update(keyText("a"))
	assert.Zero(t, searches)
	assert.Equal(t, map[string]bool{m.tracksProgress[0].uid: true}, m.marked)
	for i, row := range m.trackList.Items() {
		assert.Equal(t, i == 0, row.(TrackListItem).marked)
	}
}

func TestProgressReusesTrackMatches(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Beta", Available: true},
		{ID: "2", Title: "Beta", Available: true},
	})
	m.isDownloading = true
	m.updateTrackList()
	m.trackList.SetFilterText("Bet")
	m.trackList.Select(1)
	m.trackList.Filter = func(string, []string) []list.Rank {
		t.Fatal("progress reran the metadata search")
		return nil
	}
	row := *m.tracksProgress[1]
	row.status = TrackStatusDownloading
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: row})
	row.status, row.format = TrackStatusDownloaded, "FLAC"
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
	require.Len(t, m.trackList.VisibleItems(), 2)
	assert.Equal(t, "✓ FLAC", m.trackList.VisibleItems()[0].(TrackListItem).statusLabel(0))
	selected := m.trackList.SelectedItem().(TrackListItem)
	assert.Equal(t, m.tracksProgress[2].uid, selected.uid)
	assert.Equal(t, TrackStatusDuplicate, selected.status)
	assert.Equal(t, []int{0, 1, 2}, m.trackList.MatchesForItem(1))
	assert.Equal(t, 1, m.queuedCount)
}

func TestLateFilterMatchesKeepCurrentQueueStatus(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Beta", Available: true},
		{ID: "3", Title: "Blue", Available: true},
	})
	m.trackList.Select(2)
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyText("D"))
	defer m.cancelSession()
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("B"))
	filtering := m.trackList
	lateMatches := filtering.SetItems(filtering.Items())

	started := *m.tracksProgress[2]
	started.status = TrackStatusDownloading
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: started})
	m, _ = m.Update(lateMatches())
	require.True(t, m.isFiltering())
	assert.Equal(t, "B", m.trackList.FilterValue())
	require.Len(t, m.trackList.VisibleItems(), 2)
	view := ansi.Strip(m.renderTrackList())
	assert.Contains(t, view, ">   01. Beta")
	assert.NotContains(t, view, ">   02. Blue")
	assert.Contains(t, view, "◐ Downloading")
	assert.NotContains(t, view, "Queued")
}

func TestSelectionFitsNarrowWindow(t *testing.T) {
	m := NewDownloadModel(nil, ya.DownloadOptions{AudioFormat: ya.AudioFormatFLAC})
	tracks := make([]model.Track, 15)
	for i := range tracks {
		id := strconv.Itoa(i + 1)
		tracks[i] = model.Track{ID: model.FlexibleID(id), Title: "Track " + id, Available: true}
	}
	m.AddTracks(tracks)
	m, _ = m.Update(keyText("a"))
	for _, width := range []int{45, 50} {
		m.Resize(width, 25)
		header := ansi.Strip(m.renderQueueHeader())
		assert.LessOrEqual(t, ansi.StringWidth(header), m.trackList.Width())
		assert.Contains(t, header, "15 selected")
		assert.Contains(t, header, "[ FLAC ]")
		assert.Contains(t, ansi.Strip(renderActionBar(m)), "D Download selected")
	}
}

func TestMarkFilteredTrackKeepsPageWithinWindow(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := make([]model.Track, 40)
	for i := range tracks {
		id := strconv.Itoa(i + 1)
		tracks[i] = model.Track{ID: model.FlexibleID(id), Title: "Track " + id, Available: true}
	}
	m.AddTracks(tracks)
	m.Resize(80, 24-rootTopPadding)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Track"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Len(t, m.trackList.VisibleItems(), 40)
	m, _ = m.Update(keyText("f"))
	require.Equal(t, 1, m.trackList.Paginator.Page)
	uid := m.trackList.SelectedItem().(TrackListItem).uid

	m, _ = m.Update(keyCode(tea.KeySpace))
	assert.LessOrEqual(t, lipgloss.Height(m.render()), m.windowHeight)
	assert.Equal(t, 1, m.trackList.Paginator.Page)
	assert.Equal(t, uid, m.trackList.SelectedItem().(TrackListItem).uid)
	assert.True(t, m.marked[uid])
}

func TestMarkVisibleAcrossPagesAndOverlappingFilters(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	m.Resize(100, 30)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "A Blue", Available: true},
		{ID: "2", Title: "B Blue Red", Available: true},
		{ID: "3", Title: "C Red", Available: true},
		{ID: "3", Title: "D Red", Available: true},
		{ID: "4", Title: "E Red"},
		{ID: "5", Title: "F Green", Available: true},
	})
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "a toggle matches")
	a, b, c := m.tracksProgress[0].uid, m.tracksProgress[1].uid, m.tracksProgress[2].uid
	m.trackList.SetHeight(1)
	m.trackList.SetFilterText("Blue")
	require.Greater(t, m.trackList.Paginator.TotalPages, 1)
	m, _ = m.Update(keyText("a"))
	assert.Equal(t, map[string]bool{a: true, b: true}, m.marked)

	m.trackList.SetFilterText("Red")
	m, _ = m.Update(keyText("a"))
	assert.Equal(t, map[string]bool{a: true, b: true, c: true}, m.marked)
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "3 selected")
	m, _ = m.Update(keyText("a"))
	assert.Equal(t, map[string]bool{a: true}, m.marked)
	m, _ = m.Update(keyText("a"))

	m, _ = m.Update(keyCode(tea.KeyEsc))
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("zzz"))
	m, _ = m.Update(list.FilterMatchesMsg{})
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Empty(t, m.trackList.VisibleItems())
	require.False(t, m.isFiltering())
	view := ansi.Strip(m.render())
	require.Contains(t, view, "Esc clear filter")
	require.Contains(t, view, "3 selected · 3 hidden")
	require.Contains(t, view, "D Download selected")
	require.NotContains(t, view, "s download selected")
	require.NotContains(t, view, "D Download all")
	m, _ = m.Update(keyText("a"))
	assert.Equal(t, map[string]bool{a: true, b: true, c: true}, m.marked)
	m, cmd := m.Update(keyText("D"))
	require.NotNil(t, cmd)
	require.Equal(t, 3, m.sessionTotal)
	m, _ = m.Update(keyText("a"))
	assert.Empty(t, m.marked)
	var completed []string
	for cmd != nil {
		msg := cmd()
		m, cmd = m.Update(msg)
		if event, ok := msg.(DownloadProgressUpdateMsg); ok && event.completed {
			completed = append(completed, event.progress.uid)
		}
	}
	assert.ElementsMatch(t, []string{a, b, c}, completed)
	m, _ = m.Update(keyCode(tea.KeyTab))
	view = ansi.Strip(m.render())
	require.Contains(t, view, "No matches")
	require.Contains(t, view, "esc tracks")
	require.NotContains(t, view, "Esc clear filter")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	require.Equal(t, viewList, m.focusedView)
	require.True(t, m.trackList.IsFiltered())
	require.Contains(t, ansi.Strip(m.render()), "Esc clear filter")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	require.False(t, m.trackList.IsFiltered())
	require.Len(t, m.trackList.VisibleItems(), 6)
}

func TestHiddenMarksExcludeOtherPages(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(7)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(strconv.Itoa(i + 1))
		if i%2 == 0 {
			tracks[i].Title = "Live"
		}
		tracks[i].Title += strconv.Itoa(i)
	}
	m.AddTracks(tracks)
	m.Resize(36, 10)
	m, _ = m.Update(keyText("a"))
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Live"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Greater(t, m.trackList.Paginator.TotalPages, 1)
	for _, width := range []int{36, 80, 120} {
		m.Resize(width, 12)
		m, _ = m.Update(keyText("o"))
		view := ansi.Strip(m.render())
		require.Contains(t, view, "7 selected · 3 hidden")
		require.Contains(t, view, "D Download selected")
		require.LessOrEqual(t, lipgloss.Height(view), m.windowHeight)
	}
	m, _ = m.Update(keyCode(tea.KeyEsc))
	require.NotContains(t, ansi.Strip(m.renderQueueHeader()), "hidden")
	for _, row := range m.sourceTracks {
		require.True(t, m.marked[row.uid])
	}
}

type selectionClient struct {
	*ya.Client
}

func (selectionClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	return track.Title + ".mp3", nil
}

func TestDownloadSelectedRunsOnlyMarkedRows(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(45, 28)
	m.downloadDir = t.TempDir()
	m.client = selectionClient{}
	m.AddTracks([]model.Track{
		{ID: "1", Title: "A", Available: true},
		{ID: "2", Title: "B", Available: true},
		{ID: "3", Title: "C", Available: true},
		{ID: "4", Title: "D", Available: true},
		{ID: "5", Title: "E", Available: true},
	})
	m.tracksProgress[1].status = TrackStatusDownloaded
	m.tracksProgress[1].filename = "previous.flac"
	m.tracksProgress[3].status = TrackStatusError
	m.tracksProgress[3].errMsg = "previous error"
	m.recountQueue()
	before := snapshotTracks(m.tracksProgress)
	m, _ = m.Update(keyCode(tea.KeySpace))
	m.trackList.SetFilterText("E")
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, cmd := m.Update(keyText("D"))
	require.NotNil(t, cmd)
	assert.Empty(t, m.marked)
	assert.Contains(t, ansi.Strip(m.renderTrackList()), "Queued")
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "5t/1r/1f/1e")
	assert.Contains(t, ansi.Strip(m.renderProgress()), "0/2 processed · 0 saved · 0 active · 2 queued")
	assert.Equal(t, 2, m.sessionTotal)
	m, _ = m.Update(keyCode(tea.KeySpace))
	assert.Empty(t, m.marked)

	var completed []string
	for cmd != nil {
		msg := cmd()
		m, cmd = m.Update(msg)
		if event, ok := msg.(DownloadProgressUpdateMsg); ok && event.completed {
			completed = append(completed, event.progress.uid)
			assert.Equal(t, float64(len(completed))/2, m.sessionProgress())
		}
	}
	assert.ElementsMatch(t, []string{before[0].uid, before[4].uid}, completed)
	assert.Equal(t, before[1:4], snapshotTracks(m.tracksProgress[1:4]))
	assert.Equal(t, 3, m.downloadedCount)
	assert.Equal(t, 1, m.errorCount)
	assert.Equal(t, 1, m.downloadableCount)
	assert.Contains(t, ansi.Strip(m.renderTrackList()), "✓ MP3")

	m.trackList.ResetFilter()
	m.trackList.Select(2)
	m, _ = m.Update(keyCode(tea.KeySpace))
	require.Contains(t, ansi.Strip(renderActionBar(m)), "D Download selected")
	m, _ = m.Update(keyCode(tea.KeySpace))
	require.Contains(t, ansi.Strip(renderActionBar(m)), "D Download all")
	m.trackList.SetFilterText("E")
	m, cmd = m.Update(keyText("D"))
	require.NotNil(t, cmd)
	assert.Empty(t, m.marked)
	assert.Equal(t, 5, m.sessionTotal)
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "5t/0r/0f/0e")
	assert.Contains(t, ansi.Strip(m.renderProgress()), "0/5 processed · 0 saved · 0 active · 5 queued")
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	assert.Equal(t, 5, m.downloadedCount)
	assert.Equal(t, 0, m.errorCount)
}

func TestCancelSelectionLeavesEarlierErrorsIntact(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "A", Available: true},
		{ID: "2", Title: "B", Available: true},
	})
	old := m.tracksProgress[1]
	old.status = TrackStatusError
	old.errMsg = "request canceled"
	m.recountQueue()
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyText("D"))
	m, _ = m.Update(keyText("q"))
	require.True(t, m.shutdownRequested)
	progress := *m.tracksProgress[0]
	progress.status = TrackStatusError
	progress.errMsg = "context canceled"
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: progress, completed: true})
	m, _ = m.Update(DownloadEndMsg{})
	assert.Equal(t, TrackStatusReady, m.tracksProgress[0].status)
	assert.Equal(t, TrackStatusError, old.status)
	assert.Equal(t, "request canceled", old.errMsg)
	assert.Equal(t, 1, m.errorCount)
	assert.Zero(t, m.sessionProgress())
}

func TestSessionCountsAcrossFilterAndOrder(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(120, 34)
	m.downloadDir = t.TempDir()
	m.concurrency = 2
	results := make(chan error)
	m.client = retryClient{download: func(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
		return track.Title + ".mp3", <-results
	}}
	tracks := make([]model.Track, 18)
	for i := range tracks {
		id := strconv.Itoa(18 - i)
		tracks[i] = model.Track{ID: model.FlexibleID(id), Title: "Track " + id, Available: true}
	}
	m.AddTracks(append(tracks, tracks[0], model.Track{ID: "19", Title: "Unavailable"}))
	for _, row := range m.tracksProgress[:10] {
		m.marked[row.uid] = true
	}
	m, cmd := m.Update(keyText("D"))
	// Receive the session and both starts before releasing any worker.
	nextEvent := func() {
		for {
			msg := cmd()
			m, cmd = m.Update(msg)
			if _, tick := msg.(downloadTickMsg); !tick {
				return
			}
		}
	}
	for range 3 {
		nextEvent()
	}
	view := ansi.Strip(m.renderTrackList())
	assert.Equal(t, 8, strings.Count(view, "Queued"))
	assert.Equal(t, 8, strings.Count(view, "Ready"))
	assert.Equal(t, 2, strings.Count(view, "Downloading"))
	for _, result := range []error{nil, ya.ErrTrackAlreadyExists, errors.New("failed"), nil} {
		results <- result
		nextEvent() // completion
		nextEvent() // next start
	}
	assert.Equal(t, 4, strings.Count(ansi.Strip(m.renderTrackList()), "Queued"))
	assert.Contains(t, ansi.Strip(m.renderQueueHeader()), "3 files")
	m.trackList.SetFilterText("Unavailable")
	m, _ = m.Update(keyText("o"))
	assert.Len(t, m.trackList.VisibleItems(), 1)
	assert.Equal(t, 0.4, m.sessionProgress())
	root := Model{initState: UiStateDownloading, downloadModel: m}
	assert.Equal(t, tea.NewProgressBar(tea.ProgressBarDefault, 40), root.View().ProgressBar)
	assert.Contains(t, ansi.Strip(m.render()), "4/10 processed · 2 saved · 2 active · 4 queued")
	m.Resize(36, 12)
	assert.Contains(t, ansi.Strip(m.render()), "4/10 jobs 2 saved 2 active 4 queued")

	close(results)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	m.Resize(64, 20)
	assert.Contains(t, ansi.Strip(m.render()), "10/10 processed · 8 saved · 0 active · 0 queued")
	m, cmd = m.Update(keyText("D"))
	assert.Equal(t, 18, m.sessionTotal)
	assert.Zero(t, m.sessionSavedCount)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
}

func TestArtistFilterPreservesMarksOnSameTitle(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(45, 16)
	title := strings.Repeat("Длинное ", 8)
	m.AddTracks([]model.Track{
		{ID: "1", Title: title, Available: true, Artists: []model.Artist{{Name: "Лето"}}},
		{ID: "2", Title: title, Available: true, Artists: []model.Artist{{Name: "Лето"}, {Name: "Зима"}}},
		{ID: "3", Title: "Я", Available: true, Artists: []model.Artist{{Name: "Зима"}}},
	})
	filter := func(query string) {
		m, _ = m.Update(keyText("/"))
		m, _ = m.Update(keyText(query))
		m, _ = m.Update(keyCode(tea.KeyEnter))
	}
	filter("зима")
	rows := m.trackList.VisibleItems()
	require.Len(t, rows, 2)
	uid := m.sourceTracks[1].uid
	require.Equal(t, uid, rows[0].(TrackListItem).uid)
	require.Contains(t, ansi.Strip(m.headerBlock()), "Artist: Зима")
	m, _ = m.Update(keyCode(tea.KeySpace))
	m, _ = m.Update(keyCode(tea.KeyEsc))
	rows = m.trackList.VisibleItems()
	require.False(t, rows[0].(TrackListItem).marked)
	require.True(t, rows[1].(TrackListItem).marked)
	filter("летзим")
	require.Empty(t, m.trackList.VisibleItems())
	require.Equal(t, map[string]bool{uid: true}, m.marked)
}

func TestDownloadControlsRespectHiddenSelection(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyText("D"), keyCode(tea.KeyEnter), keyCode(tea.KeySpace)} {
		t.Run(key.String(), func(t *testing.T) {
			m := NewDownloadModel(nil)
			m.downloadDir = t.TempDir()
			m.Resize(36, 12)
			m.AddTracks([]model.Track{
				{ID: "1", Title: "Alpha", Available: true},
				{ID: "2", Title: "Beta", Available: true},
			})
			m, _ = m.Update(keyCode(tea.KeySpace))
			m.trackList.SetFilterText("zzz")
			require.Empty(t, m.trackList.VisibleItems())
			m, _ = m.Update(keyText("s"))
			require.False(t, m.isDownloading)
			m, _ = m.Update(keyCode(tea.KeyTab))
			if key.String() != "D" {
				m, _ = m.Update(keyCode(tea.KeyDown))
				require.Equal(t, viewDownloadButton, m.focusedView)
			}
			view := ansi.Strip(m.render())
			require.Contains(t, view, "D Download selected")
			require.Contains(t, view, "q Quit")
			require.LessOrEqual(t, lipgloss.Width(view), 36)
			require.LessOrEqual(t, lipgloss.Height(view), 12)
			m, cmd := m.Update(key)
			require.NotNil(t, cmd)
			require.True(t, m.isDownloading)
			defer m.cancelSession()
			require.Equal(t, map[string]bool{m.tracksProgress[0].uid: true}, m.sessionSelection)
			require.Equal(t, 1, m.sessionTotal)
		})
	}
}

func TestQueueFilterConcurrentEdit(t *testing.T) {
	for name, edit := range map[string]tea.Msg{"type": keyText("x"), "paste": tea.PasteMsg{Content: "x"}} {
		t.Run(name, func(t *testing.T) {
			m := NewDownloadModel(nil)
			m.Resize(80, 24)
			m.AddTracks([]model.Track{
				{ID: "1", Title: "abc", Available: true},
				{ID: "2", Title: "abxc", Available: true},
			})
			var queries []string
			m.trackList.Filter = func(query string, targets []string) []list.Rank {
				queries = append(queries, query)
				return filterTracks(query, targets)
			}
			// Bubbles batches a cursor command followed by the search.
			search := func(cmd tea.Cmd) tea.Cmd {
				t.Helper()
				batch := cmd().(tea.BatchMsg)
				require.Len(t, batch, 2)
				return batch[1]
			}
			m, _ = m.Update(keyText("/"))
			m, cmd := m.Update(keyText("abc"))
			first := search(cmd)
			m, _ = m.Update(keyCode(tea.KeyLeft))
			require.Empty(t, queries)

			done := make(chan tea.Msg, 1)
			go func() { done <- first() }()
			m, cmd = m.Update(edit)
			late := <-done
			require.Equal(t, []string{"abc"}, queries)
			require.Equal(t, "abxc", m.trackList.FilterValue())
			require.Equal(t, 3, m.trackList.FilterInput.Position())

			current := search(cmd)()
			m, _ = m.Update(current)
			require.Equal(t, []string{"abc", "abxc"}, queries)
			m, _ = m.Update(late)
			require.Len(t, m.trackList.VisibleItems(), 1)
			require.Equal(t, "abxc", m.trackList.SelectedItem().FilterValue())

			m, _ = m.Update(keyCode(tea.KeyEsc))
			m, _ = m.Update(keyText("/"))
			m, _ = m.Update(current)
			require.Len(t, m.trackList.VisibleItems(), 2)
		})
	}
}
