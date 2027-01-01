package ui

import (
	"fmt"
	"image/color"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	root.sourceModel.collection.likes = []model.CollectionTrack{}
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
	require.Regexp(t, "Jazz 🎶+…🎶+ 0 tracks$", rows[2])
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

func TestPlaylistFilterRanksAndHighlights(t *testing.T) {
	m := NewSourceModel(nil)
	m.collectionOpen, m.collection.uid = true, 42
	for _, title := range []string{"Earth opus", "Top 3", "Top 1", "Top 2", "Road TOP", "T O P", "Тест T o p TOP"} {
		m.collection.playlists = append(m.collection.playlists, collectionPlaylist{title: title})
	}
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(tea.PasteMsg{Content: "TOP"})
	rows := m.collection.rows()
	require.Len(t, rows, 7)
	for i, original := range []int{1, 2, 3, 4, 6, 0, 5} {
		require.Equal(t, m.collection.playlists[original].title, rows[i].title)
	}
	require.Equal(t, []int{11, 12, 13}, rows[4].matched)
	require.Equal(t, []int{0, 2, 4}, rows[6].matched)
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Contains(t, ansi.Strip(m.render()), "> ♪  Top 3")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	require.Equal(t, "Earth opus", m.collection.rows()[0].title)

	rows = filterPlaylists([]collectionPlaylist{{title: "Mix ΟΣ"}, {title: "ος"}, {title: "Ο Σ ος"}}, "ΟΣ")
	require.Len(t, rows, 3)
	require.Equal(t, "ος", rows[0].title)
	require.Equal(t, []int{4, 5}, rows[2].matched)
}

func TestCollectionMatchFocusAndClipping(t *testing.T) {
	m := NewSourceModel(nil)
	m.collectionOpen, m.collection.uid = true, 42
	m.Resize(29, 12)
	title := strings.Repeat("界", 24) + "Ёлка́" + strings.Repeat("🎶", 24)
	m.collection.playlists = []collectionPlaylist{{title: title, count: new(36)}}
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(tea.PasteMsg{Content: "ёлка"})
	row := func() string {
		t.Helper()
		lines := strings.Split(m.renderCollection(), "\n")
		require.Empty(t, lines[2])
		line := lines[4]
		require.Equal(t, m.width, lipgloss.Width(line))
		require.Regexp(t, "界+…Ёлка́…🎶+ +36 tracks$", ansi.Strip(line))
		return line
	}
	highlight := m.theme.active.Underline(true)
	editing := row()
	require.Contains(t, editing, highlight.Render("Ёлка́"))
	require.NotContains(t, ansi.Strip(editing), ">")
	require.NotContains(t, editing, m.theme.focusedControl.Render("> ♪  "))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Nil(t, m.opening)
	applied := row()
	require.Contains(t, applied, m.theme.focusedControl.Render("> ♪  "))
	require.Contains(t, applied, highlight.Background(m.theme.surface).Render("Ёлка́"))
	require.Contains(t, applied, m.theme.muted.Background(m.theme.surface).Render("36 tracks"))
	m.Resize(140, 24)
	require.Contains(t, ansi.Strip(m.renderCollection()), title)
}

func TestCollectionInlineProgress(t *testing.T) {
	require.Equal(t, 1, ansi.StringWidth(likedIcon))
	require.Equal(t, 1, lipgloss.Width(likedIcon))
	m := NewSourceModel(nil)
	m.collectionOpen, m.collection.uid = true, 42
	m.collection.likesRead = &collectionRead{}
	m.collection.pendingLikes = true
	m.Resize(29, 12)
	view := ansi.Strip(m.render())
	require.Equal(t, 1, strings.Count(view, "Loading"))
	require.Contains(t, view, "Esc Cancel")
	require.LessOrEqual(t, lipgloss.Width(view), m.width)

	m.collection.pendingLikes = false
	m.collection.likesRead = nil
	m.collection.likes = make([]model.CollectionTrack, 128)
	m.collection.likesProgress.done = 50
	m.opening = &sourceRead{likes: ya.NewClient(nil)}
	for _, width := range []int{29, 64} {
		m.Resize(width, 20)
		muted := m.theme.muted.Background(m.theme.surface)
		lines := strings.Split(m.renderCollection(), "\n")
		require.Equal(t, m.width, lipgloss.Width(lines[1]))
		require.Contains(t, ansi.Strip(lines[1]), "> "+likedIcon+"  Liked Tracks")
		label := "50/128"
		if width == 64 {
			label = "Metadata " + label
		}
		require.Contains(t, lines[1], muted.Render(label))
		require.Equal(t, 1, strings.Count(m.render(), "50/128"))
		require.Contains(t, ansi.Strip(m.collectionHints()), "Esc Cancel")
	}
	m.opening = nil
	m.collection.notice = collectionFailure{label: "Server error", retry: true}
	row := strings.Split(m.renderCollection(), "\n")[1]
	require.Contains(t, row, m.theme.failure.Background(m.theme.surface).Render("Server error"))
	require.Contains(t, row, m.theme.muted.Background(m.theme.surface).Render("128 tracks"))
	require.Equal(t, 1, strings.Count(ansi.Strip(m.render()), "r Retry"))

	m.collection.likes = m.collection.likes[:0]
	m.openLikes()
	view = ansi.Strip(m.render())
	require.Contains(t, view, "No liked tracks")
	require.NotContains(t, view, "0 tracks")
}

func TestCollectionStatusAndActions(t *testing.T) {
	m := NewSourceModel(nil)
	m.collectionOpen, m.collection.uid = true, 42
	c := &m.collection
	c.playlists = []collectionPlaylist{{title: "Jazz"}}
	m.Resize(33, 12)
	c.likesFailure = collectionFailure{label: "Access denied"}
	require.Contains(t, ansi.Strip(m.render()), "Access denied")

	c.cursor = 1
	c.likesFailure = collectionFailure{label: "Network error", retry: true}
	c.notice = collectionFailure{label: "Server error", retry: true}
	m.Resize(64, 12)
	view := ansi.Strip(m.render())
	require.Contains(t, view, "Network error")
	require.NotContains(t, view, "Enter Retry")
	require.Equal(t, 1, strings.Count(view, "r Retry"))

	c.notice, c.likesFailure = collectionFailure{}, collectionFailure{}
	require.NotContains(t, ansi.Strip(m.render()), "Enter Load")
	c.likesRead = &collectionRead{}
	for width := 22; width <= 29; width++ {
		m.Resize(width, 12)
		view = ansi.Strip(m.render())
		require.Contains(t, view, "Esc")
		require.LessOrEqual(t, lipgloss.Width(view), m.width)
	}
	c.likesRead, c.cursor = nil, 0
	c.likes = make([]model.CollectionTrack, 125)
	c.notice = collectionFailure{label: "Liked tracks unavailable", retry: true}
	require.Contains(t, ansi.Strip(m.render()), "> "+likedIcon+"  Likes ")

	c.likes = make([]model.CollectionTrack, 1000)
	c.notice = collectionOpenFailure(sourceOpenMsg{read: &sourceRead{likes: ya.NewClient(nil)}, skipped: len(c.likes)})
	m.Resize(29, 10)
	view = ansi.Strip(m.render())
	require.Contains(t, view, "1000 missing")
	require.Equal(t, 1, strings.Count(view, "r Retry"))
}

func TestCollectionFilterAndPaging(t *testing.T) {
	root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
	root.initState = UiStateSelectSource
	root.sourceModel.collectionOpen = true
	c := &root.sourceModel.collection
	c.uid = 42
	c.likes = []model.CollectionTrack{}
	c.playlists = []collectionPlaylist{{title: "Other"}}
	for i := 1; i <= 16; i++ {
		c.playlists = append(c.playlists, collectionPlaylist{
			title: fmt.Sprintf("Музыка %02d %s", i, strings.Repeat("я", 80)),
			ref:   &source.Ref{Kind: source.KindLegacyPlaylist, Username: "42", PlaylistID: strconv.Itoa(i)},
		})
	}
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	view := func() string {
		t.Helper()
		v := ansi.Strip(root.View().Content)
		require.LessOrEqual(t, lipgloss.Width(v), root.windowWidth)
		require.LessOrEqual(t, lipgloss.Height(v), root.windowHeight)
		return v
	}
	send(tea.WindowSizeMsg{Width: 29, Height: 12})
	send(keyText("j"))
	send(keyText("/"))
	send(tea.PasteMsg{Content: "jr /?"})
	send(keyCode(tea.KeyLeft))
	send(keyText("f"))
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	send(toggle)
	send(toggle)
	require.Equal(t, "jr /f?", c.filter.Value())
	require.Nil(t, send(keyCode(tea.KeyEnter)))
	require.True(t, c.filter.Focused())
	require.Contains(t, view(), "No matches")
	require.NotContains(t, view(), "> "+likedIcon)
	send(keyCode(tea.KeyEsc))
	require.Contains(t, view(), "> ♪  Other")
	send(tea.WindowSizeMsg{Width: 64, Height: 20})
	send(keyText("/"))
	send(tea.PasteMsg{Content: "мзк"})
	require.Nil(t, send(keyCode(tea.KeyEnter)))
	require.Equal(t, 8, strings.Count(view(), "♪"))
	send(keyText("f"))
	send(keyCode(tea.KeyRight))
	require.Contains(t, view(), "> ♪  Музыка 09")
	send(keyText("?"))
	require.Contains(t, view(), "COLLECTION KEYS")
	require.Contains(t, view(), "source totals")
	require.Contains(t, view(), "playlist titles")
	send(keyCode(tea.KeyEsc))
	require.Contains(t, view(), "/ мзк")
	send(keyCode(tea.KeyEnd))
	require.Equal(t, "16", c.rows()[c.cursor-1].ref.PlaylistID)
	require.NotNil(t, send(keyCode(tea.KeyEnter)))
	send(sourceOpenMsg{read: root.sourceModel.opening, result: source.Result{Tracks: []model.Track{{ID: "1", Title: "Song"}}}})
	require.Equal(t, UiStateDownloading, root.initState)
	send(tea.WindowSizeMsg{Width: 80, Height: 24})
	send(tea.BackgroundColorMsg{Color: color.White})
	send(send(keyText("b"))())
	require.Contains(t, strings.Split(view(), "\n")[2], "[ My Collection ]")
	require.Contains(t, view(), "> ♪  Музыка 16")
	require.Equal(t, 4, strings.Count(view(), "♪"))
	send(keyCode(tea.KeyPgUp))
	require.Contains(t, view(), "> ♪  Музыка 01")
	send(keyCode(tea.KeyHome))
	require.Contains(t, view(), "> "+likedIcon)
	send(keyCode(tea.KeyEsc))
	require.Contains(t, view(), "> ♪  Other")
}

func TestCollectionAndURLInOneSession(t *testing.T) {
	client := utils.NewHttpClient()
	defer client.Cancel()
	var paths []string
	likesFailed := false
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		switch req.URL.Path {
		case "/users/42/playlists/list":
			return sourceResponse(`{"result":[{"uid":42,"kind":3,"title":"Mix"},{"uid":42,"kind":9,"title":"Jazz"}]}`), nil
		case "/users/42/likes/tracks":
			if !likesFailed {
				likesFailed = true
				resp := sourceResponse("{}")
				resp.StatusCode = http.StatusServiceUnavailable
				return resp, nil
			}
			return sourceResponse(`{"result":{"library":{"tracks":[{"id":2}]}}}`), nil
		case "/users/42/playlists/9":
			return sourceResponse(`{"result":{"tracks":[{"track":{"id":1,"title":"Playlist","available":true}}]}}`), nil
		case "/tracks":
			return sourceResponse(`{"result":[{"id":2,"title":"Like","available":true}]}`), nil
		case "/tracks/3":
			return sourceResponse(`{"result":[{"id":3,"title":"Link","available":true}]}`), nil
		default:
			t.Fatalf("unexpected request %s", req.URL.Path)
			return nil, nil
		}
	}))
	root := StartUiWithDownloadDir(ya.NewClient(client), ya.DownloadOptions{}, t.TempDir())
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	enter := keyCode(tea.KeyEnter)
	openAndReturn := func(title string) tea.Msg {
		t.Helper()
		cmd := send(enter)
		require.NotNil(t, cmd)
		msg := cmd().(tea.BatchMsg)[0]()
		send(msg)
		require.Equal(t, UiStateDownloading, root.initState)
		require.False(t, root.downloadModel.isDownloading)
		item := root.downloadModel.trackList.SelectedItem().(TrackListItem)
		require.Equal(t, title, item.track.Title)
		require.False(t, item.marked)
		require.Empty(t, root.downloadModel.marked)
		send(keyCode(tea.KeySpace))
		require.True(t, root.downloadModel.marked[item.uid])
		back := send(send(keyText("b"))())
		require.Equal(t, UiStateSelectSource, root.initState)
		if root.sourceModel.collectionOpen {
			require.Nil(t, back)
		}
		return msg
	}

	root.tokenModel.uid = 42
	send(TokenOkMsg{})
	send(tea.WindowSizeMsg{Width: 80, Height: 24})
	const draft = "https://music.yandex.ru/album/1/track/3"
	send(tea.PasteMsg{Content: draft})
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	for _, read := range send(toggle)().(tea.BatchMsg) {
		send(read())
	}
	require.Contains(t, root.View().Content, "Server error")
	send(keyText("/"))
	send(tea.PasteMsg{Content: "jazz"})
	send(enter)
	send(tea.WindowSizeMsg{Width: 64, Height: 20})
	require.Contains(t, ansi.Strip(root.View().Content), "> ♪  Jazz")
	playlist := openAndReturn("Playlist")
	require.Contains(t, root.View().Content, "/ jazz")
	require.Contains(t, ansi.Strip(root.View().Content), "> ♪  Jazz")
	send(keyCode(tea.KeyHome))
	send(send(keyText("r"))())
	send(playlist)
	openAndReturn("Like")
	require.Contains(t, root.View().Content, "/ jazz")
	send(toggle)
	require.Equal(t, draft, root.sourceModel.urlInput.Value())
	openAndReturn("Link")
	require.Empty(t, root.sourceModel.urlInput.Value())
	require.ElementsMatch(t, []string{
		"/users/42/playlists/list", "/users/42/likes/tracks", "/users/42/playlists/9",
		"/users/42/likes/tracks", "/tracks", "/tracks/3",
	}, paths)
}

func TestCollectionPlaylistMetadata(t *testing.T) {
	const path = "/users/42/playlists/9"
	var paths []string
	root, send := cachedLikesModel(t, func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		if len(paths) == 1 {
			return sourceResponse(`{"result":{"trackCount":3,"tracks":[{"track":{"id":1,"title":"A","available":true}}]}}`), nil
		}
		if len(paths) == 2 {
			return sourceResponse(`{"result":{"trackCount":2,"tracks":[{"id":2},{"id":3}]}}`), nil
		}
		if len(paths) == 3 {
			return sourceResponse(`{"result":[]}`), nil
		}
		if req.URL.Path == path {
			return sourceResponse(`{"result":{"trackCount":5,"tracks":[
				{"track":{"id":1,"title":"A","available":true}},
				{"id":"2","albumId":9},{"id":3},{"id":2,"albumId":"9"},{"id":4}
			]}}`), nil
		}
		require.Equal(t, http.MethodPost, req.Method)
		require.NoError(t, req.ParseForm())
		require.Equal(t, []string{"2:9", "3", "4"}, req.PostForm["track-ids"])
		require.Equal(t, "true", req.PostForm.Get("with-positions"))
		return sourceResponse(`{"result":[
			{"id":3,"title":"Unknown"},{"id":4,"title":"Missing","available":null},
			{"id":2,"title":"B","available":true,"albums":[{"id":9,"trackPosition":{"volume":2,"index":4}}]}
		]}`), nil
	}, "7")
	root.sourceModel.collection.playlists = []collectionPlaylist{{
		ref: &source.Ref{Kind: source.KindLegacyPlaylist, Username: "42", PlaylistID: "9"}, title: "Mix", count: new(3),
	}}
	send(keyCode(tea.KeyDown))
	send(send(keyCode(tea.KeyEnter))().(tea.BatchMsg)[0]())
	require.Equal(t, UiStateSelectSource, root.initState)
	require.Contains(t, ansi.Strip(root.View().Content), "Incomplete playlist")
	send(send(keyText("r"))().(tea.BatchMsg)[0]())
	require.Equal(t, UiStateSelectSource, root.initState)
	require.Contains(t, ansi.Strip(root.View().Content), "2 tracks missing metadata")
	send(send(keyText("r"))().(tea.BatchMsg)[0]())
	require.Equal(t, []string{path, path, "/tracks", path, "/tracks"}, paths)
	require.Equal(t, UiStateDownloading, root.initState)
	require.Contains(t, root.View().Content, "2 tracks not in queue: missing metadata")
	send(keyText("o"))
	rows := root.downloadModel.trackList.VisibleItems()
	require.Len(t, rows, 3)
	for i, title := range []string{"A", "B", "B"} {
		require.Equal(t, title, rows[i].(TrackListItem).track.Title)
	}
	require.Equal(t, model.TrackPosition{Volume: 2, Index: 4}, rows[1].(TrackListItem).track.Albums[0].TrackPosition)
}

func TestSourceTabsKeepTopPadding(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{
		{Width: 45, Height: 20}, {Width: 48, Height: 18}, {Width: 64, Height: 18}, {Width: 80, Height: 18},
		{Width: 64, Height: 20}, {Width: 80, Height: 24}, {Width: 120, Height: 34},
	} {
		root := StartUi(nil)
		root.tokenModel.uid = 42
		send := func(msg tea.Msg) {
			next, _ := root.Update(msg)
			root = next.(Model)
		}
		check := func(active string) {
			t.Helper()
			view := ansi.Strip(root.View().Content)
			require.LessOrEqual(t, lipgloss.Height(view), size.Height)
			require.LessOrEqual(t, lipgloss.Width(view), size.Width)
			require.True(t, strings.HasPrefix(view, "\n\n"), "%dx%d\n%s", size.Width, size.Height, view)
			require.Contains(t, strings.Split(view, "\n")[2], "[ "+active+" ]")
			require.Contains(t, view, "Shift+Tab")
		}
		toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		send(TokenOkMsg{})
		send(size)
		check("Paste URL")
		send(keyCode(tea.KeyTab))
		check("Paste URL")
		send(toggle)
		check("My Collection")
		c := &root.sourceModel.collection
		send(likesMsg{read: c.likesRead, tracks: []model.CollectionTrack{}})
		rows := make([]collectionPlaylist, 50)
		for i := range rows {
			rows[i].title = fmt.Sprintf("Mix %d", i)
		}
		send(playlistListMsg{read: c.listRead, rows: rows})
		check("My Collection")
		send(keyText("?"))
		check("My Collection")
		send(keyCode(tea.KeyEsc))
		send(keyText("/"))
		send(keyText("Mix"))
		check("My Collection")
		send(toggle)
		check("Paste URL")
		send(toggle)
		check("My Collection")
	}
}
