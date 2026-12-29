package ui

import (
	"image/color"
	"testing"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestBackgroundReplyPreservesInputAndIsLocalToProgram(t *testing.T) {
	m := StartUi(nil)
	other := StartUi(nil)
	fallback := other.View().Content
	m.initState = UiStateSelectSource
	m.sourceModel.urlInput.SetValue("example")
	m.sourceModel.urlInput.SetCursor(3)
	m.sourceModel.errorMsg = "Invalid URL"
	before := m.View().Content

	next, cmd := m.Update(tea.BackgroundColorMsg{Color: color.White})
	require.Nil(t, cmd)
	light := next.(Model)
	require.Equal(t, "example", light.sourceModel.urlInput.Value())
	require.Equal(t, 3, light.sourceModel.urlInput.Position())
	require.True(t, light.sourceModel.urlInput.Focused())
	require.Equal(t, ansi.Strip(before), ansi.Strip(light.View().Content))
	require.Contains(t, light.View().Content, lightTheme.failure.Render("Invalid URL"))
	require.NotEqual(t, before, light.View().Content)
	require.NotEqual(t, other.tokenModel.inputField.View(), light.tokenModel.inputField.View())
	require.Equal(t, fallback, other.View().Content)

	dark, _ := light.Update(tea.BackgroundColorMsg{Color: color.Black})
	require.Equal(t, before, dark.View().Content)
}

func TestBackgroundReplyPreservesFilteredQueueAndSession(t *testing.T) {
	m := StartUi(nil)
	m.initState = UiStateDownloading
	m.downloadModel.downloadDir = t.TempDir()
	m.downloadModel.AddTracks([]model.Track{
		{ID: "1", Title: "Track A", Available: true},
		{ID: "2", Title: "Track B", Available: true},
		{ID: "3", Title: "Other", Available: true},
	})
	var root tea.Model = m
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 80, Height: 24},
		keyText("/"), keyText("Track"), keyCode(tea.KeyEnter),
		keyCode(tea.KeyDown), keyCode(tea.KeySpace),
	} {
		root, _ = root.Update(msg)
	}
	before := root.View().Content
	uid := root.(Model).downloadModel.trackList.SelectedItem().(TrackListItem).uid
	root, _ = root.Update(tea.BackgroundColorMsg{Color: color.White})
	d := root.(Model).downloadModel
	require.Equal(t, "Track", d.trackList.FilterValue())
	require.Equal(t, uid, d.trackList.SelectedItem().(TrackListItem).uid)
	require.True(t, d.marked[uid])
	require.Contains(t, root.View().Content, lightTheme.selectedNumber.Render("> ✓ 02. "))
	require.Equal(t, ansi.Strip(before), ansi.Strip(root.View().Content))

	root, _ = root.Update(keyText("s"))
	d = root.(Model).downloadModel
	require.True(t, d.isDownloading)
	defer d.cancelSession()
	before = root.View().Content
	root, _ = root.Update(tea.BackgroundColorMsg{Color: color.Black})
	require.Equal(t, ansi.Strip(before), ansi.Strip(root.View().Content))
	require.Equal(t, map[string]bool{uid: true}, root.(Model).downloadModel.sessionSelection)
	require.Equal(t, d.sessionEvents, root.(Model).downloadModel.sessionEvents)
}
