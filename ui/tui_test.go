package ui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDebugLogOmitsTokenValues(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DEBUG", "1")
	m := StartUi(nil)
	m.Update(TokenReadFromFileMsg{Token: "TOKEN_FROM_FILE"})
	m.Update(TokenCorrectMsg{token: "TOKEN_FROM_INPUT", uid: 1})

	data, err := os.ReadFile(utils.DefaultDebugLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "TokenReadFromFileMsg")
	assert.Contains(t, string(data), "TokenCorrectMsg")
	if strings.Contains(string(data), "TOKEN_") {
		t.Fatal("debug log contains a token value")
	}
}

func TestDelayedPasteStaysInOriginalField(t *testing.T) {
	m := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(Model)
		return cmd
	}
	paste := func(text string) tea.Cmd {
		next, cmd := m.update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}, func() tea.Msg {
			return tea.PasteMsg{Content: text}
		})
		m = next.(Model)
		require.NotNil(t, cmd)
		return cmd
	}
	send(TokenReadFromFileMsg{})
	token := paste("TOKEN")
	send(keyCode(tea.KeyEnter))
	send(TokenOkMsg{})
	send(token())
	require.Empty(t, m.sourceModel.urlInput.Value())
	send(keyCode(tea.KeyEsc))
	require.False(t, m.sourceModel.urlInput.Focused())
	fromNavigation := paste("q")
	require.True(t, m.sourceModel.urlInput.Focused())
	send(fromNavigation())
	require.Equal(t, "q", m.sourceModel.urlInput.Value())
	send(keyCode(tea.KeyBackspace))
	staleURL := paste("old link")
	send(keyCode(tea.KeyEsc))
	send(keyCode(tea.KeyEnter))
	send(staleURL())
	require.Empty(t, m.sourceModel.urlInput.Value())

	c := &m.sourceModel.collection
	c.uid = 42
	c.playlists = []collectionPlaylist{{title: "Mix"}}
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	url := paste("draft")
	send(toggle)
	send(keyText("/"))
	send(toggle)
	send(url())
	require.Empty(t, m.sourceModel.urlInput.Value())
	send(toggle)
	require.Empty(t, c.filter.Value())
	filter := paste("mix")
	second := paste("!")
	send(filter())
	send(second())
	require.Equal(t, "mix!", c.filter.Value())
	late := paste("late")
	send(toggle)
	send(late())
	require.Empty(t, m.sourceModel.urlInput.Value())
	send(toggle)
	require.Equal(t, "mix!", c.filter.Value())
	stale := paste("old")
	send(keyCode(tea.KeyEsc))
	send(keyText("/"))
	send(tea.PasteMsg{Content: "new"})
	send(stale())
	require.Equal(t, "new", c.filter.Value())

	m.initState = UiStateDownloading
	addReadyTracks(&m.downloadModel, 1)
	send(keyText("/"))
	stale = paste("old")
	send(keyCode(tea.KeyEsc))
	send(keyText("/"))
	send(keyText("x"))
	send(stale())
	require.Equal(t, "x", m.downloadModel.trackList.FilterValue())
}

func TestTokenEntryAndSavePromptHideToken(t *testing.T) {
	m := NewTokenModel(nil)
	m, _ = m.Update(TokenReadFromFileMsg{Err: os.ErrNotExist})
	m.inputField.SetValue("TOKEN")
	assert.NotContains(t, ansi.Strip(m.inputField.View()), "TOKEN")

	m, _ = m.Update(keyCode(tea.KeyEnter))
	assert.True(t, m.isCheckingToken)
	m, _ = m.Update(TokenCorrectMsg{token: "TOKEN", uid: 1})
	assert.True(t, m.confirmSave)
	assert.NotContains(t, ansi.Strip(m.render()), "TOKEN")
	m, cmd := m.Update(keyText("n"))
	assert.False(t, m.confirmSave)
	require.NotNil(t, cmd)
	assert.IsType(t, TokenOkMsg{}, cmd())
}

func TestTokenSaveFailureAllowsRetryOrSkip(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(utils.TokenFileName, 0700))
	m := NewTokenModel(nil)
	m, _ = m.Update(TokenReadFromFileMsg{Err: os.ErrNotExist})
	m.inputField.SetValue("TOKEN")
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m, _ = m.Update(TokenCorrectMsg{token: "TOKEN", uid: 1})
	m, save := m.Update(keyText("y"))
	require.NotNil(t, save)
	m, _ = m.Update(save())
	assert.Contains(t, m.render(), "Failed to save token")
	assert.NotContains(t, m.render(), "TOKEN")
	_, skip := m.Update(keyText("n"))
	require.NotNil(t, skip)
	assert.IsType(t, TokenOkMsg{}, skip())
	require.NoError(t, os.Remove(utils.TokenFileName))
	_, retry := m.Update(keyText("y"))
	require.NotNil(t, retry)
	assert.IsType(t, TokenOkMsg{}, retry())
}

func TestLateTokenOkIgnoredAfterAuthentication(t *testing.T) {
	for _, state := range []UiState{UiStateSelectSource, UiStateDownloading} {
		m := StartUi(nil)
		m.initState = state
		updated, cmd := m.Update(TokenOkMsg{})
		assert.Equal(t, state, updated.(Model).initState)
		assert.Nil(t, cmd)
	}
}

func TestShutdownRequestedMsgCancelsDownloadsBeforeQuit(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	model := StartUi(client)
	model.initState = UiStateDownloading
	model.downloadModel.isDownloading = true
	assert.Nil(t, model.View().ProgressBar)
	model.downloadModel.sessionTotal = 1
	assert.NotNil(t, model.View().ProgressBar)

	updatedModel, cmd := model.Update(ShutdownRequestedMsg{Reason: "signal_sigterm"})
	updated := updatedModel.(Model)

	assert.True(t, updated.downloadModel.shutdownRequested)
	assert.True(t, updated.downloadModel.quitAfterCancel)
	assert.Nil(t, updated.View().ProgressBar)
	assert.Nil(t, cmd)
}

func TestShutdownDuringCancellationWaitsForSessionEnd(t *testing.T) {
	for _, exit := range []tea.Msg{
		tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl},
		ShutdownRequestedMsg{Reason: "signal_sigterm"},
	} {
		m := StartUi(nil)
		m.initState = UiStateDownloading
		m.downloadModel.client = nil
		m.downloadModel.isDownloading = true
		root, cmd := m.Update(keyText("q"))
		require.Nil(t, cmd)
		root, cmd = root.Update(exit)
		require.Nil(t, cmd)
		root, cmd = root.Update(keyText("q"))
		require.Nil(t, cmd)
		_, cmd = root.Update(DownloadEndMsg{})
		require.NotNil(t, cmd, "%T", exit)
		require.IsType(t, tea.QuitMsg{}, cmd())
	}
}

func TestTerminalProgressFollowsOnlyCurrentSession(t *testing.T) {
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	root.initState = UiStateDownloading
	d := &root.downloadModel
	d.AddTracks([]model.Track{
		{ID: "1", Title: "One", Available: true},
		{ID: "2", Title: "Two", Available: true},
	})
	d.client = retryClient{download: func(model.Track, string, ya.DownloadOptions) (string, error) {
		return "", errors.New("failed")
	}}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	require.Nil(t, root.View().ProgressBar)
	var stale []tea.Msg
	for cmd := update(keyText("D")); cmd != nil; {
		msg := cmd()
		stale = append(stale, msg)
		cmd = update(msg)
	}
	require.Equal(t, 2, d.errorCount)
	require.Nil(t, root.View().ProgressBar)

	d.client = selectionClient{}
	cmd := update(keyText("r"))
	require.NotNil(t, cmd)
	for _, msg := range stale {
		require.Nil(t, update(msg))
	}
	require.Equal(t, tea.NewProgressBar(tea.ProgressBarDefault, 0), root.View().ProgressBar)
	for cmd != nil {
		cmd = update(cmd())
		if d.sessionCompletedCount == 1 {
			require.Equal(t, tea.NewProgressBar(tea.ProgressBarDefault, 50), root.View().ProgressBar)
		}
	}
	require.Equal(t, 2, d.sessionSavedCount)
	require.Nil(t, root.View().ProgressBar)

	cmd = update(keyText("R"))
	update(cmd())
	cmd = update(keyText("D"))
	require.NotNil(t, root.View().ProgressBar)
	update(keyText("q"))
	require.Nil(t, root.View().ProgressBar)
	for cmd != nil {
		cmd = update(cmd())
		require.Nil(t, root.View().ProgressBar)
	}
	back := update(keyText("b"))
	require.NotNil(t, back)
	update(back())
	require.Equal(t, UiStateSelectSource, root.initState)
	require.Nil(t, root.View().ProgressBar)
}

func TestDelayedBackSurvivesFileRefresh(t *testing.T) {
	m := StartUi(nil)
	m.prepareSourceRead()
	model, _ := m.Update(sourceOpenMsg{read: m.sourceModel.opening, result: source.Result{Tracks: []model.Track{
		{ID: "1", Title: "One", Available: true},
	}}})
	model, back := model.Update(keyText("b"))
	require.NotNil(t, back)
	model, _ = model.Update(keyText("R"))
	model, _ = model.Update(back())
	require.Equal(t, UiStateSelectSource, model.(Model).initState)
}

func TestDelayedBackCannotResetNewDownloadSession(t *testing.T) {
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	root.downloadModel.client = selectionClient{}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	root.prepareSourceRead()
	check := update(sourceOpenMsg{read: root.sourceModel.opening, result: source.Result{Tracks: []model.Track{
		{ID: "1", Title: "One", Available: true},
		{ID: "2", Title: "Two", Available: true},
	}}})
	update(check())
	back := update(keyText("b"))
	require.NotNil(t, back)
	start := update(keyText("D"))
	require.NotNil(t, start)
	delayed := back()
	update(delayed)
	require.Equal(t, UiStateDownloading, root.initState)
	require.True(t, root.downloadModel.isDownloading)
	for cmd := start; cmd != nil; {
		cmd = update(cmd())
	}
	require.False(t, root.downloadModel.isDownloading)
	update(delayed)
	require.Equal(t, UiStateDownloading, root.initState)
	require.Equal(t, 2, root.downloadModel.sessionSavedCount)
}

func TestShutdownRequestedMsgQuitsImmediatelyWhenIdle(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	model := StartUi(client)

	_, cmd := model.Update(ShutdownRequestedMsg{Reason: "signal_sigterm"})

	if assert.NotNil(t, cmd) {
		assert.IsType(t, tea.QuitMsg{}, cmd())
	}
}

func TestStartUiPassesDownloadOptions(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	model := StartUi(client, ya.DownloadOptions{SkipCover: true, AudioFormat: ya.AudioFormatFLAC})

	assert.True(t, model.downloadModel.downloadOptions.SkipCover)
	assert.Equal(t, ya.AudioFormatFLAC, model.downloadModel.downloadOptions.FormatOrDefault())
}

func TestInputScreensUseSharedBrandHeader(t *testing.T) {
	const logo = "█▄█ █▀█ █▄ ▄█ █▀▄ █\n █  █▀█ █ ▀ █ █▄▀ █▄▄"
	for _, palette := range []*theme{darkTheme, lightTheme} {
		token := NewTokenModel(nil)
		token.setTheme(palette)
		source := NewSourceModel(nil)
		source.setTheme(palette)
		for title, view := range map[string]string{
			"Connect to Yandex Music":   token.render(),
			"Paste a Yandex Music link": source.render(),
		} {
			plain := ansi.Strip(view)
			lines := strings.Split(plain, "\n")
			for row, expected := range strings.Split(logo, "\n") {
				require.Greater(t, len(lines), row)
				assert.True(t, strings.HasPrefix(lines[row], expected))
			}
			assert.NotContains(t, plain, "yamdl")
			assert.Equal(t, 1, strings.Count(plain, title))
		}
	}
	assert.NotEqual(t, darkTheme.logo, lightTheme.logo)
}

func TestWindowSizeMsgIsStoredAndAppliedToChildModels(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateDownloading

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	updated := updatedModel.(Model)

	assert.Equal(t, 120, updated.windowWidth)
	assert.Equal(t, 40, updated.windowHeight)
	assert.Equal(t, 113, updated.tokenModel.inputField.Width())
	assert.Equal(t, 115, updated.sourceModel.urlInput.Width())
	assert.Equal(t, 116, updated.downloadModel.trackList.Width())
	assert.Equal(t, 116, updated.downloadModel.progress.Width())
	assert.Equal(t, 40, updated.downloadModel.windowHeight)
}

func TestSourceSubmitAppliesStoredWindowSizeToDownloadModel(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateSelectSource
	m.windowWidth = 100
	m.windowHeight = 30

	m.prepareSourceRead()
	updatedModel, _ := m.Update(sourceOpenMsg{read: m.sourceModel.opening, result: source.Result{
		Tracks: []model.Track{{
			ID:        model.FlexibleID("1"),
			Title:     "Track",
			Available: true,
		}},
	}})
	updated := updatedModel.(Model)

	assert.Equal(t, UiStateDownloading, updated.initState)
	assert.Equal(t, 96, updated.downloadModel.trackList.Width())
	assert.Equal(t, 24, updated.downloadModel.trackList.Height())
	assert.Equal(t, 96, updated.downloadModel.progress.Width())
}

func TestDownloadViewFitsInsideStoredWindowHeight(t *testing.T) {
	m := StartUi(nil)

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	updated := updatedModel.(Model)
	updated.initState = UiStateSelectSource

	updated.prepareSourceRead()
	updatedModel, _ = updated.Update(sourceOpenMsg{read: updated.sourceModel.opening, result: source.Result{
		Tracks: nTracks(40),
	}})
	updated = updatedModel.(Model)

	assert.LessOrEqual(t, lipgloss.Height(updated.View().Content), 30)
}

// TestEnteringSourceViewAppliesStoredWindowSize pins that both ways of
// entering the source screen size its URL input from the stored window size.
func TestEnteringSourceViewAppliesStoredWindowSize(t *testing.T) {
	tests := []struct {
		name  string
		state UiState
		msg   tea.Msg
	}{
		{"token ok", UiStateTokenInput, TokenOkMsg{}},
		{"back to url", UiStateDownloading, BackToURLMsg{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := StartUi(nil)
			m.initState = tt.state
			m.windowWidth = 100
			m.windowHeight = 30

			updatedModel, _ := m.Update(tt.msg)
			updated := updatedModel.(Model)

			assert.Equal(t, UiStateSelectSource, updated.initState)
			assert.Equal(t, 95, updated.sourceModel.urlInput.Width())
		})
	}
}

// TestInputResizeFollowsWindowWidth covers the token and source input fields:
// they expand with the window and never drop below the minimum input width.
func TestInputResizeFollowsWindowWidth(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		want          int
	}{
		{"expands to window width", 120, 40, 115},
		{"keeps minimum input width", 10, 40, minInputWidth},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := NewTokenModel(nil)
			token.Resize(tt.width, tt.height)
			assert.Equal(t, max(minInputWidth, tt.want-2), token.inputField.Width(), "framed token input")

			source := NewSourceModel(nil)
			source.Resize(tt.width, tt.height)
			assert.Equal(t, tt.want, source.urlInput.Width(), "source input")
		})
	}
}

func TestSourceSubmitAddsTracks(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	m := StartUi(client)

	m.prepareSourceRead()
	updatedModel, _ := m.Update(sourceOpenMsg{read: m.sourceModel.opening, result: source.Result{
		Tracks: []model.Track{
			{ID: model.FlexibleID("2"), Title: "B", Available: true},
			{ID: model.FlexibleID("1"), Title: "A", Available: true},
			{ID: model.FlexibleID("3"), Title: "C", Available: true},
		},
	}})
	updated := updatedModel.(Model)

	assert.Equal(t, UiStateDownloading, updated.initState)
	assert.Equal(t, 3, updated.downloadModel.tracksTotalCount)
	assert.Equal(t, 3, updated.downloadModel.downloadableCount)
}

func TestSourceSubmitShowsSkippedAlbumsUntilBackToURL(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateSelectSource

	m.prepareSourceRead()
	updatedModel, _ := m.Update(sourceOpenMsg{read: m.sourceModel.opening, result: source.Result{
		Tracks: []model.Track{{ID: model.FlexibleID("1"), Title: "Track", Available: true}},
		SkippedAlbums: []source.SkippedAlbum{
			{ID: "2", Title: "SOS", Err: errors.New("HTTP 503")},
			{ID: "3", Title: "Arrival", Err: errors.New("HTTP 429")},
		},
	}})
	updated := updatedModel.(Model)

	header := strings.Join(strings.Fields(ansi.Strip(updated.downloadModel.headerBlock())), " ")
	assert.Contains(t, header, `2 albums could not be loaded and will not be downloaded: "SOS", "Arrival"`)

	updatedModel, _ = updated.Update(BackToURLMsg{})
	updated = updatedModel.(Model)
	assert.NotContains(t, ansi.Strip(updated.downloadModel.headerBlock()), "could not be loaded")
}

func TestStartUiWithDownloadDirPassesSettingsToTheDownloadScreen(t *testing.T) {
	model := StartUiWithDownloadDir(nil, ya.DownloadOptions{AudioFormat: ya.AudioFormatFLAC}, "/music")

	assert.Equal(t, "/music", model.downloadModel.targetDir())
	assert.Equal(t, ya.AudioFormatFLAC, model.downloadModel.downloadOptions.FormatOrDefault())
}

func TestDownloadScreenDoesNotReadTheEnvironmentForItsDirectory(t *testing.T) {
	// The CLI resolves YAMDL_DOWNLOAD_DIR together with the other sources and
	// passes the result in; the download screen only uses what it is given.
	t.Setenv("YAMDL_DOWNLOAD_DIR", "/from/env")

	assert.Equal(t, "./downloads", StartUi(nil).downloadModel.targetDir())
}

func TestBackgroundNotificationPerRun(t *testing.T) {
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	root.initState = UiStateDownloading
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	update(tea.WindowSizeMsg{Width: 36, Height: 12})
	update(keyText("?"))
	require.False(t, root.View().ReportFocus)
	require.Contains(t, ansi.Strip(root.View().Content), "n alerts off")
	update(keyText("n"))
	require.True(t, root.View().ReportFocus)
	require.Contains(t, ansi.Strip(root.View().Content), "n alerts on")
	update(BackToURLMsg{})
	root.prepareSourceRead()
	check := update(sourceOpenMsg{read: root.sourceModel.opening, result: source.Result{Tracks: []model.Track{
		{ID: "1", Title: "One", Available: true},
		{ID: "2", Title: "Two", Available: true},
		{ID: "3", Title: "Three", Available: true},
		{ID: "4", Title: "Other", Available: true},
	}}})
	update(check())
	d := &root.downloadModel
	for _, row := range d.tracksProgress {
		if row.track.ID != "4" {
			d.marked[row.uid] = true
		}
	}
	d.client = retryClient{download: func(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
		switch track.ID {
		case "1":
			return "song.mp3", ya.ErrTrackAlreadyExists
		case "2":
			return "", errors.New("private error TOKEN")
		default:
			return "new.mp3", nil
		}
	}}
	update(tea.BlurMsg{})
	run := func(key, summary string) {
		t.Helper()
		cmd := update(keyText(key))
		for {
			require.NotNil(t, cmd)
			msg := cmd()
			cmd = update(msg)
			if end, ok := msg.(DownloadEndMsg); ok {
				require.NotNil(t, cmd)
				want := tea.SendNotification(tea.Notification{Title: "YAMDL", Body: summary, OnlyWhenUnfocused: true})
				require.Equal(t, want(), cmd())
				require.Nil(t, root.View().ProgressBar)
				require.Nil(t, update(end))
				return
			}
		}
	}
	run("D", "Saved 1, already on disk 1, failed 1")
	d.client = selectionClient{}
	run("r", "Saved 1, already on disk 0, failed 0")
}

func TestBackgroundNotificationRequiresConfirmedBlurAndNormalCompletion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		messages []tea.Msg
	}{
		{"default", []tea.Msg{tea.BlurMsg{}}},
		{"unknown", []tea.Msg{keyText("n")}},
		{"focused", []tea.Msg{keyText("n"), tea.BlurMsg{}, tea.FocusMsg{}}},
		{"disabled", []tea.Msg{keyText("n"), tea.BlurMsg{}, keyText("n")}},
		{"cancel", []tea.Msg{keyText("n"), tea.BlurMsg{}, keyText("q")}},
		{"exit", []tea.Msg{keyText("n"), tea.BlurMsg{}, ShutdownRequestedMsg{Reason: "quit"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := StartUi(nil)
			root.initState = UiStateDownloading
			d := &root.downloadModel
			d.client = selectionClient{}
			d.isDownloading = true
			d.sessionTotal, d.sessionCompletedCount, d.sessionSavedCount = 1, 1, 1
			d.sessionEvents = make(chan DownloadSessionEvent)
			d.help.ShowAll = true
			for _, msg := range tc.messages {
				next, _ := root.Update(msg)
				root = next.(Model)
			}
			_, cmd := root.Update(DownloadEndMsg{events: d.sessionEvents})
			if tc.name == "exit" {
				require.NotNil(t, cmd)
				require.IsType(t, tea.QuitMsg{}, cmd())
			} else {
				require.Nil(t, cmd)
			}
		})
	}
}
