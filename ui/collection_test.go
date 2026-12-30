package ui

import (
	"net/http"
	"strings"
	"testing"

	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestOpenOwnPlaylists(t *testing.T) {
	const uuid = "4dc94b2f-e96b-2daf-a53c-ce71846901b3"
	const list = "/users/42/playlists/list"
	client := utils.NewHttpClient()
	defer client.Cancel()
	var paths []string
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "GET", req.Method)
		paths = append(paths, req.URL.RequestURI())
		switch req.URL.Path {
		case list:
			return sourceResponse(`{"result":[
				{"playlistUuid":"` + uuid + `","title":"Mix","trackCount":2},
				{"owner":{"uid":"42"},"kind":9,"title":"Mix"},
				{"uid":42,"kind":"3","title":"Jazz\n\u001b[31m🎶🎶🎶🎶🎶🎶🎶🎶🎶🎶🎶🎶","trackCount":0},
				{"uid":17,"kind":9,"title":"Foreign"},
				{"uid":42,"owner":{"uid":17},"kind":9,"title":"Conflicting owner"},
				{"uid":42,"isSystem":true,"title":"System","kind":7},
				{"uid":42,"generatedPlaylistType":"daily","title":"Generated","kind":8},
				{"uid":42,"type":"missedLikes","title":"System mix","kind":10},
				{"uid":42,"type":"recentTracks","title":"System recent","kind":11},
				{"kind":9,"title":"No owner"},
				{"uid":42,"kind":"9?other","title":"Bad kind"},
				{"playlistUuid":"` + uuid + `?other","uid":42,"kind":9,"title":"Bad UUID"},
				{"uid":42,"type":"custom","title":"missedLikes","kind":12}
			]}`), nil
		case "/playlist/" + uuid:
			return sourceResponse(`{"result":{"tracks":[{"track":{"id":8,"title":"Z","available":true}},{"track":{"id":"7","title":"A","available":true}}]}}`), nil
		case "/users/42/playlists/9":
			return sourceResponse(`{"result":{"tracks":[{"track":{"id":9,"title":"Second","available":true}}]}}`), nil
		case "/users/42/playlists/3":
			return sourceResponse(`{"result":{"tracks":[]}}`), nil
		default:
			t.Fatalf("unexpected request %s", req.URL.Path)
			return nil, nil
		}
	}))
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	root.tokenModel.uid = 42
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	update(TokenOkMsg{})
	update(tea.WindowSizeMsg{Width: 40, Height: 20})
	update(tea.PasteMsg{Content: "draft"})
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	load := update(toggle)
	require.NotNil(t, load)
	late := load()
	update(keyCode(tea.KeyEsc))
	update(late)
	require.NotContains(t, root.View().Content, "Mix")
	update(toggle)
	update(update(toggle)())
	update(toggle)
	require.Nil(t, update(toggle))
	require.NotContains(t, root.View().Content, "\x1b[31m")
	view := ansi.Strip(root.View().Content)
	require.NotContains(t, view, "Foreign")
	require.NotContains(t, view, "System")
	var rows []string
	for line := range strings.SplitSeq(view, "\n") {
		if strings.Contains(line, "♪") {
			require.LessOrEqual(t, ansi.StringWidth(line), 40)
			rows = append(rows, strings.Join(strings.Fields(line), " "))
		}
	}
	require.Len(t, rows, 7)
	require.Equal(t, "♪ missedLikes —", rows[6])
	require.Equal(t, "♪ Mix 2 tracks", rows[0])
	require.Equal(t, "♪ Mix —", rows[1])
	require.Contains(t, rows[2], "Jazz")
	require.Contains(t, rows[2], "… 0 tracks")
	open := func() {
		t.Helper()
		update(keyCode(tea.KeyDown))
		cmd := update(keyCode(tea.KeyEnter))
		require.NotNil(t, cmd)
		update(cmd().(tea.BatchMsg)[0]())
	}
	open()
	require.Equal(t, UiStateDownloading, root.initState)
	update(keyText("o"))
	require.Equal(t, "Z", root.downloadModel.trackList.VisibleItems()[0].FilterValue())
	update(keyCode(tea.KeySpace))
	require.True(t, root.downloadModel.trackList.SelectedItem().(TrackListItem).marked)
	update(update(keyText("b"))())
	require.Contains(t, ansi.Strip(root.View().Content), "> ♪  Mix")
	require.Equal(t, "draft", root.sourceModel.urlInput.Value())
	open()
	require.Equal(t, UiStateDownloading, root.initState)
	item := root.downloadModel.trackList.SelectedItem().(TrackListItem)
	require.Equal(t, "Second", item.FilterValue())
	require.False(t, item.marked)
	update(update(keyText("b"))())
	require.Equal(t, 2, root.sourceModel.collection.cursor)
	open()
	require.Equal(t, UiStateSelectSource, root.initState)
	for range 3 {
		update(keyCode(tea.KeyDown))
		require.Nil(t, update(keyCode(tea.KeyEnter)))
	}
	require.Equal(t, []string{list, list, "/playlist/" + uuid, "/users/42/playlists/9", "/users/42/playlists/3"}, paths)
}
