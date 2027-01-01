package ui

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"

	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestPlaylistListFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
		retry  bool
	}{
		{401, "Session expired", false},
		{403, "Access denied", false},
		{429, "Rate limited", true},
		{503, "Server error", true},
		{200, "Invalid response", true},
		{0, "Network error", true},
	} {
		t.Run(tc.want, func(t *testing.T) {
			client := utils.NewHttpClient()
			defer client.Cancel()
			client.SetToken("TOKEN")
			calls := 0
			client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "/users/42/playlists/list", req.URL.Path)
				calls++
				if calls > 1 {
					return sourceResponse(`{"result":[]}`), nil
				}
				if tc.status == 0 {
					return nil, io.ErrUnexpectedEOF
				}
				resp := sourceResponse(`{"detail":"OAuth SECRET"}`)
				resp.StatusCode = tc.status
				return resp, nil
			}))
			m := NewSourceModel(ya.NewClient(client))
			m.collection.uid = 42
			m.collection.likes = []model.CollectionTrack{}
			m.Resize(29, 10)
			send := func(msg tea.Msg) tea.Cmd {
				var cmd tea.Cmd
				m, cmd = m.Update(msg)
				return cmd
			}
			toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
			load := send(toggle)
			// Stand in for a concurrent source opening.
			canceled := false
			m.opening = &sourceRead{collection: true, cancel: func() { canceled = true }}
			require.Nil(t, send(load()))
			require.Equal(t, tc.status == 401, canceled)
			m.cancelOpen()
			view := ansi.Strip(m.render())
			require.Contains(t, view, tc.want)
			require.NotContains(t, view, "SECRET")
			require.NotContains(t, view, "No playlists yet")
			require.LessOrEqual(t, lipgloss.Width(view), 27)
			if tc.status == 401 {
				require.NotContains(t, view, "Liked Tracks")
				require.Zero(t, m.collection.uid)
			} else {
				require.Contains(t, view, "> "+likedIcon+"  Liked Tracks")
				require.Equal(t, 42, m.collection.uid)
			}
			send(toggle)
			require.Nil(t, send(toggle))
			retry := send(keyText("r"))
			if !tc.retry {
				require.Nil(t, retry)
				return
			}
			require.Contains(t, view, "r Retry")
			require.NotNil(t, retry)
			require.Nil(t, send(keyText("r")))
			send(retry())
			require.Contains(t, m.render(), "No playlists yet")
			require.Nil(t, send(keyText("r")))
			require.Equal(t, 2, calls)
		})
	}
}

func TestURLUnauthorizedExpiresCollection(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	client.SetToken("TOKEN")
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/users/42/playlists/list" {
			return sourceResponse(`{"result":[{"uid":42,"kind":7,"title":"Private mix"}]}`), nil
		}
		require.Equal(t, "/users/42/playlists/7", req.URL.Path)
		return &http.Response{StatusCode: 401, Body: io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))}, nil
	}))
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	root.tokenModel.uid = 42
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	send(TokenOkMsg{})
	root.sourceModel.collection.likes = []model.CollectionTrack{}
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	send(send(toggle)())
	require.Contains(t, root.View().Content, "Private mix")
	send(toggle)
	send(tea.PasteMsg{Content: "https://music.yandex.ru/users/42/playlists/7"})
	result := send(keyCode(tea.KeyEnter))().(tea.BatchMsg)[0]().(sourceOpenMsg)
	require.ErrorIs(t, result.err, io.ErrUnexpectedEOF)
	require.ErrorContains(t, result.err, "failed to read response body: unexpected EOF")
	send(result)
	require.Contains(t, root.View().Content, "Failed to get info")
	require.Nil(t, send(toggle))
	require.Contains(t, root.View().Content, "Session expired")
	require.NotContains(t, root.View().Content, "Private mix")
}

func TestPlaylistRetrySelection(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	client.SetToken("TOKEN")
	var paths []string
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		switch len(paths) {
		case 1:
			return sourceResponse(`{"result":[{"uid":42,"kind":7,"title":"Mix"},{"uid":42,"kind":8,"title":"Mix"}]}`), nil
		case 2:
			return sourceResponse(`{"result":{}}`), nil
		case 3:
			return sourceResponse(`{"result":{"tracks":[{}]}}`), nil
		case 4, 6:
			resp := sourceResponse(`{"error":{"name":"OAuth SECRET"}}`)
			resp.StatusCode = 401
			return resp, nil
		default:
			return sourceResponse(`{"result":{"tracks":[]}}`), nil
		}
	}))
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	root.tokenModel.uid = 42
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	send(TokenOkMsg{})
	root.sourceModel.collection.likes = []model.CollectionTrack{}
	send(tea.WindowSizeMsg{Width: 29, Height: 12})
	send(send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})())
	send(keyText("/"))
	send(tea.PasteMsg{Content: "Mix"})
	send(keyCode(tea.KeyEnter))
	send(keyCode(tea.KeyDown))
	open := func(key tea.KeyPressMsg) tea.Msg {
		t.Helper()
		cmd := send(key)
		require.NotNil(t, cmd)
		return cmd().(tea.BatchMsg)[0]()
	}
	enter := keyCode(tea.KeyEnter)
	send(open(enter))
	require.Contains(t, ansi.Strip(root.View().Content), "Invalid response")
	send(open(keyText("r")))
	require.Equal(t, UiStateSelectSource, root.initState)
	require.Contains(t, ansi.Strip(root.View().Content), "Invalid response")
	late := open(keyText("r"))
	send(keyCode(tea.KeyEsc))
	send(open(enter))
	send(late)
	view := ansi.Strip(root.View().Content)
	require.Contains(t, view, "Empty playlist")
	require.Contains(t, view, "/ Mix")
	require.Equal(t, 2, root.sourceModel.collection.cursor)
	require.Nil(t, send(keyText("r")))
	send(open(enter))
	view = ansi.Strip(root.View().Content)
	require.Contains(t, view, "Session expired")
	require.NotContains(t, view, "Mix")
	require.NotContains(t, view, "SECRET")
	const target = "/users/42/playlists/8"
	require.Equal(t, []string{"/users/42/playlists/list", target, target, target, target, target}, paths)
}

func TestPartialArtistUnauthorizedExpiresCollection(t *testing.T) {
	h := utils.NewHttpClient()
	defer h.Cancel()
	h.SetToken("TOKEN")
	h.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/artists/7/direct-albums":
			return sourceResponse(`{"result":{"albums":[{"id":1},{"id":2}]}}`), nil
		case "/albums/1/with-tracks":
			return sourceResponse(`{"result":{"id":1,"volumes":[[{"id":"4","available":true}]]}}`), nil
		}
		resp := sourceResponse("")
		resp.StatusCode = 401
		return resp, nil
	}))
	root := StartUiWithDownloadDir(ya.NewClient(h), ya.DownloadOptions{}, t.TempDir())
	root.initState = UiStateSelectSource
	root.sourceModel.collection = newCollection(42)
	root.sourceModel.urlInput.SetValue("https://music.yandex.ru/artist/7")
	next, cmd := root.Update(keyCode(tea.KeyEnter))
	next, _ = next.Update(cmd().(tea.BatchMsg)[0]())
	root = next.(Model)
	require.Equal(t, UiStateDownloading, root.initState)
	require.Len(t, root.downloadModel.tracksProgress, 1)
	require.True(t, root.sourceModel.collection.expired)
}

func TestDownloadAuthorizationExpiresCollection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		expired bool
	}{
		{"API", 401, true},
		{"denied", 403, false},
		{"CDN", 401, false},
		{"redirect", 401, false},
		{"fallback", 401, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := utils.NewHttpClient()
			defer h.Cancel()
			h.SetToken("TOKEN")
			h.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/account/status" {
					return sourceResponse(`{"result":{"account":{"uid":42}}}`), nil
				}
				if tc.name == "redirect" && req.URL.Path == "/tracks/4/download-info" {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://cdn.invalid/file"}}, Body: http.NoBody}, nil
				}
				if tc.name == "CDN" && req.URL.Path == "/tracks/4/download-info" {
					return sourceResponse(`{"result":[{"bitrateInKbps":320,"downloadInfoUrl":"https://cdn.invalid/file"}]}`), nil
				}
				resp := sourceResponse("")
				resp.StatusCode = tc.status
				return resp, nil
			}))
			dir := t.TempDir()
			options := ya.DownloadOptions{}
			want := TrackStatusError
			if tc.name == "fallback" {
				options.AudioFormat = ya.AudioFormatFLAC
				require.NoError(t, os.WriteFile(filepath.Join(dir, "Song.mp3"), nil, 0600))
				want = TrackStatusAlreadyExists
			}
			root := StartUiWithDownloadDir(ya.NewClient(h), options, dir)
			root.initState = UiStateDownloading
			root.sourceModel.collection = newCollection(42)
			root.downloadModel.AddTracks([]model.Track{{ID: "4", Available: true, Title: "Song"}})
			next, cmd := root.Update(keyText("D"))
			for cmd != nil {
				next, cmd = next.Update(cmd())
			}
			root = next.(Model)
			require.Equal(t, want, root.downloadModel.tracksProgress[0].status)
			require.Equal(t, tc.expired, root.sourceModel.collection.expired)
		})
	}
}
