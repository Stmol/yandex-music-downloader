package ui

import (
	"net"
	"net/http"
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
		_, list, found := strings.Cut(examples, "Enter  Load   Tab/Esc  Hide")
		require.True(t, found)
		require.Contains(t, list, "https://music.yandex.ru")
		joined := strings.Join(strings.Fields(list), "")
		for _, example := range sourceExamples {
			_, rest, found := strings.Cut(joined, example.path)
			require.True(t, found, "missing example %s", example.path)
			joined = rest
		}
		root, _ = root.Update(keyCode(tea.KeyEsc))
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
		require.Contains(t, m.render(), palette.key.Render("Tab")+"/"+palette.key.Render("Esc")+"  "+palette.primary.Render("Hide"))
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
			require.Equal(t, tt.active, updated.isProcessing)
		})
	}
}

type sourceTrackClient struct {
	source.Client
	calls []string
}

func (c *sourceTrackClient) TrackInfo(id string) (*model.Track, error) {
	c.calls = append(c.calls, id)
	return &model.Track{ID: model.FlexibleID(id), Title: "Track", Available: true}, nil
}

func TestSourceSubmitOnceAfterCorrection(t *testing.T) {
	c := &sourceTrackClient{}
	m := StartUi(nil)
	m.sourceModel = NewSourceModel(c)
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
	require.Empty(t, c.calls)
	root, submit := root.Update(keyCode(tea.KeyEnter))
	root, _ = root.Update(keyCode(tea.KeyTab))
	require.Contains(t, root.View().Content, "Loading...")
	root, repeat := root.Update(keyCode(tea.KeyEnter))
	require.Nil(t, repeat)
	require.NotNil(t, submit)
	for _, cmd := range submit().(tea.BatchMsg) {
		root, _ = root.Update(cmd())
	}
	require.Equal(t, []string{"2"}, c.calls)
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
	m := NewSourceModel(ya.NewClient(client))
	m.urlInput.SetValue("music.yandex.ru/album/1")
	m, submit := m.Update(keyCode(tea.KeyEnter))
	for _, cmd := range submit().(tea.BatchMsg) {
		m, _ = m.Update(cmd())
	}
	require.Equal(t, "DNS lookup failed. Check your connection.", m.errorMsg)
	require.True(t, m.urlInput.Focused())
	m.Resize(29, 12)
	require.Contains(t, ansi.Strip(m.render()), "DNS lookup failed")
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
		failed, _ := root.Update(URLHandleErrorMsg(tt.input))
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
	root, _ := m.Update(TokenOkMsg{})
	failed, _ := root.Update(URLHandleErrorMsg("album missing"))
	require.Equal(t, "Failed to get info: album missing", failed.(Model).sourceModel.errorMsg)
}
