package ui

import (
	"errors"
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
)

func TestShutdownRequestedMsgCancelsDownloadsBeforeQuit(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	model := StartUi(client)
	model.initState = UiStateDownloading
	model.downloadModel.isDownloading = true

	updatedModel, cmd := model.Update(ShutdownRequestedMsg{Reason: "signal_sigterm"})
	updated := updatedModel.(Model)

	assert.True(t, updated.downloadModel.shutdownRequested)
	assert.True(t, updated.downloadModel.quitAfterCancel)
	assert.Nil(t, cmd)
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
	tokenView := ansi.Strip(NewTokenModel(nil).render())
	sourceView := ansi.Strip(NewSourceModel(nil).render())

	assert.Contains(t, tokenView, "yamdl  //  AUTH")
	assert.Contains(t, tokenView, "Connect to Yandex Music")
	assert.Contains(t, sourceView, "yamdl  //  SOURCE")
	assert.Contains(t, sourceView, "Paste a Yandex Music link")
}

func TestWindowSizeMsgIsStoredAndAppliedToChildModels(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateDownloading

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	updated := updatedModel.(Model)

	assert.Equal(t, 120, updated.windowWidth)
	assert.Equal(t, 40, updated.windowHeight)
	assert.Equal(t, 116, updated.tokenModel.inputField.Width())
	assert.Equal(t, 116, updated.sourceModel.urlInput.Width())
	assert.Equal(t, 115, updated.downloadModel.trackList.Width())
	assert.Equal(t, 115, updated.downloadModel.progress.Width())
	assert.Equal(t, 38, updated.downloadModel.windowHeight)
}

func TestSourceSubmitAppliesStoredWindowSizeToDownloadModel(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateSelectSource
	m.windowWidth = 100
	m.windowHeight = 30

	updatedModel, _ := m.Update(SourceSubmitMsg{
		Tracks: []model.Track{{
			ID:        model.FlexibleID("1"),
			Title:     "Track",
			Available: true,
		}},
	})
	updated := updatedModel.(Model)

	assert.Equal(t, UiStateDownloading, updated.initState)
	assert.Equal(t, 95, updated.downloadModel.trackList.Width())
	assert.Equal(t, 15, updated.downloadModel.trackList.Height())
	assert.Equal(t, 95, updated.downloadModel.progress.Width())
}

func TestDownloadViewFitsInsideStoredWindowHeight(t *testing.T) {
	m := StartUi(nil)

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	updated := updatedModel.(Model)
	updated.initState = UiStateSelectSource

	updatedModel, _ = updated.Update(SourceSubmitMsg{
		Tracks: nTracks(40),
	})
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
			assert.Equal(t, 96, updated.sourceModel.urlInput.Width())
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
		{"expands to window width", 120, 40, 116},
		{"keeps minimum input width", 10, 40, minInputWidth},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := NewTokenModel(nil)
			token.Resize(tt.width, tt.height)
			assert.Equal(t, tt.want, token.inputField.Width(), "token input")

			source := NewSourceModel(nil)
			source.Resize(tt.width, tt.height)
			assert.Equal(t, tt.want, source.urlInput.Width(), "source input")
		})
	}
}

func TestSourceSubmitAddsTracks(t *testing.T) {
	client := ya.NewClient(utils.NewHttpClient())
	m := StartUi(client)

	updatedModel, _ := m.Update(SourceSubmitMsg{
		Tracks: []model.Track{
			{ID: model.FlexibleID("2"), Title: "B", Available: true},
			{ID: model.FlexibleID("1"), Title: "A", Available: true},
			{ID: model.FlexibleID("3"), Title: "C", Available: true},
		},
	})
	updated := updatedModel.(Model)

	assert.Equal(t, UiStateDownloading, updated.initState)
	assert.Equal(t, 3, updated.downloadModel.tracksTotalCount)
	assert.Equal(t, 3, updated.downloadModel.downloadableCount)
}

func TestSourceSubmitShowsSkippedAlbumsUntilBackToURL(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateSelectSource

	updatedModel, _ := m.Update(SourceSubmitMsg{
		Tracks: []model.Track{{ID: model.FlexibleID("1"), Title: "Track", Available: true}},
		SkippedAlbums: []source.SkippedAlbum{
			{ID: "2", Title: "SOS", Err: errors.New("HTTP 503")},
			{ID: "3", Title: "Arrival", Err: errors.New("HTTP 429")},
		},
	})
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
