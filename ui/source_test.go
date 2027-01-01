package ui

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestSourceRecognition(t *testing.T) {
	for _, tt := range []struct{ path, kind string }{
		{"/album/1/track/2", "Track"},
		{"/album/1", "Album"},
		{"/artist/170660", "Artist"},
		{"/playlists/4dc94b2f-e96b-2daf-a53c-ce71846901b3", "Playlist"},
		{"/users/user/playlists/123", "Legacy playlist"},
		{"/chart/world", "Chart"},
	} {
		m := NewSourceModel(nil)
		m, _ = m.Update(tea.PasteMsg{Content: "https://music.yandex.ru" + tt.path + "?from=test"})
		view := ansi.Strip(m.render())
		require.Contains(t, view, "Detected: "+tt.kind)
		require.Equal(t, 1, strings.Count(view, "?from=test"))
	}
}

func TestSourceResizeAndExamples(t *testing.T) {
	m := StartUi(nil)
	root, _ := m.Update(TokenOkMsg{})
	root, _ = root.Update(tea.WindowSizeMsg{Width: 29, Height: 12})
	require.LessOrEqual(t, lipgloss.Width(root.View().Content), 29)
	url := "https://music.yandex.ru/album/1/track/2?from=" + strings.Repeat("x", 39)
	root, _ = root.Update(keyCode(tea.KeyF1))
	require.False(t, root.(Model).sourceModel.showExamples)
	root, _ = root.Update(keyCode(tea.KeyTab))
	empty := ansi.Strip(root.View().Content)
	require.LessOrEqual(t, lipgloss.Height(empty), 12)
	require.LessOrEqual(t, lipgloss.Width(empty), 29)
	root, _ = root.Update(tea.PasteMsg{Content: url})
	root, _ = root.Update(keyCode(tea.KeyLeft))
	for _, size := range []tea.WindowSizeMsg{
		{Width: 120, Height: 34}, {Width: 29, Height: 12}, {Width: 32, Height: 12},
		{Width: 36, Height: 12}, {Width: 45, Height: 16},
		{Width: 64, Height: 20}, {Width: 80, Height: 24}, {Width: 120, Height: 34},
	} {
		root, _ = root.Update(size)
		checkSize := func() string {
			view := ansi.Strip(root.View().Content)
			require.LessOrEqual(t, lipgloss.Width(view), size.Width)
			require.LessOrEqual(t, lipgloss.Height(view), size.Height)
			return view
		}
		examples := checkSize()
		require.Contains(t, examples, "xxx")
		require.Contains(t, examples, "Detected: Track")
		require.True(t, root.(Model).sourceModel.urlInput.Focused())
		hints := strings.Join(strings.Fields(examples), " ")
		for _, action := range []string{"Enter Load", "Tab Hide", "Esc Nav", "Shift+Tab"} {
			require.Contains(t, hints, action)
		}
		require.NotContains(t, examples, "q Quit")
		_, list, found := strings.Cut(examples, "https://music.yandex.ru")
		require.True(t, found)
		joined := strings.Join(strings.Fields(list), "")
		for _, example := range sourceExamples {
			_, rest, found := strings.Cut(joined, example.path)
			require.True(t, found, "missing example %s", example.path)
			joined = rest
		}
		root, _ = root.Update(keyCode(tea.KeyTab))
		view := checkSize()
		require.Contains(t, view, "xxx")
		require.Contains(t, view, "Detected: Track")
		require.Contains(t, view, "Tab  Examples")
		require.NotContains(t, view, "F1")
		require.NotContains(t, view, "/chart/world")
		if size.Height >= 20 {
			require.Equal(t, strings.Split(view, "Enter  Load")[0], strings.Split(examples, "Enter  Load")[0])
		}
		field := root.(Model).sourceModel.urlInput
		require.True(t, field.Focused())
		require.Equal(t, url, field.Value())
		require.Equal(t, len(url)-1, field.Position())
		root, _ = root.Update(keyCode(tea.KeyTab))
	}
}

func TestSourceShortcutStyles(t *testing.T) {
	for _, palette := range []*theme{darkTheme, lightTheme} {
		m := NewSourceModel(nil)
		m.setTheme(palette)
		require.True(t, palette.key.GetBold())
		require.False(t, palette.primary.GetBold())
		require.NotEqual(t, palette.primary.GetForeground(), palette.key.GetForeground())
		view := m.render()
		require.Contains(t, view, palette.key.Render("Enter")+"  "+palette.primary.Render("Load"))
		require.Contains(t, view, palette.key.Render("Tab")+"  "+palette.primary.Render("Examples"))
		m, _ = m.Update(keyCode(tea.KeyTab))
		require.Contains(t, m.render(), palette.key.Render("Tab")+"  "+palette.primary.Render("Hide"))
		m, _ = m.Update(keyCode(tea.KeyTab))
		require.False(t, m.showExamples)
		require.True(t, m.urlInput.Focused())
	}
}

func TestSourceKeyModifiers(t *testing.T) {
	for _, tt := range []struct {
		mod    tea.KeyMod
		active bool
	}{
		{tea.ModNumLock, true},
		{tea.ModCapsLock, true},
		{tea.ModNumLock | tea.ModCtrl, false},
		{tea.ModCapsLock | tea.ModShift, false},
	} {
		m := NewSourceModel(nil)
		m.urlInput.SetValue("music.yandex.ru/album/1")
		t.Run("Tab", func(t *testing.T) {
			updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tt.mod})
			require.Equal(t, tt.active, updated.showExamples)
		})
		t.Run("Enter", func(t *testing.T) {
			updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tt.mod})
			require.Equal(t, tt.active, updated.opening != nil)
		})
	}
}

func (m *Model) prepareSourceRead() {
	m.initState = UiStateSelectSource
	m.sourceModel.opening = &sourceRead{cancel: func() {}}
}

func TestSourceSubmitOnceAfterCorrection(t *testing.T) {
	var calls []string
	client := utils.NewHttpClient()
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		return sourceResponse(`{"result":[{"id":"2","title":"Track","available":true}]}`), nil
	}))
	m := StartUi(ya.NewClient(client))
	root, _ := m.Update(TokenOkMsg{})
	root, _ = root.Update(keyCode(tea.KeyTab))
	for _, input := range []string{"", "music.yandex.ru/album/"} {
		root, _ = root.Update(tea.PasteMsg{Content: input})
		require.NotContains(t, root.View().Content, "Invalid URL")
		var cmd tea.Cmd
		root, cmd = root.Update(keyCode(tea.KeyEnter))
		require.Nil(t, cmd)
		require.Contains(t, root.View().Content, "Invalid URL")
	}
	root, _ = root.Update(keyText("1/track/2"))
	root, _ = root.Update(keyText("?"))
	root, _ = root.Update(keyText("q"))
	require.Equal(t, "music.yandex.ru/album/1/track/2?q", root.(Model).sourceModel.urlInput.Value())
	require.Contains(t, root.View().Content, "Detected: Track")
	require.Contains(t, root.View().Content, "/chart/world")
	require.Empty(t, calls)
	root, submit := root.Update(keyCode(tea.KeyEnter))
	root, _ = root.Update(keyCode(tea.KeyTab))
	require.Contains(t, root.View().Content, "Loading...")
	root, repeat := root.Update(keyCode(tea.KeyEnter))
	require.Nil(t, repeat)
	require.NotNil(t, submit)
	for _, cmd := range submit().(tea.BatchMsg) {
		root, _ = root.Update(cmd())
	}
	require.Equal(t, []string{"/tracks/2"}, calls)
	require.Equal(t, UiStateDownloading, root.(Model).initState)
	require.Equal(t, 1, root.(Model).downloadModel.tracksTotalCount)
}

func TestSourceDNSFailure(t *testing.T) {
	client := utils.NewHttpClient()
	client.SetTransport(previewTransport(func(req *http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
			Name: req.URL.Hostname(), Server: "private-resolver", Err: "no such host?sign=SIGNED",
		}}
	}))
	root, _ := StartUi(ya.NewClient(client)).Update(TokenOkMsg{})
	m := root.(Model)
	m.sourceModel.urlInput.SetValue("music.yandex.ru/album/1")
	root, submit := m.Update(keyCode(tea.KeyEnter))
	for _, cmd := range submit().(tea.BatchMsg) {
		root, _ = root.Update(cmd())
	}
	require.Equal(t, "DNS lookup failed. Check your connection.", root.(Model).sourceModel.errorMsg)
	require.True(t, root.(Model).sourceModel.urlInput.Focused())
	root, _ = root.Update(tea.WindowSizeMsg{Width: 29, Height: 12})
	require.Contains(t, ansi.Strip(root.View().Content), "DNS lookup failed")
}

func TestSourceFailureAllowsRetryWithSafeDiagnostic(t *testing.T) {
	m := StartUi(nil)
	m.tokenModel.currentToken = "CURRENT_TOKEN "
	m.sourceModel.urlInput.SetValue("music.yandex.ru/album/1")
	root, _ := m.Update(TokenOkMsg{})
	root, _ = root.Update(keyCode(tea.KeyEnter))
	for _, tt := range []struct{ input, want string }{
		{"rejected CURRENT_TOKEN", "rejected [redacted]"},
		{"Authorization: Basic HEADER_VALUE", "[redacted]"},
		{"OAuth OTHER_VALUE", "[redacted]"},
		{"Bearer OTHER_VALUE", "[redacted]"},
		{"GET https://example.org/?sign=SIGNED", "Check the link and try again."},
		{"HTTP 404: album missing", "HTTP 404: album missing"},
		{"bad\nresponse\x1b[2J", `bad response\x1b[2J`},
	} {
		failed, _ := root.Update(sourceOpenMsg{read: root.(Model).sourceModel.opening, err: errors.New(tt.input)})
		field := failed.(Model).sourceModel
		require.True(t, field.urlInput.Focused())
		require.Equal(t, "Failed to get info: "+tt.want, field.errorMsg)
		require.Contains(t, ansi.Strip(failed.View().Content), field.errorMsg)
		next, retry := failed.Update(keyCode(tea.KeyEnter))
		require.NotNil(t, retry)
		require.Empty(t, next.(Model).sourceModel.errorMsg)
		require.Contains(t, next.View().Content, "Loading...")
	}
}

func TestSourceFailureWithWhitespaceOnlyToken(t *testing.T) {
	m := StartUi(nil)
	m.tokenModel.currentToken = "  "
	m.prepareSourceRead()
	failed, _ := m.Update(sourceOpenMsg{read: m.sourceModel.opening, err: errors.New("album missing")})
	require.Equal(t, "Failed to get info: album missing", failed.(Model).sourceModel.errorMsg)
	failed, _ = failed.Update(tea.WindowSizeMsg{Width: 29, Height: 12})
	failed, _ = failed.Update(keyCode(tea.KeyTab))
	view := ansi.Strip(failed.View().Content)
	for _, label := range []string{"[URL]", "album missing", "Shift+Tab"} {
		require.Contains(t, view, label)
	}
	require.LessOrEqual(t, lipgloss.Width(view), 29)
	require.LessOrEqual(t, lipgloss.Height(view), 12)
}

func TestSourceTabsPreserveDraftAndGuestAccess(t *testing.T) {
	tr := &tokenTransport{}
	m := StartUi(tr.newModel().client)
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	root, _ := m.Update(TokenReadFromFileMsg{})
	root, _ = root.Update(toggle)
	require.NotContains(t, root.View().Content, "My Collection")
	root, skip := root.Update(keyCode(tea.KeyEnter))
	root, finish := root.Update(skip())
	root, _ = root.Update(finish())
	require.Contains(t, ansi.Strip(root.View().Content), "[ Paste URL ]")
	draft := "music.yandex.ru/album/1?" + strings.Repeat("x", 130) + "shift+tab"
	root, _ = root.Update(tea.PasteMsg{Content: draft})
	root, _ = root.Update(keyCode(tea.KeyLeft))
	root, _ = root.Update(keyCode(tea.KeyTab))
	root, _ = root.Update(toggle)
	require.False(t, root.(Model).sourceModel.urlInput.Focused())
	require.Contains(t, ansi.Strip(root.View().Content), "Sign in to browse your collection.")
	root, _ = root.Update(tea.WindowSizeMsg{Width: 29, Height: 12})
	view := ansi.Strip(root.View().Content)
	require.Contains(t, view, "Shift+Tab")
	require.Contains(t, view, "[My Collection]")
	require.LessOrEqual(t, lipgloss.Width(view), 29)
	require.LessOrEqual(t, lipgloss.Height(view), 12)
	root, _ = root.Update(tea.WindowSizeMsg{Width: 27, Height: 12})
	view = ansi.Strip(root.View().Content)
	require.Contains(t, view, "[Collection]")
	require.LessOrEqual(t, lipgloss.Width(view), 27)
	root, _ = root.Update(tea.WindowSizeMsg{Width: 29, Height: 12})
	root, _ = root.Update(tea.PasteMsg{Content: "enter"})
	root, _ = root.Update(toggle)
	field := root.(Model).sourceModel.urlInput
	require.True(t, field.Focused())
	require.Equal(t, draft, field.Value())
	require.Equal(t, len(draft)-1, field.Position())
	require.Contains(t, ansi.Strip(root.View().Content), "/chart/world")
	root, _ = root.Update(toggle)
	root, _ = root.Update(keyCode(tea.KeyEnter))
	require.True(t, root.(Model).sourceModel.urlInput.Focused())
	require.Zero(t, tr.calls)
}

func TestSourceTabsVerifiedAccount(t *testing.T) {
	for _, saved := range []bool{false, true} {
		tr := &tokenTransport{}
		m := StartUi(tr.newModel().client)
		var root tea.Model = m
		var check tea.Cmd
		if saved {
			root, check = root.Update(TokenReadFromFileMsg{Token: "TOKEN_VALID"})
		} else {
			root, _ = root.Update(TokenReadFromFileMsg{})
			root, _ = root.Update(tea.PasteMsg{Content: "TOKEN_VALID"})
			root, check = root.Update(keyCode(tea.KeyEnter))
		}
		root, finish := root.Update(tokenCheckResult(t, check))
		if !saved {
			root, finish = root.Update(keyText("n"))
		}
		root, _ = root.Update(finish())
		require.Equal(t, 1, tr.calls)
		require.Equal(t, 1, root.(Model).sourceModel.collection.uid)
		require.Contains(t, ansi.Strip(root.View().Content), "[ Paste URL ]")
		root, _ = root.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		view := ansi.Strip(root.View().Content)
		for _, label := range []string{"[ My Collection ]", "FAVORITES", "> " + likedIcon + "  Liked Tracks", "MY PLAYLISTS", "Shift+Tab"} {
			require.Contains(t, view, label)
		}
		require.NotContains(t, view, "TOKEN_VALID")
	}
}

func TestCollectionCursorSkipsHeadings(t *testing.T) {
	m := NewSourceModel(nil)
	m.collection = collectionModel{uid: 1, playlists: []collectionPlaylist{{title: "Jazz", count: new(1)}, {title: "Rock", count: new(0)}}}
	m, _ = m.switchTab()
	m, _ = m.Update(keyCode(tea.KeyDown))
	view := ansi.Strip(m.render())
	require.Equal(t, 1, strings.Count(view, "> "))
	require.Contains(t, view, "> ♪  Jazz")
	require.Contains(t, view, "  "+likedIcon+"  Liked Tracks")
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "♪") || strings.Contains(line, likedIcon) {
			require.Equal(t, m.width, lipgloss.Width(line))
		}
	}
	m, _ = m.Update(keyCode(tea.KeyUp))
	require.Contains(t, ansi.Strip(m.render()), "> "+likedIcon+"  Liked Tracks")
}

func TestSourceQuitAndEscape(t *testing.T) {
	root := StartUi(nil)
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := root.Update(msg)
		root = next.(Model)
		return cmd
	}
	send(TokenReadFromFileMsg{})
	send(keyText("q"))
	require.Equal(t, "q", root.tokenModel.inputField.Value())
	send(TokenOkMsg{})
	send(tea.WindowSizeMsg{Width: 29, Height: 12})
	send(keyText("q"))
	require.Equal(t, "q", root.sourceModel.urlInput.Value())
	send(tea.PasteMsg{Content: "x"})
	send(keyCode(tea.KeyLeft))
	require.Contains(t, ansi.Strip(root.View().Content), "> qx")
	send(keyCode(tea.KeyTab))
	send(keyCode(tea.KeyEsc))
	require.False(t, root.sourceModel.showExamples)
	require.False(t, root.sourceModel.urlInput.Focused())
	view := ansi.Strip(root.View().Content)
	for _, hint := range []string{"Enter Edit", "Ctrl+V Paste", "Shift+Tab", "q Quit"} {
		require.Contains(t, view, hint)
	}
	require.NotContains(t, view, "Load")
	require.NotContains(t, view, "> qx")
	require.Contains(t, view, "\n    qx")
	require.LessOrEqual(t, lipgloss.Height(view), 12)
	require.LessOrEqual(t, lipgloss.Width(view), 29)
	toggle := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	send(toggle)
	send(toggle)
	send(keyText("a"))
	send(keyCode(tea.KeyTab))
	require.False(t, root.sourceModel.showExamples)
	require.False(t, root.sourceModel.urlInput.Focused())
	require.Equal(t, "qx", root.sourceModel.urlInput.Value())
	require.Equal(t, 1, root.sourceModel.urlInput.Position())
	send(keyCode(tea.KeyEnter))
	require.True(t, root.sourceModel.urlInput.Focused())
	require.Empty(t, root.sourceModel.errorMsg)
	require.Nil(t, root.sourceModel.opening)
	require.Contains(t, ansi.Strip(root.View().Content), "> qx")
	send(keyCode(tea.KeyEsc))
	send(tea.PasteMsg{Content: "q"})
	require.True(t, root.sourceModel.urlInput.Focused())
	require.Equal(t, "qqx", root.sourceModel.urlInput.Value())
	send(keyCode(tea.KeyEsc))
	cmd := send(keyText("q"))
	require.NotNil(t, cmd)
	require.IsType(t, tea.QuitMsg{}, cmd())
}

func TestQuitInCollection(t *testing.T) {
	for _, state := range []string{"guest", "filtered", "help", "opening"} {
		t.Run(state, func(t *testing.T) {
			root := StartUi(nil)
			root.initState = UiStateSelectSource
			root.sourceModel.collectionOpen = true
			send := func(msg tea.Msg) tea.Cmd {
				next, cmd := root.Update(msg)
				root = next.(Model)
				return cmd
			}
			send(tea.WindowSizeMsg{Width: 29, Height: 12})
			c := &root.sourceModel.collection
			canceled := false
			if state != "guest" {
				c.uid = 42
				c.playlists = []collectionPlaylist{{title: "Quiet"}}
				send(keyText("/"))
				require.NotContains(t, ansi.Strip(root.View().Content), "q Quit")
				send(keyText("q"))
				require.Equal(t, "q", c.filter.Value())
				send(keyCode(tea.KeyEnter))
				require.False(t, c.filter.Focused())
				if state == "help" {
					send(keyText("?"))
				}
				if state == "opening" {
					root.sourceModel.opening = &sourceRead{collection: true, cancel: func() { canceled = true }}
				}
			}
			send(tea.PasteMsg{Content: "q"})
			view := ansi.Strip(root.View().Content)
			require.Contains(t, view, "q Quit")
			require.LessOrEqual(t, lipgloss.Height(view), 12)
			require.LessOrEqual(t, lipgloss.Width(view), 29)
			cmd := send(keyText("q"))
			require.NotNil(t, cmd)
			require.IsType(t, tea.QuitMsg{}, cmd())
			require.Equal(t, state == "opening", canceled)
		})
	}
}
