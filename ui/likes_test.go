package ui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

const likesURL = "/users/42/likes/tracks?if-modified-since-revision=0"
const likesBody = `{"result":{"library":{"uid":42,"playlistUuid":"AAAAAAAA-0000-0000-0000-000000000001","revision":77,"tracks":[{"id":1,"albumId":"12"},{"id":"1"},{"track":{"id":3,"available":false}}]}}}`

func TestIndependentCollectionReads(t *testing.T) {
	for _, first := range []string{"likes", "playlists"} {
		t.Run(first, func(t *testing.T) {
			client := utils.NewHttpClient()
			defer client.Cancel()
			release := make(chan struct{})
			started := make(chan string, 2)
			client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
				var section, body string
				switch req.URL.RequestURI() {
				case likesURL:
					section, body = "likes", likesBody
				case "/users/42/playlists/list":
					section, body = "playlists", `{"result":[{"title":"Mix","uid":42,"kind":9},{"title":"Duplicate","playlistUuid":"aaaaaaaa-0000-0000-0000-000000000001"}]}`
				default:
					return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
				}
				started <- section
				if section != first {
					select {
					case <-release:
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				}
				return sourceResponse(body), nil
			}))
			dir := t.TempDir()
			root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, dir)
			send := func(msg tea.Msg) tea.Cmd {
				next, cmd := root.Update(msg)
				root = next.(Model)
				return cmd
			}
			root.tokenModel.uid = 42
			send(TokenOkMsg{})
			toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
			batch := send(toggle)().(tea.BatchMsg)
			require.Len(t, batch, 2)
			require.Equal(t, 2, strings.Count(root.View().Content, "Loading..."))
			done := make(chan tea.Msg, 2)
			for _, cmd := range batch {
				go func() { done <- cmd() }()
			}
			var sections []string
			for range 2 {
				select {
				case s := <-started:
					sections = append(sections, s)
				case <-time.After(3 * time.Second):
					t.Fatal("reads did not start concurrently")
				}
			}
			require.ElementsMatch(t, []string{"likes", "playlists"}, sections)
			receive := func() tea.Msg {
				select {
				case result := <-done:
					return result
				case <-time.After(3 * time.Second):
					t.Fatal("section blocked")
					return nil
				}
			}
			send(receive())
			view := ansi.Strip(root.View().Content)
			require.Contains(t, view, "Loading...")
			if first == "playlists" {
				require.Contains(t, view, "Mix")
				require.Nil(t, send(keyCode(tea.KeyEnter)))
				require.Nil(t, send(keyCode(tea.KeyEnter)))
				require.True(t, root.sourceModel.collection.pendingLikes)
				send(keyCode(tea.KeyDown))
				require.False(t, root.sourceModel.collection.pendingLikes)
			} else {
				require.Contains(t, view, "3 tracks")
			}
			close(release)
			send(receive())
			require.Equal(t, UiStateSelectSource, root.initState)
			require.Equal(t, first == "playlists", root.sourceModel.collection.cursor == 1)
			require.Contains(t, root.View().Content, "3 tracks")
			require.Contains(t, root.View().Content, "Mix")
			require.NotContains(t, root.View().Content, "Duplicate")
			send(toggle)
			require.Nil(t, send(toggle))
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Empty(t, files)
			root.initState = UiStateTokenInput
			root.tokenModel.uid = 43
			send(TokenOkMsg{})
			require.Nil(t, root.sourceModel.collection.likes)
			require.Nil(t, root.sourceModel.collection.playlists)
		})
	}
}

func TestLikesRetryAndCancellation(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	calls := 0
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, likesURL, req.URL.RequestURI())
		calls++
		switch calls {
		case 1:
			return sourceResponse(likesBody), nil
		case 2:
			resp := sourceResponse(`{"result":{"library":{"tracks":[]}}}`)
			resp.StatusCode = 206
			return resp, nil
		case 3:
			return sourceResponse(`{"result":{"library":{"tracks":null}}}`), nil
		case 4:
			return sourceResponse(`{"result":{"library":{"revision":9}}}`), nil
		case 5:
			return sourceResponse(`{"result":{"library":{"tracks":[],"trackCount":1}}}`), nil
		case 6:
			return sourceResponse(`{"result":{"library":{"uid":"43","tracks":[]}}}`), nil
		default:
			return sourceResponse(`{"result":{"library":{"tracks":[]}}}`), nil
		}
	}))
	m := NewSourceModel(ya.NewClient(client))
	m.collection.uid = 42
	m.collection.playlists = []collectionPlaylist{}
	send := func(msg tea.Msg) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		return cmd
	}
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	late := send(toggle)()
	send(keyCode(tea.KeyEnter))
	send(keyCode(tea.KeyEsc))
	send(toggle)
	read := send(toggle)
	send(late)
	require.Nil(t, m.collection.likes)
	for range 5 {
		send(read())
		require.NotContains(t, m.render(), "0 tracks")
		require.Contains(t, m.render(), "r Retry")
		read = send(keyText("r"))
		require.NotNil(t, read)
		require.Nil(t, send(keyText("r")))
	}
	send(read())
	require.Contains(t, m.render(), "0 tracks")
	require.Nil(t, send(keyCode(tea.KeyEnter)))
	require.Contains(t, m.render(), "No liked tracks")
	require.Equal(t, 7, calls)
}

func TestCollectionEscCancelsOneReadBeforeClearingFilter(t *testing.T) {
	m := NewSourceModel(ya.NewClient(nil))
	m.collection.uid = 42
	send := func(msg tea.Msg) {
		m, _ = m.Update(msg)
	}
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	esc := keyCode(tea.KeyEsc)
	send(toggle)
	list := m.collection.listRead
	require.NotNil(t, list)
	send(esc)
	require.Nil(t, m.collection.likesRead)
	require.Same(t, list, m.collection.listRead)
	send(esc)
	require.Nil(t, m.collection.listRead)

	send(toggle)
	send(toggle)
	send(playlistListMsg{read: m.collection.listRead, rows: []collectionPlaylist{{title: "Mix"}}})
	send(likesMsg{read: m.collection.likesRead, err: fmt.Errorf("invalid response")})
	send(keyText("/"))
	send(keyText("M"))
	send(keyCode(tea.KeyEnter))
	send(keyText("r"))
	require.NotNil(t, m.collection.likesRead)
	require.Contains(t, ansi.Strip(m.render()), "Esc Cancel")
	send(esc)
	require.Nil(t, m.collection.likesRead)
	require.NotNil(t, m.collection.matches)
	send(esc)
	require.Nil(t, m.collection.matches)
}

func TestQueueRestartsOnlyCanceledLikes(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	client.SetToken("TOKEN")
	calls := 0
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.RequestURI() {
		case "/users/42/playlists/list":
			return sourceResponse(`{"result":[{"title":"Mix","uid":42,"kind":9}]}`), nil
		case "/users/42/playlists/9":
			return sourceResponse(`{"result":{"tracks":[{"track":{"id":1,"title":"Song","available":true}}]}}`), nil
		default:
			require.Equal(t, likesURL, req.URL.RequestURI())
			calls++
			resp := sourceResponse(likesBody)
			if calls == 2 {
				resp.StatusCode = 401
			}
			return resp, nil
		}
	}))
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	root.tokenModel.uid = 42
	send(TokenOkMsg{})
	batch := send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})().(tea.BatchMsg)
	send(batch[0]())
	late := batch[1]()
	send(keyCode(tea.KeyDown))
	send(send(keyCode(tea.KeyEnter))().(tea.BatchMsg)[0]())
	require.Equal(t, UiStateDownloading, root.initState)
	require.Nil(t, root.sourceModel.collection.likesRead)
	reload := send(send(keyText("b"))())
	send(late)
	require.Nil(t, root.sourceModel.collection.likes)
	send(reload())
	require.Contains(t, root.View().Content, "Session expired")
	require.Nil(t, root.sourceModel.collection.playlists)
	require.Equal(t, 2, calls)
}

func TestOpenLikesFromCachedList(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	client.SetToken("TOKEN")
	var lists, batches int
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.RequestURI() {
		case likesURL:
			lists++
			return sourceResponse(`{"result":{"library":{"tracks":[
				{"id":"7","albumId":9},
				{"track":{"id":8,"title":"Away","available":true}},
				{"id":7,"albumId":"9"},
				{"id":7,"albumId":"10"}
			]}}}`), nil
		case "/users/42/playlists/list":
			return sourceResponse(`{"result":[]}`), nil
		default:
			batches++
			require.Equal(t, "https://api.music.yandex.net/tracks", req.URL.String())
			require.Equal(t, http.MethodPost, req.Method)
			require.Equal(t, "OAuth TOKEN", req.Header.Get("Authorization"))
			require.Equal(t, "application/x-www-form-urlencoded", req.Header.Get("Content-Type"))
			_, ok := req.Context().Deadline()
			require.True(t, ok)
			require.NoError(t, req.ParseForm())
			require.Equal(t, []string{"7:9", "7:10"}, req.PostForm["track-ids"])
			return sourceResponse(`{"result":[
				{"id":"7","title":"Other","albums":[{"id":10}],"available":true},
				{"id":7,"title":"Zoo","albums":[{"id":"11"},{"id":"9"}],"available":true}
			]}`), nil
		}
	}))
	dir := t.TempDir()
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, dir)
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	root.tokenModel.uid = 42
	send(TokenOkMsg{})
	send(tea.PasteMsg{Content: "draft"})
	reads := send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})().(tea.BatchMsg)
	send(reads[0]())
	enter := keyCode(tea.KeyEnter)
	require.Nil(t, send(enter))
	require.Nil(t, send(enter))
	open := send(reads[1]())
	for i := 1; i <= 2; i++ {
		require.NotNil(t, open)
		require.Nil(t, send(enter))
		result := open()
		if batch, ok := result.(tea.BatchMsg); ok {
			result = batch[0]()
		}
		send(result)
		require.Equal(t, UiStateDownloading, root.initState)
		require.False(t, root.downloadModel.isDownloading)
		require.Equal(t, 1, lists)
		require.Equal(t, 1, batches)
		send(keyText("o"))
		rows := root.downloadModel.trackList.VisibleItems()
		require.Len(t, rows, 4)
		for j, title := range []string{"Zoo", "Away", "Zoo", "Other"} {
			require.Equal(t, title, rows[j].(TrackListItem).track.Title)
		}
		require.Equal(t, "9", rows[0].(TrackListItem).track.Albums[0].ID.String())
		require.Equal(t, TrackStatusDuplicate, root.downloadModel.tracksProgress[2].status)
		require.Nil(t, send(send(keyText("b"))()))
		require.Contains(t, root.View().Content, "4 tracks")
		require.Equal(t, "draft", root.sourceModel.urlInput.Value())
		if i == 1 {
			before := root.View().Content
			open = send(enter)
			require.Equal(t, before, root.View().Content)
			require.Nil(t, send(result))
			require.Equal(t, UiStateSelectSource, root.initState)
		}
	}
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
}

func cachedLikesModel(t *testing.T, transport previewTransport, ids ...string) (*Model, func(tea.Msg) tea.Cmd) {
	t.Helper()
	client := utils.NewHttpClient()
	t.Cleanup(client.Cancel)
	client.SetTransport(transport)
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	root.tokenModel.uid = 42
	send(TokenOkMsg{})
	root.sourceModel.collection.playlists = []collectionPlaylist{}
	for _, id := range ids {
		root.sourceModel.collection.likes = append(root.sourceModel.collection.likes, model.CollectionTrack{ID: model.FlexibleID(id)})
	}
	require.Nil(t, send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}))
	return &root, send
}

func TestLikesMissingMetadata(t *testing.T) {
	status, body := 404, `{"result":[]}`
	root, send := cachedLikesModel(t, func(req *http.Request) (*http.Response, error) {
		resp := sourceResponse(body)
		resp.StatusCode = status
		return resp, nil
	}, "1", "2", "1", "3")
	open := func() { send(send(keyCode(tea.KeyEnter))().(tea.BatchMsg)[0]()) }
	open()
	require.Contains(t, root.View().Content, "Liked tracks unavailable")
	status = 200
	open()
	require.Equal(t, UiStateSelectSource, root.initState)
	theme := root.sourceModel.theme
	require.Contains(t, root.View().Content, theme.failure.Background(theme.surface).Render("4 tracks missing metadata"))
	body = `{"result":[{"id":3,"title":"C","available":false},{"id":1,"title":"A","available":true}]}`
	open()
	require.Equal(t, UiStateDownloading, root.initState)
	notice := theme.muted.Render("1 track not in queue: missing metadata")
	require.Contains(t, root.View().Content, notice)
	send(keyText("o"))
	rows := root.downloadModel.tracksProgress
	require.Len(t, rows, 3)
	for i, title := range []string{"A", "A", "C"} {
		require.Equal(t, title, rows[i].track.Title)
	}
	require.Equal(t, TrackStatusNotAvailable, rows[2].status)
	send(send(keyText("b"))())
	require.Contains(t, root.View().Content, "4 tracks")
	body = `{"result":[]}`
	send(send(keyCode(tea.KeyEnter))())
	require.Contains(t, root.View().Content, notice)
	send(tea.WindowSizeMsg{Width: 36, Height: 12})
	require.Contains(t, root.View().Content, "1 omitted: no metadata")
	send(send(keyText("b"))())
	root.initState = UiStateTokenInput
	root.tokenModel.uid = 43
	send(TokenOkMsg{})
	require.Empty(t, root.sourceModel.collection.likesProgress)
}

func TestLikesSecondBatchRecovery(t *testing.T) {
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	for _, key := range []tea.KeyPressMsg{keyText("r"), keyCode(tea.KeyEsc), toggle} {
		t.Run(key.String(), func(t *testing.T) {
			ids := make([]string, 2*source.CollectionBatchSize+1)
			for i := range ids {
				ids[i] = fmt.Sprint(i/source.CollectionBatchSize + 1)
			}
			started := make(chan struct{})
			var requests []string
			root, send := cachedLikesModel(t, func(req *http.Request) (*http.Response, error) {
				if err := req.ParseForm(); err != nil {
					return nil, err
				}
				id := req.PostForm.Get("track-ids")
				requests = append(requests, id)
				if len(requests) == 2 {
					if key.String() == "r" {
						resp := sourceResponse("{}")
						resp.StatusCode = http.StatusTooManyRequests
						return resp, nil
					}
					close(started)
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
				return sourceResponse(fmt.Sprintf(`{"result":[{"id":"%s","title":"Song","available":true}]}`, id)), nil
			}, ids...)
			open := func(key tea.KeyPressMsg) tea.Cmd { return send(key)().(tea.BatchMsg)[0] }
			enter := keyCode(tea.KeyEnter)
			first := open(enter)()
			second := send(first)
			progress := fmt.Sprintf("%d/%d", source.CollectionBatchSize, len(ids))
			require.Contains(t, root.View().Content, progress)
			require.Nil(t, send(first))
			var next tea.Cmd
			if key.String() == "r" {
				c := &root.sourceModel.collection
				c.playlists = nil
				c.listFailure = collectionFailure{label: "Server error", retry: true}
				require.Nil(t, send(second()))
				require.Equal(t, UiStateSelectSource, root.initState)
				view := ansi.Strip(root.View().Content)
				require.Contains(t, view, "Rate limited  r Retry")
				require.Contains(t, view, "Server error")
				require.NotContains(t, view, "Server error  r Retry")
				send(keyText("?"))
				send(keyCode(tea.KeyEsc))
				send(keyCode(tea.KeyHome))
				send(keyCode(tea.KeyPgDown))
				require.Contains(t, ansi.Strip(root.View().Content), "Rate limited  r Retry")
				next = open(key)
				require.Contains(t, root.View().Content, progress)
				require.NotContains(t, ansi.Strip(root.View().Content), "r Retry")
			} else {
				done := make(chan tea.Msg, 1)
				go func() { done <- second() }()
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					t.Fatal("second batch did not start")
				}
				send(key)
				if key.String() == "shift+tab" {
					require.Nil(t, send(toggle))
				}
				next = open(enter)
				select {
				case late := <-done:
					require.ErrorIs(t, late.(sourceOpenMsg).err, context.Canceled)
					require.Nil(t, send(late))
				case <-time.After(3 * time.Second):
					t.Fatal("second batch was not canceled")
				}
				require.Nil(t, send(first))
				require.Contains(t, root.View().Content, progress)
			}
			last := send(next())
			send(last())
			require.Equal(t, UiStateDownloading, root.initState)
			require.Len(t, root.downloadModel.sourceTracks, len(ids))
			require.Equal(t, []string{"1", "2", "2", "3"}, requests)
		})
	}
}

func TestLateLikesUUIDPreservesPlaylistSelection(t *testing.T) {
	const uuid = "aaaaaaaa-0000-0000-0000-000000000001"
	for _, applied := range []bool{false, true} {
		m := NewSourceModel(nil)
		c := &m.collection
		m.collectionOpen, c.uid = true, 42
		c.playlists = playlistRows(42, []model.PlaylistSummary{
			{UUID: uuid, Title: "Mix"},
			{UID: "42", Kind: "3", Title: "Mix"},
			{UID: "42", Kind: "4", Title: "Mix"},
			{UID: "42", Kind: "5", Title: "Other"},
		})
		send := func(msg tea.Msg) { m, _ = m.Update(msg) }
		send(keyCode(tea.KeyEnd))
		send(keyText("/"))
		if applied {
			send(tea.PasteMsg{Content: "Mix"})
			send(keyCode(tea.KeyEnter))
			send(keyCode(tea.KeyDown))
		}
		c.likesRead = &collectionRead{uid: 42, cancel: func() {}}
		send(likesMsg{read: c.likesRead, playlistUUID: uuid, tracks: []model.CollectionTrack{}})
		if applied {
			require.Len(t, c.matches, 2)
			require.Equal(t, "3", c.rows()[c.cursor-1].ref.PlaylistID)
		}
		send(keyCode(tea.KeyEsc))
		require.Equal(t, "5", c.rows()[c.cursor-1].ref.PlaylistID)
	}
}

func TestLateLikesUUIDKeepsClearHintForEmptyFilterResult(t *testing.T) {
	const uuid = "aaaaaaaa-0000-0000-0000-000000000001"
	m := NewSourceModel(nil)
	m.Resize(29, 12)
	c := &m.collection
	m.collectionOpen, c.uid = true, 42
	c.playlists = playlistRows(42, []model.PlaylistSummary{
		{UUID: uuid, Title: "Mix"},
		{UID: "42", Kind: "5", Title: "Other"},
	})
	send := func(msg tea.Msg) { m, _ = m.Update(msg) }
	send(keyCode(tea.KeyEnd))
	send(keyText("/"))
	send(tea.PasteMsg{Content: "Mix"})
	send(keyCode(tea.KeyEnter))
	c.likesRead = &collectionRead{uid: 42, cancel: func() {}}
	send(likesMsg{read: c.likesRead, playlistUUID: uuid, tracks: []model.CollectionTrack{}})
	require.Contains(t, m.render(), "No matches")
	hints := ansi.Strip(m.collectionHints())
	require.Contains(t, hints, "Esc Clear")
	for line := range strings.SplitSeq(hints, "\n") {
		require.LessOrEqual(t, ansi.StringWidth(line), m.width)
	}
	send(keyCode(tea.KeyEsc))
	require.Nil(t, c.matches)
	require.Equal(t, "5", c.rows()[c.cursor-1].ref.PlaylistID)
}

func TestLateLikesUUIDCancelsOpeningOnlyMatch(t *testing.T) {
	const uuid = "aaaaaaaa-0000-0000-0000-000000000001"
	m := NewSourceModel(nil)
	c := &m.collection
	m.collectionOpen, c.uid = true, 42
	c.playlists = playlistRows(42, []model.PlaylistSummary{{UUID: uuid, Title: "Mix"}})
	send := func(msg tea.Msg) { m, _ = m.Update(msg) }
	send(keyCode(tea.KeyEnd))
	send(keyText("/"))
	send(tea.PasteMsg{Content: "Mix"})
	send(keyCode(tea.KeyEnter))
	send(keyCode(tea.KeyEnter))
	require.NotNil(t, m.opening)
	canceled := false
	cancel := m.opening.cancel
	m.opening.cancel = func() { canceled = true; cancel() }
	c.likesRead = &collectionRead{uid: 42, cancel: func() {}}
	send(likesMsg{read: c.likesRead, playlistUUID: uuid, tracks: []model.CollectionTrack{}})
	require.True(t, canceled)
	require.Nil(t, m.opening)
	require.Equal(t, []collectionPlaylist{}, c.playlists)
	require.Equal(t, []collectionPlaylist{}, c.matches)
	require.Zero(t, c.cursor)
	send(keyCode(tea.KeyEsc))
	send(keyCode(tea.KeyEnter))
	require.Contains(t, m.render(), "No liked tracks")
}

func TestLikesKeepOriginals(t *testing.T) {
	root, send := cachedLikesModel(t, func(req *http.Request) (*http.Response, error) {
		require.NoError(t, req.ParseForm())
		require.Equal(t, []string{"1:9", "2:9", "3", "4:9", "5:9"}, req.PostForm["track-ids"])
		return sourceResponse(`{"result":[
			{"id":2,"realId":"20","title":"Replacement","available":true,"albums":[{"id":9}],
			 "substituted":{"id":"2","title":"Original","version":"Live","artists":[{"name":"Band"}],"albums":[],"available":false,"error":"no-rights"}},
			{"id":1,"realId":"1","title":"Moved","available":true,"coverUri":"old","albums":[{"id":10,"title":"Current","coverUri":"current"}]},
			{"id":3,"realId":30,"title":"Missing original","available":true},
			{"id":4,"realId":4,"title":"Ambiguous","available":true,"albums":[{"id":10},{"id":11}]},
			{"id":5,"realId":5,"title":"First","available":true,"albums":[{"id":10}]},
			{"id":5,"realId":5,"title":"Second","available":true,"albums":[{"id":11}]}
		]}`), nil
	}, "1", "2", "3", "4", "5")
	for i := range root.sourceModel.collection.likes {
		if i != 2 {
			root.sourceModel.collection.likes[i].AlbumID = "9"
		}
	}
	send(send(keyCode(tea.KeyEnter))().(tea.BatchMsg)[0]())
	send(keyText("o"))
	rows := root.downloadModel.tracksProgress
	require.Len(t, rows, 2)
	require.Equal(t, "Moved", rows[0].track.Title)
	require.Len(t, rows[0].track.Albums, 1)
	require.Equal(t, "Current", rows[0].track.Albums[0].Title)
	require.Equal(t, "current", rows[0].track.CoverURI)
	require.True(t, rows[0].track.Available)
	require.Equal(t, "Band — Original Live", rows[1].track.DisplayLabel())
	require.Empty(t, rows[1].track.Albums)
	require.Equal(t, TrackStatusNotAvailable, rows[1].status)
}
