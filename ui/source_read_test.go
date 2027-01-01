package ui

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func sourceResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestCancelArtistRead(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyCode(tea.KeyEsc), {Code: tea.KeyTab, Mod: tea.ModShift}} {
		t.Run(key.String(), func(t *testing.T) {
			client := utils.NewHttpClient()
			defer client.Cancel()
			started := make(chan struct{}, 3)
			neighbor := make(chan context.Context, 1)
			release := make(chan struct{})
			defer close(release)
			var calls atomic.Int32
			client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/artists/4/direct-albums":
					return sourceResponse(`{"result":{"albums":[{"id":1},{"id":2},{"id":3}]}}`), nil
				case "/tracks/8":
					neighbor <- req.Context()
					<-release
					return sourceResponse(`{"result":[{"id":8}]}`), nil
				case "/tracks/9":
					return sourceResponse(`{"result":[{"id":9}]}`), nil
				default:
					calls.Add(1)
					started <- struct{}{}
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
			}))
			api := ya.NewClient(client)
			go func() { _, _ = api.TrackInfo("8") }()
			timeout := time.After(3 * time.Second)
			var other context.Context
			select {
			case other = <-neighbor:
			case <-timeout:
				t.Fatal("neighbor request did not start")
			}
			root, _ := StartUi(api).Update(TokenOkMsg{})
			root, _ = root.Update(tea.PasteMsg{Content: "music.yandex.ru/artist/4"})
			root, start := root.Update(keyCode(tea.KeyEnter))
			finished := make(chan tea.Msg, 1)
			read := start().(tea.BatchMsg)[0]
			go func() { finished <- read() }()
			for range 2 {
				select {
				case <-started:
				case <-timeout:
					t.Fatal("album request did not start")
				}
			}
			root, cmd := root.Update(keyText("q"))
			require.Nil(t, cmd)
			require.NotNil(t, root.(Model).sourceModel.opening)
			root, _ = root.Update(key)
			if key.String() == "shift+tab" {
				require.True(t, root.(Model).sourceModel.collectionOpen)
				root, _ = root.Update(key)
			}
			require.True(t, root.(Model).sourceModel.urlInput.Focused())
			require.Equal(t, "music.yandex.ru/artist/4", root.(Model).sourceModel.urlInput.Value())
			select {
			case msg := <-finished:
				root, _ = root.Update(msg)
			case <-timeout:
				t.Fatal("artist read did not stop")
			}
			require.EqualValues(t, 2, calls.Load())
			require.Empty(t, root.(Model).sourceModel.errorMsg)
			require.NoError(t, other.Err())
			_, err := api.TrackInfo("9")
			require.NoError(t, err)
		})
	}
}

func TestSourceLateResultsAndBack(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	calls := 0
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 2 {
			return sourceResponse(`{"result":[]}`), nil
		}
		return sourceResponse(`{"result":[{"id":"7","title":"Track","available":true}]}`), nil
	}))
	root := StartUi(ya.NewClient(client))
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	update(TokenOkMsg{})
	link := "music.yandex.ru/album/1/track/7"
	update(tea.PasteMsg{Content: link})
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	submit := func() tea.Msg {
		t.Helper()
		cmd := update(keyCode(tea.KeyEnter))
		require.NotNil(t, cmd)
		require.Nil(t, update(keyCode(tea.KeyEnter)))
		return cmd().(tea.BatchMsg)[0]()
	}
	oldSuccess := submit()
	update(toggle)
	update(oldSuccess)
	require.True(t, root.sourceModel.collectionOpen)
	update(toggle)
	oldFailure := submit()
	update(keyCode(tea.KeyEsc))
	update(oldFailure)
	require.Empty(t, root.sourceModel.errorMsg)
	current := submit()
	update(oldSuccess)
	update(oldFailure)
	require.Equal(t, UiStateSelectSource, root.initState)
	require.Contains(t, root.View().Content, "Loading...")
	update(current)
	update(current)
	update(oldSuccess)
	update(oldFailure)
	require.Equal(t, UiStateDownloading, root.initState)
	require.Equal(t, 1, root.downloadModel.tracksTotalCount)
	back := update(keyText("b"))()
	update(back)
	require.Empty(t, root.sourceModel.urlInput.Value())
	require.True(t, root.sourceModel.urlInput.Focused())
	update(tea.PasteMsg{Content: link})
	update(submit())
	update(back)
	require.Equal(t, UiStateDownloading, root.initState)
	require.Equal(t, 4, calls)
}

func TestQuitCancelsBothCollectionReads(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	started := make(chan struct{}, 2)
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-req.Context().Done()
		return nil, req.Context().Err()
	}))
	m := StartUi(ya.NewClient(client))
	m.tokenModel.uid = 42
	root, _ := m.Update(TokenOkMsg{})
	root, load := root.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	reads := root.(Model).sourceModel.collection
	defer reads.cancelReads()
	done := make(chan tea.Msg, 2)
	for _, cmd := range load().(tea.BatchMsg) {
		go func() { done <- cmd() }()
	}
	timeout := time.After(3 * time.Second)
	for range 2 {
		select {
		case <-started:
		case <-timeout:
			t.Fatal("collection requests did not start")
		}
	}
	root, quit := root.Update(keyText("q"))
	require.NotNil(t, quit)
	require.IsType(t, tea.QuitMsg{}, quit())
	for range 2 {
		select {
		case late := <-done:
			_, cmd := root.Update(late)
			require.Nil(t, cmd)
		case <-timeout:
			t.Fatal("collection requests did not stop")
		}
	}
}
