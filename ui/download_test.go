package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func keyText(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Text: text})
}

func keyCode(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code})
}

func TestHeaderKeepsKeycapsWithinWidth(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{{ID: "1", Title: "1️⃣2️⃣" + strings.Repeat("abcdefghijklmnopqrstuvwxyz ", 3), Available: true}})
	m.Resize(36, 12)

	header := m.headerBlock()
	assert.Equal(t, m.trackList.Width(), lipgloss.Width(header))
	assert.Contains(t, ansi.Strip(header), "1️⃣2️⃣")
	assert.Equal(t, 2, lipgloss.Height(header))
}

func addReadyTracks(m *DownloadModel, count int) {
	tracks := make([]model.Track, count)
	for i := range tracks {
		tracks[i] = model.Track{
			ID:         model.FlexibleID(uuid.NewString()),
			Title:      "Track",
			DurationMS: 180000,
			Available:  true,
		}
	}
	m.AddTracks(tracks)
}

// nTracks builds count interchangeable ready tracks.
func nTracks(n int) []model.Track {
	tracks := make([]model.Track, n)
	for i := range tracks {
		tracks[i] = model.Track{
			ID:        model.FlexibleID("1"),
			Title:     "Track",
			Available: true,
		}
	}
	return tracks
}

func TestReset(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadOptions = ya.DownloadOptions{SkipCover: true}
	m.AddTracks([]model.Track{
		{Title: "A", Available: true},
		{Title: "B", Available: true},
	})
	m.focusedView = viewQuitButton
	m.hideDuplicates = true
	m.selectedTrackInfo = "x"
	m.isDownloading = true

	m.trackList, _ = m.trackList.Update(keyText("/"))
	m.trackList, _ = m.trackList.Update(keyText("x"))
	assert.NotEmpty(t, m.trackList.FilterValue())

	m.Reset()

	assert.Equal(t, 0, len(m.tracksProgress))
	assert.False(t, m.isDownloading)
	assert.Equal(t, viewList, m.focusedView)
	assert.False(t, m.hideDuplicates)
	assert.Equal(t, "", m.selectedTrackInfo)
	assert.Equal(t, 0, len(m.trackList.Items()))
	assert.Equal(t, "", m.trackList.FilterValue())
	assert.True(t, m.downloadOptions.SkipCover)
}

func TestNewDownloadModelStoresDownloadOptions(t *testing.T) {
	m := NewDownloadModel(nil, ya.DownloadOptions{SkipCover: true})

	assert.True(t, m.downloadOptions.SkipCover)
}

func TestAddTracks(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := []model.Track{
		{
			ID:        model.FlexibleID(uuid.New().String()),
			Title:     "Track 1",
			Available: true,
		},
		{
			ID:        model.FlexibleID(uuid.New().String()),
			Title:     "Track 2",
			Available: false,
		},
	}

	m.AddTracks(tracks)

	assert.Equal(t, 2, len(m.tracksProgress))
	assert.Equal(t, TrackStatusReady, m.tracksProgress[0].status)
	assert.Equal(t, TrackStatusNotAvailable, m.tracksProgress[1].status)
	assert.Equal(t, 2, m.tracksTotalCount)
	assert.Equal(t, 1, m.downloadableCount)
}

func TestActionFocusWithTabAndShiftTab(t *testing.T) {
	m := NewDownloadModel(nil)
	tab := keyCode(tea.KeyTab)
	prev := tea.KeyPressMsg(tea.Key{Code: tea.KeyTab, Mod: tea.ModShift})
	m, _ = m.Update(tab)
	assert.Equal(t, viewFormatMP3, m.focusedView)
	m, _ = m.Update(tab)
	assert.Equal(t, viewList, m.focusedView)
	for _, want := range []focusable{viewQuitButton, viewBackButton, viewRefreshButton, viewDownloadButton, viewFormatFLAC, viewFormatMP3, viewList} {
		m, _ = m.Update(prev)
		assert.Equal(t, want, m.focusedView)
	}

	m.isDownloading = true
	m, _ = m.Update(tab)
	assert.Equal(t, viewQuitButton, m.focusedView)
	m, _ = m.Update(prev)
	assert.Equal(t, viewList, m.focusedView)
}

func TestAudioFormatSelection(t *testing.T) {
	const mp3, flac = ya.AudioFormatMP3, ya.AudioFormatFLAC
	tests := []struct {
		name        string
		key         tea.KeyPressMsg
		focusedView focusable
		downloading bool
		initial     ya.AudioFormat
		want        ya.AudioFormat
	}{
		{"enter toggles flac control", keyCode(tea.KeyEnter), viewFormatFLAC, false, "", flac},
		{"space toggles mp3 control", keyCode(tea.KeySpace), viewFormatMP3, false, flac, mp3},
		{"enter disabled during download", keyCode(tea.KeyEnter), viewFormatFLAC, true, mp3, mp3},
		{"2 shortcut selects flac while idle", keyText("2"), viewList, false, "", flac},
		{"1 shortcut selects mp3 while idle", keyText("1"), viewList, false, flac, mp3},
		{"2 disabled during download", keyText("2"), viewList, true, mp3, mp3},
		{"space activates flac control", keyCode(tea.KeySpace), viewFormatFLAC, false, "", flac},
		{"enter activates mp3 control", keyCode(tea.KeyEnter), viewFormatMP3, false, flac, mp3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil, ya.DownloadOptions{AudioFormat: tt.initial})
			m.focusedView = tt.focusedView
			m.isDownloading = tt.downloading

			updated, _ := m.Update(tt.key)

			assert.Equal(t, tt.want, updated.downloadOptions.FormatOrDefault())
		})
	}
}

func TestRenderFormatToggleShowsSelectedFormat(t *testing.T) {
	m := NewDownloadModel(nil, ya.DownloadOptions{AudioFormat: ya.AudioFormatFLAC})

	actionBar := renderActionBar(m)
	assert.Contains(t, actionBar, "FORMAT")
	assert.Contains(t, actionBar, "○ MP3")
	assert.Contains(t, actionBar, "● FLAC")
	assert.NotContains(t, actionBar, "[ MP3 ]")
}

func TestFocusedFormatDoesNotLeakNestedANSI(t *testing.T) {
	m := NewDownloadModel(nil, ya.DownloadOptions{AudioFormat: ya.AudioFormatFLAC})
	m.trackList.SetWidth(95)
	m.focusedView = viewFormatFLAC

	actionBar := renderActionBar(m)
	stripped := ansi.Strip(actionBar)

	assert.Contains(t, stripped, "2 ● FLAC")
	assert.NotContains(t, stripped, "[1;38;2;213;183;208m")
}

func TestFocusedControlUsesHighlightWithoutUnderline(t *testing.T) {
	rendered := darkTheme.renderControl("q Quit", true, false, true)

	assert.Contains(t, ansi.Strip(rendered), "q Quit")
	assert.NotContains(t, rendered, "\x1b[4m")
	assert.Contains(t, rendered, "38;2;213;183;208")
}

func TestArrowKeysMoveFocusAcrossActionBar(t *testing.T) {
	tests := []struct {
		name        string
		focus       focusable
		key         tea.KeyPressMsg
		downloading bool
		want        focusable
	}{
		{"right from mp3 control", viewFormatMP3, keyCode(tea.KeyRight), false, viewFormatFLAC},
		{"right from flac control", viewFormatFLAC, keyCode(tea.KeyRight), false, viewDownloadButton},
		{"left from download button", viewDownloadButton, keyCode(tea.KeyLeft), false, viewFormatFLAC},
		{"down from mp3 control", viewFormatMP3, keyCode(tea.KeyDown), false, viewDownloadButton},
		{"up from download button", viewDownloadButton, keyCode(tea.KeyUp), false, viewFormatMP3},
		{"down from flac control", viewFormatFLAC, keyCode(tea.KeyDown), false, viewDownloadButton},
		{"up from quit button", viewQuitButton, keyCode(tea.KeyUp), false, viewFormatFLAC},
		{"down from mp3 falls back to quit while downloading", viewFormatMP3, keyCode(tea.KeyDown), true, viewQuitButton},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil)
			m.focusedView = tt.focus
			m.isDownloading = tt.downloading

			updated, _ := m.Update(tt.key)

			assert.Equal(t, tt.want, updated.focusedView)
		})
	}
}

func TestQuitShortcutQuitsWhenIdle(t *testing.T) {
	idle := NewDownloadModel(nil)
	_, idleCmd := idle.Update(keyText("q"))
	if assert.NotNil(t, idleCmd) {
		assert.IsType(t, tea.QuitMsg{}, idleCmd())
	}
}

// TestQuitRequestsCancelActiveDownloads pins the cancel triple (shutdown
// requested, no quit-after-cancel, no immediate quit command) for both ways of
// requesting a quit during an active download.
func TestQuitRequestsCancelActiveDownloads(t *testing.T) {
	tests := []struct {
		name  string
		key   tea.KeyPressMsg
		focus focusable
	}{
		{"quit shortcut", keyText("q"), viewList},
		{"quit button", keyCode(tea.KeyEnter), viewQuitButton},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(ya.NewClient(utils.NewHttpClient()))
			m.isDownloading = true
			m.focusedView = tt.focus

			updated, cmd := m.Update(tt.key)

			assert.True(t, updated.shutdownRequested)
			assert.False(t, updated.quitAfterCancel)
			assert.Nil(t, cmd)
		})
	}
}

func TestEnterOnTrackListDoesNotActivateAction(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)

	updated, cmd := m.Update(keyCode(tea.KeyEnter))
	assert.False(t, updated.isDownloading)
	assert.Equal(t, viewList, updated.focusedView)
	assert.Nil(t, cmd)
}

func TestEnterWhileFilteringOnlyAppliesTheFilter(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)

	updated, _ := m.Update(keyText("/"))
	assert.Equal(t, list.Filtering, updated.trackList.FilterState())
	updated, _ = updated.Update(keyText("x"))

	updated, _ = updated.Update(keyCode(tea.KeyEnter))
	assert.False(t, updated.isDownloading)
	assert.Equal(t, list.FilterApplied, updated.trackList.FilterState())
}

func TestDisabledPrimaryShortcutsKeepFocusOnTrackList(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 20)
	m.Resize(64, 12)
	m.isDownloading = true
	m, _ = m.Update(keyCode(tea.KeyPgDown))
	assert.Equal(t, 1, m.trackList.Paginator.Page)

	for _, shortcut := range []string{"D", "b"} {
		updated, _ := m.Update(keyText(shortcut))
		assert.Equal(t, viewList, updated.focusedView)
		assert.Equal(t, 1, updated.trackList.Paginator.Page, shortcut)
	}

	updated, _ := m.Update(keyCode(tea.KeyEnter))
	assert.Equal(t, viewList, updated.focusedView)
}

func TestWindowResizeSetsTrackListDimensions(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		wantWidth     int
		wantHeight    int
	}{
		{"shrinks to available height", 100, 30, 96, 24},
		{"keeps minimum height", 30, 12, 30, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil)

			updated, _ := m.Update(tea.WindowSizeMsg{Width: tt.width, Height: tt.height})

			assert.Equal(t, tt.wantWidth, updated.trackList.Width())
			assert.Equal(t, tt.wantHeight, updated.trackList.Height())
			assert.Equal(t, tt.wantWidth, updated.progress.Width())
		})
	}
}

func TestWindowResizeKeepsRenderedDownloadWithinWindowHeight(t *testing.T) {
	for _, tt := range []struct {
		name  string
		focus focusable
	}{
		{"track list focused", viewList},
		{"download button focused", viewDownloadButton},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil)
			addReadyTracks(&m, 40)
			m.focusedView = tt.focus

			updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			assert.LessOrEqual(t, lipgloss.Height(updated.render()), 30)
		})
	}
}

func TestWindowResizeRendersTrackListAcrossWindowWidth(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 40)

	m.tracksProgress[0].status = TrackStatusAlreadyExists
	m.tracksProgress[1].status = TrackStatusDownloaded
	m.tracksProgress[1].format = "FLAC"
	m.tracksProgress[2].status = TrackStatusDownloaded
	m.tracksProgress[2].format = "MP3"
	m.updateTrackList()

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	assert.Equal(t, 100, lipgloss.Width(updated.renderTrackList()))
}

func TestTrackListHeightStaysConstantAcrossStatuses(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 9)
	m.isDownloading = true
	m.Resize(100, 30)

	expectedHeight := m.trackList.Height()
	updates := []struct {
		status    TrackStatus
		completed bool
		format    string
	}{
		{status: TrackStatusDownloading},
		{status: TrackStatusDownloaded, completed: true, format: "MP3"},
		{status: TrackStatusAlreadyExists, completed: true},
	}

	for i, update := range updates {
		updated, _ := m.Update(DownloadProgressUpdateMsg{
			progress: TrackProgress{
				uid:    m.tracksProgress[i].uid,
				status: update.status,
				format: update.format,
			},
			completed: update.completed,
		})
		m = updated

		assert.Equal(t, expectedHeight, m.trackList.Height(), update.status.String())
		assert.Equal(t, m.availableTrackListHeight(), m.trackList.Height(), update.status.String())
	}
}

func TestStartingDownloadReflowsTrackList(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)
	m.Resize(100, 30)
	m.trackList.SetHeight(1)
	m.focusedView = viewDownloadButton

	updated, _ := m.activateFocusedControl()

	assert.True(t, updated.isDownloading)
	assert.Equal(t, updated.availableTrackListHeight(), updated.trackList.Height())
}

func TestActionBarRendersCommandHelp(t *testing.T) {
	m := NewDownloadModel(nil)
	m.trackList.SetWidth(200)
	m.focusedView = viewDownloadButton

	actionBar := renderActionBar(m)
	plain := ansi.Strip(actionBar)

	assert.NotContains(t, plain, "space mark")
	assert.Contains(t, plain, "esc tracks")
	assert.Contains(t, plain, "select action")
	assert.Contains(t, plain, "D Download all")
	assert.Contains(t, plain, "? help")
	assert.NotContains(t, plain, "select/download")
	assert.NotContains(t, plain, "[ Download all ]")

	m.focusedView = viewList
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "duplicates")
}

func TestDownloadAllShortcutUsesUppercaseD(t *testing.T) {
	m := NewDownloadModel(nil)
	m.trackList.SetWidth(200)

	assert.Equal(t, []string{"D"}, downloadKeys.Download.Keys())
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "D Download all")

	updated, cmd := m.Update(keyText("D"))
	assert.True(t, updated.isDownloading)
	assert.NotNil(t, cmd)

	idle := NewDownloadModel(nil)
	idle, _ = idle.Update(keyText("d"))
	assert.False(t, idle.isDownloading)
}

func TestHelpToggleExpandsAndCollapsesCommandHelp(t *testing.T) {
	m := NewDownloadModel(nil)
	before := m.render()

	updated, _ := m.Update(keyText("?"))
	assert.True(t, updated.help.ShowAll)
	assert.Contains(t, ansi.Strip(updated.render()), "Keyboard shortcuts")

	updated, _ = updated.Update(keyText("?"))
	assert.False(t, updated.help.ShowAll)
	assert.Equal(t, before, updated.render())
}

func TestActionBarFitsNarrowTerminalWidth(t *testing.T) {
	m := NewDownloadModel(nil)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 50, Height: 18})
	queueWidth := updated.trackList.Width() + updated.trackListStyle().GetHorizontalFrameSize()

	for _, line := range strings.Split(ansi.Strip(renderActionBar(updated)), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), queueWidth)
	}
}

func TestActionBarMatchesQueueFrameAndKeepsQuitTogether(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)
	m.trackList.SetWidth(95)

	actionBar := renderActionBar(m)
	plainActionBar := ansi.Strip(actionBar)
	queueWidth := lipgloss.Width(m.renderTrackList())

	assert.Equal(t, queueWidth, lipgloss.Width(actionBar))
	for _, line := range strings.Split(plainActionBar, "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), queueWidth)
		if strings.Contains(line, "ACTIONS") {
			assert.Contains(t, line, "q Quit")
		}
	}

	assert.NotContains(t, plainActionBar, "┌")
	assert.NotContains(t, plainActionBar, "╭")
}

func TestTabFocusDoesNotChangeTrackListHeight(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 40)

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	listHeight := updated.trackList.Height()

	updated, _ = updated.Update(keyCode(tea.KeyTab))

	assert.NotEqual(t, viewList, updated.focusedView)
	assert.Equal(t, listHeight, updated.trackList.Height())
	assert.LessOrEqual(t, lipgloss.Height(updated.render()), 30)

	updated, _ = updated.Update(keyCode(tea.KeyTab))
	assert.Equal(t, viewList, updated.focusedView)
}

func TestResetState(t *testing.T) {
	m := NewDownloadModel(nil)
	m.tracksProgress = []*TrackProgress{
		{status: TrackStatusDownloaded},
		{status: TrackStatusAlreadyExists},
		{status: TrackStatusError},
		{status: TrackStatusDuplicate},
		{status: TrackStatusNotAvailable},
	}

	m.resetState()

	assert.Equal(t, TrackStatusReady, m.tracksProgress[0].status)
	assert.Equal(t, TrackStatusReady, m.tracksProgress[1].status)
	assert.Equal(t, TrackStatusReady, m.tracksProgress[2].status)
	assert.Equal(t, TrackStatusDuplicate, m.tracksProgress[3].status)
	assert.Equal(t, TrackStatusNotAvailable, m.tracksProgress[4].status)
	assert.Equal(t, 5, m.tracksTotalCount)
	assert.Equal(t, 3, m.downloadableCount)
	assert.Equal(t, 0, m.downloadedCount)
	assert.Equal(t, 0, m.sessionCompletedCount)
}

func TestSessionProgressExcludesPriorDownloads(t *testing.T) {
	m := NewDownloadModel(nil)
	groups := []struct {
		prefix string
		status TrackStatus
	}{
		{"downloaded", TrackStatusDownloaded},
		{"ready", TrackStatusReady},
	}
	for _, group := range groups {
		for i := 0; i < 5; i++ {
			m.tracksProgress = append(m.tracksProgress, &TrackProgress{
				uid:    fmt.Sprintf("%s-%d", group.prefix, i),
				status: group.status,
			})
		}
	}

	m.resetState()

	assert.Equal(t, 10, m.downloadableCount)
	assert.InDelta(t, 0.0, m.sessionProgress(), 0.0001)

	for _, group := range groups {
		for i := 0; i < 5; i++ {
			updated, _ := m.Update(DownloadProgressUpdateMsg{
				progress:  TrackProgress{uid: fmt.Sprintf("%s-%d", group.prefix, i), status: TrackStatusDownloaded},
				completed: true,
			})
			m = updated
		}
	}

	assert.InDelta(t, 1.0, m.sessionProgress(), 0.0001)
}

func TestStartDownloadSessionRequeuesCompletedTracksAfterReset(t *testing.T) {
	m := NewDownloadModel(nil)
	m.tracksProgress = []*TrackProgress{
		{uid: "downloaded", track: &model.Track{ID: model.FlexibleID("1"), Title: "Downloaded"}, status: TrackStatusDownloaded},
		{uid: "exists", track: &model.Track{ID: model.FlexibleID("2"), Title: "Exists"}, status: TrackStatusAlreadyExists},
		{uid: "ready", track: &model.Track{ID: model.FlexibleID("3"), Title: "Ready"}, status: TrackStatusReady},
	}

	m.resetState()
	assert.Equal(t, 3, m.downloadableCount)

	session := newTestSession(t, &fakeDownloadClient{filename: "song.mp3"}, utils.NewDiscardDownloadLogger())
	events := collectEvents(session.Run(snapshotTracks(m.tracksProgress)))

	for _, event := range events {
		updated, _ := m.Update(DownloadProgressUpdateMsg{
			progress:  event.Progress,
			completed: event.Completed,
		})
		m = updated
	}

	assert.Equal(t, 6, len(events))
	assert.Equal(t, TrackStatusDownloaded, m.tracksProgress[0].status)
	assert.Equal(t, TrackStatusDownloaded, m.tracksProgress[1].status)
	assert.Equal(t, TrackStatusDownloaded, m.tracksProgress[2].status)
	assert.Equal(t, "song.mp3", m.tracksProgress[2].filename)
}

func TestSkipDownloadReason(t *testing.T) {
	testCases := []struct {
		status TrackStatus
		reason string
	}{
		{TrackStatusDownloading, "already_downloading"},
		{TrackStatusDuplicate, "duplicate"},
		{TrackStatusNotAvailable, "not_available"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.reason, func(t *testing.T) {
			reason, shouldSkip := skipDownloadReason(testCase.status)
			assert.True(t, shouldSkip)
			assert.Equal(t, testCase.reason, reason)
		})
	}

	for _, status := range []TrackStatus{TrackStatusDownloaded, TrackStatusAlreadyExists, TrackStatusReady, TrackStatusError} {
		t.Run(status.String(), func(t *testing.T) {
			_, shouldSkip := skipDownloadReason(status)
			assert.False(t, shouldSkip)
		})
	}
}

func TestUpdateTrackList(t *testing.T) {
	m := NewDownloadModel(nil)
	m.tracksProgress = []*TrackProgress{
		{status: TrackStatusReady},
		{status: TrackStatusDuplicate},
	}

	m.updateTrackList()
	assert.Equal(t, 2, len(m.trackList.Items()))

	m.hideDuplicates = true
	m.updateTrackList()
	assert.Equal(t, 1, len(m.trackList.Items()))
}

func TestGetTrackInfo(t *testing.T) {
	tests := []struct {
		name     string
		errMsg   string
		filename string
		want     string
	}{
		{"downloaded filename", "", "test.mp3", "Downloaded: test.mp3"},
		{"error message", "Download failed", "test.mp3", "Download failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil)
			uid := uuid.New().String()
			m.tracksProgress = []*TrackProgress{
				{
					uid:      uid,
					track:    &model.Track{Title: "Test Track"},
					filename: tt.filename,
					status:   TrackStatusDownloaded,
					errMsg:   tt.errMsg,
				},
			}

			assert.Equal(t, tt.want, m.getTrackInfo(uid))
		})
	}
}

func TestDownloadFormatFromFilename(t *testing.T) {
	assert.Equal(t, "FLAC", downloadFormatFromFilename("Artist - Song.flac"))
	assert.Equal(t, "FLAC", downloadFormatFromFilename("Artist - Song.FLAC"))
	assert.Equal(t, "M4A", downloadFormatFromFilename("Artist - Song.m4a"))
	assert.Equal(t, "M4A", downloadFormatFromFilename("Artist - Song.MP4"))
	assert.Equal(t, "MP3", downloadFormatFromFilename("Artist - Song.mp3"))
	assert.Equal(t, "MP3", downloadFormatFromFilename(""))
}

func TestCountStatus(t *testing.T) {
	tracks := []*TrackProgress{
		{status: TrackStatusReady},
		{status: TrackStatusReady},
		{status: TrackStatusError},
		{status: TrackStatusDownloaded},
	}

	assert.Equal(t, 2, countStatus(tracks, TrackStatusReady))
	assert.Equal(t, 1, countStatus(tracks, TrackStatusError))
	assert.Equal(t, 1, countStatus(tracks, TrackStatusDownloaded))
	assert.Equal(t, 0, countStatus(tracks, TrackStatusDuplicate))
}

func TestQueueHeaderAdaptsStatsToWidth(t *testing.T) {
	tests := []struct {
		name     string
		options  ya.DownloadOptions
		width    int
		total    int
		ready    int
		done     int
		errs     int
		contains []string
	}{
		{"verbose stats", ya.DownloadOptions{AudioFormat: ya.AudioFormatFLAC}, 100, 10, 8, 5, 2,
			[]string{"yamdl", "DOWNLOAD QUEUE", "10 total", "8 ready", "5 files", "2 errors", "[ FLAC ]"}},
		{"compact stats", ya.DownloadOptions{}, 40, 120, 80, 35, 5,
			[]string{"Q", "120t/80r/35f/5e"}},
		{"truncated stats", ya.DownloadOptions{}, 40, 1000, 1000, 1000, 1000,
			[]string{"yamdl"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewDownloadModel(nil, tt.options)
			m.trackList.SetWidth(tt.width)
			m.tracksTotalCount = tt.total
			m.downloadableCount = tt.ready
			m.downloadedCount = tt.done
			m.errorCount = tt.errs

			header := ansi.Strip(m.renderQueueHeader())

			assert.LessOrEqual(t, lipgloss.Width(header), tt.width)
			for _, want := range tt.contains {
				assert.Contains(t, header, want)
			}
		})
	}
}

func TestSortTracksByTitle(t *testing.T) {
	tracks := []*TrackProgress{
		{track: &model.Track{Title: "C"}},
		{track: &model.Track{Title: "A"}},
		{track: &model.Track{Title: "B"}},
	}

	sortTracksByTitle(tracks)

	assert.Equal(t, "A", tracks[0].track.Title)
	assert.Equal(t, "B", tracks[1].track.Title)
	assert.Equal(t, "C", tracks[2].track.Title)
}

func TestFindDuplicates(t *testing.T) {
	artists := []model.Artist{{Name: "A"}, {Name: "B"}}
	rows := []struct {
		track model.Track
		want  TrackStatus
	}{
		{model.Track{ID: "1", Title: "Song", Artists: artists, DurationMS: 180000}, TrackStatusReady},
		{model.Track{ID: "2", Title: "Song", Artists: artists, DurationMS: 182000}, TrackStatusDuplicate},
		// The preceding duplicate contributes neither its ID nor its duration.
		{model.Track{ID: "2", Title: "Song", Artists: artists, DurationMS: 182001}, TrackStatusReady},
		{model.Track{ID: "3", Title: "Song", Artists: artists, DurationMS: 178000}, TrackStatusDuplicate},
		{model.Track{ID: "4", Title: "Song", Artists: artists, DurationMS: 184001}, TrackStatusDuplicate},
		{model.Track{ID: "5", Title: "Song", Artists: artists, DurationMS: 177999}, TrackStatusReady},
		{model.Track{ID: "6", Title: "Song", Artists: artists, DurationMS: 180000, Version: "Live"}, TrackStatusReady},
		{model.Track{ID: "7", Title: "Song", Artists: []model.Artist{artists[1], artists[0]}, DurationMS: 180000}, TrackStatusReady},
		{model.Track{ID: "10", Title: "Song", Artists: []model.Artist{{Name: "A, B"}}, DurationMS: 180000}, TrackStatusReady},
		{model.Track{ID: "8", Title: "Song", Artists: artists}, TrackStatusReady},
		{model.Track{ID: "9", Title: "Song", Artists: artists}, TrackStatusReady},
		{model.Track{ID: "1", Title: "Other"}, TrackStatusDuplicate},
		{model.Track{Title: "Short", DurationMS: -1}, TrackStatusReady},
		{model.Track{Title: "Short", DurationMS: 1000}, TrackStatusReady},
		{model.Track{Title: "Short"}, TrackStatusReady},
	}
	tracks := make([]*TrackProgress, len(rows))
	for i := range rows {
		tracks[i] = &TrackProgress{track: &rows[i].track}
	}
	findDuplicates(tracks)
	for i, row := range rows {
		assert.Equal(t, row.want, tracks[i].status, "source row %d", i)
	}
}

func TestDownloadProgressUpdateAppliesWorkerSnapshot(t *testing.T) {
	m := NewDownloadModel(nil)
	track := &model.Track{ID: model.FlexibleID("1"), Title: "Song"}
	m.tracksProgress = []*TrackProgress{{uid: "track-1", track: track, status: TrackStatusReady}}
	m.tracksTotalCount = 1
	m.downloadableCount = 1

	updated, _ := m.Update(DownloadProgressUpdateMsg{
		progress:  TrackProgress{uid: "track-1", track: track, status: TrackStatusDownloaded, filename: "song.mp3", format: "MP3"},
		completed: true,
	})

	assert.Equal(t, TrackStatusDownloaded, updated.tracksProgress[0].status)
	assert.Equal(t, "song.mp3", updated.tracksProgress[0].filename)
	assert.Equal(t, 1, updated.downloadedCount)
}

func TestDownloadProgressUpdateIgnoresUnknownWorkerSnapshot(t *testing.T) {
	m := NewDownloadModel(nil)
	track := &model.Track{ID: model.FlexibleID("1"), Title: "Song"}
	m.tracksProgress = []*TrackProgress{{uid: "track-1", track: track, status: TrackStatusReady}}
	m.downloadedCount = 3

	updated, _ := m.Update(DownloadProgressUpdateMsg{
		progress:  TrackProgress{uid: "unknown", track: track, status: TrackStatusDownloaded, filename: "song.mp3", format: "MP3"},
		completed: true,
	})

	assert.Equal(t, 3, updated.downloadedCount)
	assert.Equal(t, []*TrackProgress{{uid: "track-1", track: track, status: TrackStatusReady}}, updated.tracksProgress)
}

func TestDownloadEndDoesNotQuitAfterCancelButtonRequest(t *testing.T) {
	m := NewDownloadModel(nil)
	m.isDownloading = true
	m.shutdownRequested = true

	updated, cmd := m.Update(DownloadEndMsg{})

	assert.False(t, updated.isDownloading)
	assert.False(t, updated.shutdownRequested)
	assert.Nil(t, cmd)
}

func TestDownloadEndReflowsTrackList(t *testing.T) {
	m := NewDownloadModel(nil)
	m.isDownloading = true
	m.Resize(100, 30)
	m.trackList.SetHeight(1)

	updated, _ := m.Update(DownloadEndMsg{})

	assert.False(t, updated.isDownloading)
	assert.Equal(t, updated.availableTrackListHeight(), updated.trackList.Height())
}

func TestDownloadEndRestoresCanceledTracksToReady(t *testing.T) {
	m := NewDownloadModel(nil)
	m.isDownloading = true
	m.shutdownRequested = true
	m.sessionCompletedCount = 4
	m.tracksProgress = []*TrackProgress{
		{status: TrackStatusDownloaded, filename: "done.mp3"},
		{status: TrackStatusAlreadyExists, filename: "exists.mp3"},
		{status: TrackStatusError, errMsg: "context canceled"},
		{status: TrackStatusDownloading},
	}

	updated, _ := m.Update(DownloadEndMsg{})

	assert.Equal(t, TrackStatusDownloaded, updated.tracksProgress[0].status)
	assert.Equal(t, TrackStatusAlreadyExists, updated.tracksProgress[1].status)
	assert.Equal(t, TrackStatusReady, updated.tracksProgress[2].status)
	assert.Empty(t, updated.tracksProgress[2].errMsg)
	assert.Equal(t, TrackStatusReady, updated.tracksProgress[3].status)
	assert.Equal(t, 2, updated.downloadedCount)
	assert.Equal(t, 2, updated.downloadableCount)
	assert.Equal(t, 0, updated.sessionCompletedCount)
	assert.InDelta(t, 0.0, updated.sessionProgress(), 0.0001)
	assert.Equal(t, 0, updated.errorCount)
}

func TestDownloadEndQuitsAfterShutdownRequest(t *testing.T) {
	m := NewDownloadModel(nil)
	m.isDownloading = true
	m.shutdownRequested = true
	m.quitAfterCancel = true

	updated, cmd := m.Update(DownloadEndMsg{})

	assert.False(t, updated.isDownloading)
	if assert.NotNil(t, cmd) {
		assert.IsType(t, tea.QuitMsg{}, cmd())
	}
}

func TestDownloadModelDirectoryError(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "not_a_dir")
	assert.NoError(t, err)
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	m := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, tmpFile.Name()).downloadModel
	m.focusedView = viewDownloadButton
	updated, cmd := m.activateFocusedControl()

	assert.False(t, updated.isDownloading)
	assert.Nil(t, cmd)
	assert.NotEmpty(t, updated.errorMsg)
	assert.Contains(t, ansi.Strip(updated.headerBlock()), "Directory error: output path is not a directory")
}

func TestWrapToLinesKeepsWordsAndLimitsLines(t *testing.T) {
	assert.Equal(t, "one two\nthree", wrapToLines("one two three", 8, 3))
	assert.Equal(t, "one two\nthree…", wrapToLines("one two three four five", 8, 2))
	assert.Equal(t, "short", wrapToLines("short", 0, 1))
}
