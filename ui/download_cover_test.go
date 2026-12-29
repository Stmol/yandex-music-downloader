package ui

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

type previewTransport func(*http.Request) (*http.Response, error)

func (f previewTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func previewPNG(t *testing.T, size int) []byte {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, size, size))))
	return buf.Bytes()
}

const trackArt = "avatars.yandex.net/get-music-content/123/abc.1-2/%%"

func previewModel(tr previewTransport, skip bool) tea.Model {
	m := StartUi(nil, ya.DownloadOptions{SkipCover: skip})
	m.initState = UiStateDownloading
	m.downloadModel.coverTransport = tr
	album := []model.Album{{Title: "Record", CoverURI: "https://avatars.yandex.net/get-music-content/456/%%"}}
	m.downloadModel.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true, Albums: album, CoverURI: trackArt},
		{ID: "2", Title: "Beta", Available: true, Albums: album},
		{ID: "3", Title: "Gamma"},
	})
	root, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	return root
}

func TestCoverPreviewUsesConfiguredProxy(t *testing.T) {
	connect := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connect <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	proxyURL, err := utils.ParseProxyURL(proxy.URL)
	require.NoError(t, err)
	client := utils.NewHttpClient()
	require.NoError(t, client.SetProxy(proxyURL))
	m := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	require.NotNil(t, m.downloadModel.coverTransport) // Never fall back to a live request.
	m.initState = UiStateDownloading
	m.downloadModel.AddTracks([]model.Track{{ID: "1", Title: "Alpha", Available: true, CoverURI: trackArt}})
	root, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	root, _ = root.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	root, cmd := root.Update(keyText("i"))
	require.NotNil(t, cmd)
	root, _ = root.Update(cmd())
	require.Len(t, connect, 1)
	require.Equal(t, "CONNECT avatars.yandex.net:443", <-connect)
	require.Empty(t, root.View().Images)
	require.Contains(t, ansi.Strip(root.View().Content), "Title: Alpha")
}

func TestCoverPreviewInDetails(t *testing.T) {
	var urls []string
	root := previewModel(func(req *http.Request) (*http.Response, error) {
		require.Empty(t, req.Header.Get("Authorization"))
		require.Empty(t, req.Header.Get("Cookie"))
		_, bounded := req.Context().Deadline()
		require.True(t, bounded)
		urls = append(urls, req.URL.String())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(previewPNG(t, 8)))}, nil
	}, false)
	root, cmd := root.Update(keyText("i"))
	require.Nil(t, cmd)
	root, cmd = root.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	require.NotNil(t, cmd)
	require.Empty(t, urls)
	require.Empty(t, root.View().Images)
	root, resize := root.Update(tea.WindowSizeMsg{Width: 125, Height: 25})
	require.Nil(t, resize)
	root, resize = root.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	require.Nil(t, resize)
	first := cmd()
	root, _ = root.Update(first)
	view := root.View()
	require.Len(t, view.Images, 1)
	img := view.Images[0]
	require.Equal(t, 24, lipgloss.Height(view.Content))
	require.Equal(t, 120, lipgloss.Width(view.Content))
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	for _, line := range lines[img.Y : img.Y+img.Height] {
		require.Empty(t, strings.TrimSpace(ansi.Cut(line, img.X, img.X+img.Width)))
	}
	require.Contains(t, lines[img.Y+img.Height], "Title: Alpha")
	require.Contains(t, ansi.Strip(view.Content), "Album: Record")
	root, _ = root.Update(keyText("?"))
	require.Empty(t, root.View().Images)
	require.Contains(t, ansi.Strip(root.View().Content), "K/J  scroll details")
	root, _ = root.Update(keyCode(tea.KeyEsc))
	require.Same(t, img.Image, root.View().Images[0].Image)
	root, resize = root.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	require.Nil(t, resize)
	require.Same(t, img.Image, root.View().Images[0].Image)
	row := *root.(Model).downloadModel.tracksProgress[0]
	row.status = TrackStatusDownloaded
	root, _ = root.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
	require.Same(t, img.Image, root.View().Images[0].Image)
	root, cmd = root.Update(keyText("j"))
	require.Empty(t, root.View().Images)
	require.NotNil(t, cmd)
	second := cmd()
	root, _ = root.Update(first)
	require.Empty(t, root.View().Images)
	root, _ = root.Update(second)
	require.Len(t, root.View().Images, 1)
	require.Equal(t, []string{"https://avatars.yandex.net/get-music-content/123/abc.1-2/100x100", "https://avatars.yandex.net/get-music-content/456/100x100"}, urls)
	root, _ = root.Update(keyText("i"))
	root, cmd = root.Update(keyText("i"))
	root, _ = root.Update(second)
	require.Empty(t, root.View().Images)
	root, _ = root.Update(cmd())
	require.Len(t, root.View().Images, 1)
	root, cmd = root.Update(keyText("j"))
	require.Nil(t, cmd)
	require.Empty(t, root.View().Images)
	require.Contains(t, ansi.Strip(root.View().Content), "Title: Gamma")
	root, cmd = root.Update(keyText("k"))
	root, _ = root.Update(cmd())
	require.Len(t, root.View().Images, 1)
	for _, msg := range []tea.Msg{
		tea.ColorProfileMsg{Profile: colorprofile.ASCII},
		tea.WindowSizeMsg{Width: 80, Height: 24},
		tea.ColorProfileMsg{Profile: colorprofile.TrueColor},
		tea.WindowSizeMsg{Width: 120, Height: 12},
	} {
		root, cmd = root.Update(msg)
		require.Nil(t, cmd)
		require.Empty(t, root.View().Images)
		require.Contains(t, ansi.Strip(root.View().Content), "Title: Beta")
	}
	root = previewModel(nil, true)
	root, _ = root.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	_, cmd = root.Update(keyText("i"))
	require.Nil(t, cmd)
}

func TestCoverPreviewAfterFileRefresh(t *testing.T) {
	for name, height := range map[string]int{"space restored": 19, "still too short": 18} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			m := previewModel(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, previewURL(trackArt), req.URL.String())
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(previewPNG(t, 8)))}, nil
			}, false).(Model)
			dir := t.TempDir()
			m.downloadModel.downloadDir = dir
			root, _ := m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			root, _ = root.Update(tea.WindowSizeMsg{Width: 120, Height: height})
			root, _ = root.Update(keyText("D"))
			for _, progress := range root.(Model).downloadModel.tracksProgress {
				if progress.status == TrackStatusNotAvailable {
					continue
				}
				row := *progress
				row.status = TrackStatusDownloaded
				row.filename = filepath.Join(dir, string(row.track.ID)+".mp3")
				root, _ = root.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
			}
			root, _ = root.Update(DownloadEndMsg{})
			root, cmd := root.Update(keyText("i"))
			require.Nil(t, cmd)
			require.Zero(t, root.(Model).downloadModel.coverHeight())
			root, check := root.Update(keyText("R"))
			require.NotNil(t, check)
			root, load := root.Update(check())
			require.Contains(t, ansi.Strip(root.View().Content), "Title: Alpha")
			if height == 18 {
				require.Nil(t, load)
				require.Zero(t, calls)
				return
			}
			require.NotNil(t, load)
			root, cmd = root.Update(load())
			require.Nil(t, cmd)
			require.Equal(t, 1, calls)
			require.Len(t, root.View().Images, 1)
			require.Equal(t, 4, root.View().Images[0].Height)
		})
	}
}

func TestCoverPreviewAfterDownloadCancellation(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{
		"cancel": keyText("q"),
		"quit":   {Code: 'c', Mod: tea.ModCtrl},
	} {
		t.Run(name, func(t *testing.T) {
			m := previewModel(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "/get-music-content/456/100x100", req.URL.Path)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(previewPNG(t, 8)))}, nil
			}, false).(Model)
			m.downloadModel.client = nil
			m.downloadModel.isDownloading = true
			m.downloadModel.sessionTotal = 2
			root, _ := m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			root, first := root.Update(keyText("i"))
			require.NotNil(t, first)
			root, _ = root.Update(key)
			root, cmd := root.Update(keyText("j"))
			require.Nil(t, cmd)
			require.Contains(t, ansi.Strip(root.View().Content), "Title: Beta")
			root, cmd = root.Update(DownloadEndMsg{})
			require.NotNil(t, cmd)
			if name == "quit" {
				require.IsType(t, tea.QuitMsg{}, cmd())
				return
			}
			root, _ = root.Update(cmd())
			require.Len(t, root.View().Images, 1)
		})
	}
}

func TestCoverPreviewCancellation(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"narrow":   tea.WindowSizeMsg{Width: 70, Height: 30},
		"short":    tea.WindowSizeMsg{Width: 130, Height: 12},
		"close":    keyText("i"),
		"next":     keyText("j"),
		"quit":     keyText("q"),
		"shutdown": ShutdownRequestedMsg{},
	} {
		t.Run(name, func(t *testing.T) {
			started := make(chan struct{})
			root := previewModel(func(req *http.Request) (*http.Response, error) {
				close(started)
				<-req.Context().Done()
				return nil, req.Context().Err()
			}, false)
			root, _ = root.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			root, cmd := root.Update(keyText("i"))
			require.NotNil(t, cmd)
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			<-started
			root, _ = root.Update(msg)
			select {
			case late := <-done:
				root, _ = root.Update(late)
				require.Empty(t, root.View().Images)
			case <-time.After(time.Second):
				t.Fatal("request was not canceled")
			}
			root.Update(keyCode(tea.KeyEsc))
		})
	}
}

func TestCoverPreviewRejectsUnsafeOrInvalidArtwork(t *testing.T) {
	for _, uri := range []string{"http://" + trackArt, "https://TOKEN@" + trackArt, trackArt + "?token=TOKEN", strings.Replace(trackArt, ".net/", ".net.evil/", 1), "//example.org/get-music-content/a/%%"} {
		require.Empty(t, previewURL(uri))
	}
	valid := previewPNG(t, 8)
	for _, tc := range []struct {
		status int
		data   []byte
	}{
		{302, valid}, {404, valid}, {200, []byte("bad")}, {200, previewPNG(t, 513)}, {200, append(valid, make([]byte, maxPreviewBytes)...)},
	} {
		calls := 0
		tr := previewTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.org/"}}, Body: io.NopCloser(bytes.NewReader(tc.data))}, nil
		})
		require.Nil(t, fetchPreview(context.Background(), tr, previewURL(trackArt)))
		require.Equal(t, 1, calls)
	}
}

func TestDetailsFollowFilterAtSameIndex(t *testing.T) {
	m := previewModel(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(previewPNG(t, 8)))}, nil
	}, false).(Model).downloadModel
	m.hasColor = true
	m, load := m.Update(keyText("i"))
	m, _ = m.Update(load())
	require.Len(t, m.coverImages(), 1)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Beta"))
	filtering := m.trackList
	matches := filtering.SetItems(filtering.Items())
	m, load = m.Update(matches())
	require.True(t, m.isFiltering())
	require.Empty(t, m.coverImages())
	require.Contains(t, ansi.Strip(m.renderDetails()), "Title: Beta")
	require.NotNil(t, load)
	m, _ = m.Update(load())
	require.Len(t, m.coverImages(), 1)
	m, _ = m.Update(keyText("i"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Equal(t, "Betai", m.trackList.FilterValue())
	require.Empty(t, m.coverImages())
	require.NotContains(t, ansi.Strip(m.render()), "Title:")
	require.Contains(t, ansi.Strip(m.render()), "No matches")
	m, load = m.Update(keyCode(tea.KeyEsc))
	require.NotNil(t, load)
	m, _ = m.Update(load())
	require.Len(t, m.coverImages(), 1)
	require.Contains(t, ansi.Strip(m.renderDetails()), "Title: Alpha")
}
