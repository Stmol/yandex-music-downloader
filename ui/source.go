package ui

import (
	"fmt"
	"strings"
	"ya-music/source"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type (
	SourceSubmitMsg struct {
		Tracks        []model.Track
		SkippedAlbums []source.SkippedAlbum
	}

	URLHandleErrorMsg string
)

type SourceModel struct {
	theme        *theme
	client       source.Client
	urlInput     textinput.Model
	errorMsg     string
	spinner      spinner.Model
	isProcessing bool
	showExamples bool
	width        int
}

func NewSourceModel(client source.Client) SourceModel {
	urlInput := textinput.New()
	urlInput.Placeholder = "Enter URL"
	urlInput.CharLimit = 256
	urlInput.Focus()

	s := spinner.New()
	s.Spinner = spinner.Dot

	m := SourceModel{
		client:   client,
		urlInput: urlInput,
		spinner:  s,
	}
	m.Resize(80, 24)
	m.setTheme(darkTheme)
	return m
}

func (m *SourceModel) setTheme(t *theme) {
	m.theme = t
	m.urlInput.SetStyles(t.input)
	m.spinner.Style = t.accent
}

func (m *SourceModel) Resize(width, height int) {
	m.width = max(minInputWidth, width-marginLeftStyle.GetHorizontalMargins())
	resizeInput(&m.urlInput, m.width)
}

func (m SourceModel) Init() tea.Cmd {
	return textinput.Blink
}

// Reset clears the URL field and errors so the source screen is ready for a new link (e.g. after Back to URL).
func (m *SourceModel) Reset() tea.Cmd {
	m.showExamples = false
	m.urlInput.SetValue("")
	m.errorMsg = ""
	m.isProcessing = false
	return m.urlInput.Focus()
}

func (m SourceModel) Update(msg tea.Msg) (SourceModel, tea.Cmd) {
	key, pressed := msg.(tea.KeyPressMsg)
	if m.showExamples {
		if pressed && (key.Code == tea.KeyEsc || key.String() == "tab") {
			m.showExamples = false
			return m, m.urlInput.Focus()
		}
		return m, nil
	}
	if pressed && !m.isProcessing {
		switch key.String() {
		case "tab":
			m.showExamples = true
			m.urlInput.Blur()
			return m, nil
		case "enter":
			return m.handleEnterKey()
		}
	}

	var cmd tea.Cmd
	switch msg := msg.(type) {
	case SourceSubmitMsg:
		m.isProcessing = false
		cmd = m.urlInput.Focus()
	case URLHandleErrorMsg:
		m.isProcessing = false
		detail := string(msg)
		if strings.Contains(detail, "://") || strings.Contains(detail, "?") || strings.Contains(detail, "music.yandex.") {
			detail = "Check the link and try again."
		} else {
			detail = strings.ReplaceAll(queueDiagnostic(detail), "\n", " ")
		}
		m.errorMsg = fmt.Sprintf("Failed to get info: %s", detail)
		cmd = m.urlInput.Focus()
	case spinner.TickMsg:
		if m.isProcessing {
			m.spinner, cmd = m.spinner.Update(msg)
		}
	default:
		before := m.urlInput.Value()
		m.urlInput, cmd = m.urlInput.Update(msg)
		if before != m.urlInput.Value() {
			m.errorMsg = ""
		}
	}
	return m, cmd
}

func (m SourceModel) handleEnterKey() (SourceModel, tea.Cmd) {
	input := strings.TrimSpace(m.urlInput.Value())
	ref, err := source.Parse(input)
	if err != nil {
		m.errorMsg = "Invalid URL. Check the link."
		return m, nil
	}
	m.errorMsg = ""
	m.isProcessing = true
	m.urlInput.Blur()
	return m, tea.Batch(m.handleURL(ref), m.spinner.Tick)
}

func (m *SourceModel) handleURL(ref *source.Ref) tea.Cmd {
	return func() tea.Msg {
		result, err := source.ResolveRef(m.client, ref)
		if err != nil {
			return URLHandleErrorMsg(err.Error())
		}
		return SourceSubmitMsg{Tracks: result.Tracks, SkippedAlbums: result.SkippedAlbums}
	}
}

var sourceExamples = []struct {
	kind       source.Kind
	name, path string
}{
	{source.KindTrack, "Track", "/album/1231231/track/12312345"},
	{source.KindAlbum, "Album", "/album/1231231"},
	{source.KindArtist, "Artist", "/artist/170660"},
	{source.KindPlaylistUUID, "Playlist", "/playlists/4dc94b2f-e96b-2daf-a53c-ce71846901b3"},
	{source.KindLegacyPlaylist, "Legacy playlist", "/users/user/playlists/123"},
	{source.KindChart, "Chart", "/chart/world"},
}

func (m SourceModel) renderExamples() string {
	const host = "https://music.yandex.ru"
	lines := []string{m.theme.active.Render("URL EXAMPLES")}
	if m.width < 84 {
		intro := "Start with " + host
		if ansi.StringWidth(intro) > m.width {
			intro = host
		}
		lines = append(lines, m.theme.primary.Render(intro))
		for _, example := range sourceExamples {
			lines = append(lines, m.theme.primary.Render(ansi.Hardwrap(example.path, m.width, false)))
		}
	} else {
		for _, example := range sourceExamples {
			lines = append(lines, m.theme.muted.Render(example.name+": ")+m.theme.primary.Render(host+example.path))
		}
	}
	back := m.theme.key.Render("Tab") + "/" + m.theme.key.Render("Esc") + "  " + m.theme.primary.Render("Back to URL")
	return strings.Join(append(lines, back), "\n")
}

func (m SourceModel) render() string {
	if m.showExamples {
		return m.renderExamples()
	}
	s := m.theme.renderScreenHeader("SOURCE", "Paste a Yandex Music link") + "\n\n" + m.urlInput.View()
	if m.isProcessing {
		return s + "\n\n" + m.spinner.View() + " Loading..."
	}

	if m.errorMsg != "" {
		s += "\n" + m.theme.failure.Render(ansi.Truncate(m.errorMsg, m.width, "…"))
	} else if ref, err := source.Parse(strings.TrimSpace(m.urlInput.Value())); err == nil {
		for _, example := range sourceExamples {
			if ref.Kind == example.kind {
				s += "\n" + m.theme.success.Render("Detected: "+example.name)
				break
			}
		}
	} else {
		s += "\n" + m.theme.muted.Render(ansi.Wrap("Track · Album · Artist · Playlist · Chart", m.width, ""))
	}
	load := m.theme.key.Render("Enter") + "  " + m.theme.primary.Render("Load")
	examples := m.theme.key.Render("Tab") + "  " + m.theme.primary.Render("Examples")
	return s + "\n\n" + load + "   " + examples
}
