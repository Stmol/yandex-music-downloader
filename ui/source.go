package ui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"ya-music/source"
	"ya-music/ya"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type sourceRead struct {
	cancel     context.CancelFunc
	collection bool
	likes      *ya.Client
	cached     bool
}

type sourceOpenMsg struct {
	unauthorized bool
	read         *sourceRead
	result       source.Result
	err          error
	likesEnd     int
	skipped      int
}

type SourceModel struct {
	theme          *theme
	client         *ya.Client
	collectionOpen bool
	collection     collectionModel
	urlInput       textinput.Model
	urlWasBlurred  bool // Remember the URL mode while the collection is open.
	errorMsg       string
	spinner        spinner.Model
	opening        *sourceRead
	showExamples   bool
	width          int
	height         int
}

func NewSourceModel(client *ya.Client) SourceModel {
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
	m.collection = newCollection(0)
	m.Resize(80, 24)
	m.setTheme(darkTheme)
	return m
}

func (m *SourceModel) setTheme(t *theme) {
	m.theme = t
	m.urlInput.SetStyles(t.input)
	m.collection.filter.SetStyles(t.input)
	m.spinner.Style = t.accent
}

func (m *SourceModel) Resize(width, height int) {
	m.height = height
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
	return m.urlInput.Focus()
}

func (m SourceModel) navigatingURL() bool {
	return !m.collectionOpen && m.opening == nil && !m.urlInput.Focused()
}

func (m SourceModel) canQuit() bool {
	if m.collectionOpen {
		return !m.collection.filter.Focused()
	}
	return m.navigatingURL()
}

func (m SourceModel) Update(msg tea.Msg) (SourceModel, tea.Cmd) {
	key, pressed := msg.(tea.KeyPressMsg)
	if pressed && key.String() == "shift+tab" {
		return m.switchTab()
	}
	if result, ok := msg.(likesMsg); ok {
		c := &m.collection
		if m.collectionOpen && result.read != nil && result.read == c.likesRead && result.read.uid == c.uid {
			pending := c.pendingLikes
			c.cancelLikes()
			if result.err == nil {
				c.likes, c.likesUUID = result.tracks, result.playlistUUID
				m.excludeLikedPlaylist()
				if pending {
					cmd := m.openLikes()
					return m, cmd
				}
			} else if !m.expireCollectionIfUnauthorized(result.unauthorized) {
				c.likesFailure = collectionError(result.err, "Liked tracks unavailable")
			}
		}
		return m, nil
	}
	if result, ok := msg.(playlistListMsg); ok {
		c := &m.collection
		if m.collectionOpen && result.read != nil && result.read == c.listRead && result.read.uid == c.uid {
			c.cancelList()
			if result.err == nil {
				c.playlists = result.rows
				m.excludeLikedPlaylist()
			} else if !m.expireCollectionIfUnauthorized(result.unauthorized) {
				c.listFailure = collectionError(result.err, "Playlist unavailable")
			}
		}
		return m, nil
	}
	if m.opening != nil {
		if pressed && key.String() == "esc" {
			m.cancelOpen()
			if !m.collectionOpen {
				cmd := m.urlInput.Focus()
				return m, cmd
			}
		}
		if tick, ok := msg.(spinner.TickMsg); ok {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(tick)
			return m, cmd
		}
		return m, nil
	}
	if m.collectionOpen {
		return m.updateCollection(msg)
	}
	if !m.urlInput.Focused() {
		if pressed && key.String() == "enter" {
			cmd := m.urlInput.Focus()
			return m, cmd
		}
		if _, pasted := msg.(tea.PasteMsg); !pasted {
			return m, nil
		}
		m.urlInput.Focus()
	}
	if pressed {
		switch key.String() {
		case "tab":
			m.showExamples = !m.showExamples
			return m, nil
		case "esc":
			m.showExamples = false
			m.urlInput.Blur()
			return m, nil
		case "enter":
			return m.handleEnterKey()
		}
	}

	before := m.urlInput.Value()
	var cmd tea.Cmd
	m.urlInput, cmd = m.urlInput.Update(msg)
	if before != m.urlInput.Value() {
		m.errorMsg = ""
	}
	return m, cmd
}

func (m *SourceModel) cancelOpen() {
	if m.opening != nil {
		m.opening.cancel()
		m.opening = nil
	}
}

func (m *SourceModel) failOpen(err error, token string) tea.Cmd {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		m.errorMsg = "DNS lookup failed. Check your connection."
	} else {
		detail := redactToken(err.Error(), token)
		if strings.Contains(detail, "://") || strings.Contains(detail, "?") || strings.Contains(detail, "music.yandex.") {
			detail = "Check the link and try again."
		} else {
			detail = strings.ReplaceAll(queueDiagnostic(detail), "\n", " ")
		}
		m.errorMsg = fmt.Sprintf("Failed to get info: %s", detail)
	}
	return m.urlInput.Focus()
}

func (m SourceModel) handleEnterKey() (SourceModel, tea.Cmd) {
	input := strings.TrimSpace(m.urlInput.Value())
	ref, err := source.Parse(input)
	if err != nil {
		m.errorMsg = "Invalid URL. Check the link."
		return m, nil
	}
	m.errorMsg = ""
	m.urlInput.Blur()
	cmd := m.openRef(ref)
	return m, cmd
}

func (m *SourceModel) openRef(ref *source.Ref) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	read := &sourceRead{cancel: cancel, collection: m.collectionOpen}
	m.opening = read
	client := m.client
	return tea.Batch(func() tea.Msg {
		defer cancel()
		scoped := client.WithContext(ctx)
		msg := sourceOpenMsg{read: read}
		if read.collection {
			entries, err := scoped.CollectionPlaylist(ref.PlaylistUUID, ref.Username, ref.PlaylistID)
			if err != nil {
				msg.err = err
			} else {
				msg.result.Tracks, msg.err = source.ResolveCollectionPlaylist(ctx, entries, scoped.Tracks)
				msg.skipped = len(entries) - len(msg.result.Tracks)
			}
		} else {
			msg.result, msg.err = source.ResolveRefContext(ctx, scoped, ref)
		}
		msg.unauthorized = scoped.APIUnauthorized()
		return msg
	}, m.spinner.Tick)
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
	var lines []string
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
	return strings.Join(lines, "\n")
}

const sourceMastheadRows = 3 // Two logo rows and the gap above the form.

func (m SourceModel) render() string {
	if m.collectionOpen {
		return m.withTabs(m.renderCollection())
	}
	title := m.theme.primary.Bold(true).Render("Paste a Yandex Music link")
	if m.navigatingURL() {
		m.urlInput.Prompt = strings.Repeat(" ", lipgloss.Width(m.urlInput.Prompt))
	}
	input := m.urlInput.View()
	if m.opening != nil {
		return m.withTabs(title + "\n\n" + input + "\n\n" + m.spinner.View() + " Loading...\n" + m.tabHints(m.theme.key.Render("Esc")+"  Cancel"))
	}

	status := m.theme.muted.Render(ansi.Wrap("Track · Album · Artist · Playlist · Chart", m.width, ""))
	if m.errorMsg != "" {
		status = m.theme.failure.Render(ansi.Truncate(m.errorMsg, m.width, "…"))
	} else if ref, err := source.Parse(strings.TrimSpace(m.urlInput.Value())); err == nil {
		for _, example := range sourceExamples {
			if ref.Kind == example.kind {
				status = m.theme.success.Render("Detected: " + example.name)
				break
			}
		}
	}
	var keys string
	if m.urlInput.Focused() {
		tab := "Examples"
		if m.showExamples {
			tab = "Hide"
		}
		keys = m.theme.key.Render("Enter") + "  " + m.theme.primary.Render("Load") +
			"   " + m.theme.key.Render("Tab") + "  " + m.theme.primary.Render(tab)
	} else {
		keys = m.theme.key.Render("Enter") + " " + m.theme.primary.Render("Edit")
		if m.width >= len("Enter Edit   Ctrl+V Paste") {
			keys += "   " + m.theme.key.Render("Ctrl+V") + " " + m.theme.primary.Render("Paste")
		}
	}
	if lipgloss.Width(keys) > m.width {
		keys = strings.ReplaceAll(keys, "  ", " ")
	}
	hints := m.tabHints(keys)
	list := ""
	if m.showExamples {
		list = "\n" + m.renderExamples()
	}
	form := title + "\n\n" + input + "\n" + status + "\n\n" + hints
	bodyHeight := m.height
	if list != "" {
		bodyHeight -= sourceMastheadRows
		if lipgloss.Height(form+list) > bodyHeight {
			form = strings.Join([]string{title, input, status, hints}, "\n")
		}
	}
	if lipgloss.Height(form+list) > bodyHeight {
		available := m.height + rootTopPadding
		if lipgloss.Height(input+"\n"+status+"\n"+hints+list) > available {
			// At 29x12 the examples need nine rows of their own.
			if m.errorMsg != "" {
				status = m.theme.failure.Render(strings.TrimPrefix(m.errorMsg, "Failed to get info: "))
			}
			status, _, _ = strings.Cut(status, "\n")
			status = ansi.Truncate(status, m.width-11, "…") + "  " + m.theme.key.Render("Shift+Tab")
			hints = m.theme.key.Render("Enter") + " Load " + m.theme.key.Render("Tab") + " Hide " + m.theme.key.Render("Esc") + " Nav"
		}
		footer := "\n" + status + "\n" + hints
		if lipgloss.Height(input+footer+list) >= available {
			// Render the active tab in the prompt when the header cannot fit.
			m.urlInput.Prompt = "[URL] "
			m.urlInput.SetWidth(m.width - len(m.urlInput.Prompt) - 1)
			refreshInputViewport(&m.urlInput)
			input = m.urlInput.View()
		}
		form = input + footer
	} else if list != "" && lipgloss.Height(form+list) < bodyHeight {
		list = "\n" + list
	}
	return m.withTabs(form + list)
}

func (m SourceModel) switchTab() (SourceModel, tea.Cmd) {
	if !m.collectionOpen {
		m.urlWasBlurred = m.navigatingURL()
	}
	m.cancelOpen()
	m.collectionOpen = !m.collectionOpen
	if m.collectionOpen {
		m.urlInput.Blur()
		cmd := m.resumeCollection()
		return m, cmd
	}
	m.collection.help = false
	m.collection.cancelReads()
	if m.urlWasBlurred {
		return m, nil
	}
	cmd := m.urlInput.Focus()
	return m, cmd
}

func (m SourceModel) quitHint() string {
	return m.theme.key.Render("q") + " " + m.theme.primary.Render("Quit")
}

func (m SourceModel) tabHints(keys string) string {
	hint := m.theme.key.Render("Shift+Tab")
	action := ""
	if m.canQuit() {
		action = "   " + m.quitHint()
	} else if !m.collectionOpen && m.opening == nil {
		action = "   " + m.theme.key.Render("Esc") + " " + m.theme.primary.Render("Navigate")
	}
	if lipgloss.Width(hint+action)+len(" Switch tab") <= m.width {
		hint += " " + m.theme.primary.Render("Switch tab")
	}
	hint += action
	if lipgloss.Width(keys)+3+lipgloss.Width(hint) > m.width {
		return keys + "\n" + hint
	}
	return keys + "   " + hint
}

func (m SourceModel) withTabs(body string) string {
	compact := m.width < len("[ Paste URL ]    My Collection  ")
	tab := func(label string, active bool) string {
		if compact {
			if active {
				return m.theme.active.Render("[" + label + "]")
			}
			return m.theme.muted.Render(label)
		}
		if active {
			return m.theme.active.Render("[ " + label + " ]")
		}
		return m.theme.muted.Render("  " + label + "  ")
	}
	tabs := tab("Paste URL", !m.collectionOpen) + "  " + tab("My Collection", m.collectionOpen)
	if lipgloss.Width(tabs) > m.width {
		tabs = tab("URL", !m.collectionOpen) + "  " + tab("Collection", m.collectionOpen)
	}
	spare := m.height + rootTopPadding - lipgloss.Height(body)
	if spare >= sourceMastheadRows && lipgloss.Width(m.theme.logo)+3+lipgloss.Width(tabs) <= m.width {
		return lipgloss.JoinHorizontal(lipgloss.Top, m.theme.logo, "   ", tabs) + "\n\n" + body
	}
	if spare > 0 {
		return tabs + strings.Repeat("\n", min(2, spare)) + body
	}
	return body
}
