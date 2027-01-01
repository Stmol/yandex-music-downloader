package ui

import (
	"fmt"
	"strings"

	"ya-music/utils"
	"ya-music/ya"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

type UiState int

const (
	UiStateTokenInput UiState = iota
	UiStateSelectSource
	UiStateDownloading

	minInputWidth  = 20
	rootTopPadding = 2
)

// BackToURLMsg is sent when the user chooses to leave the download screen and return to URL input.
type BackToURLMsg struct {
	generation uint64
}

type ShutdownRequestedMsg struct {
	Reason string
}

type fieldPasteMsg struct {
	target  string
	session uint64
	result  tea.Msg
}

type Model struct {
	pasteSession  uint64
	initState     UiState
	tokenModel    TokenModel
	sourceModel   SourceModel
	downloadModel DownloadModel
	windowWidth   int
	windowHeight  int
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.tokenModel.Init(), tea.RequestBackgroundColor)
}

func (m *Model) pasteTarget() string {
	switch m.initState {
	case UiStateTokenInput:
		if m.tokenModel.inputField.Focused() {
			return "token"
		}
	case UiStateSelectSource:
		if m.sourceModel.collectionOpen {
			if m.sourceModel.collection.filter.Focused() {
				return "playlists"
			}
		} else if m.sourceModel.urlInput.Focused() {
			return "url"
		}
	case UiStateDownloading:
		if m.downloadModel.isFiltering() {
			return "tracks"
		}
	}
	return ""
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m.update(msg, textinput.Paste)
}

func (m Model) update(msg tea.Msg, readClipboard tea.Cmd) (tea.Model, tea.Cmd) {
	// Focus before binding the clipboard read to a field and paste session.
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+v" &&
		m.initState == UiStateSelectSource && m.sourceModel.navigatingURL() {
		m.sourceModel.urlInput.Focus()
		m.pasteSession++
	}
	next, cmd := m.dispatch(msg, readClipboard)
	if next.pasteTarget() != m.pasteTarget() {
		next.pasteSession++
	}
	return next, cmd
}

func (m Model) dispatch(msg tea.Msg, readClipboard tea.Cmd) (Model, tea.Cmd) {
	var cmds []tea.Cmd

	// Message values can contain OAuth tokens, pasted text or keystrokes.
	utils.Debug(fmt.Sprintf("Update: %T", msg))

	// A delayed clipboard read must never move masked input into a visible field.
	if paste, ok := msg.(fieldPasteMsg); ok {
		if paste.session != m.pasteSession || paste.target != m.pasteTarget() {
			return m, nil
		}
		msg = paste.result
	}

	switch msg := msg.(type) {
	case tea.BlurMsg:
		m.downloadModel.windowBlurred = m.downloadModel.notifications
		return m, nil
	case tea.FocusMsg, tea.ResumeMsg:
		m.downloadModel.windowBlurred = false
		return m, nil

	case tea.BackgroundColorMsg:
		t := darkTheme
		if msg.Color != nil && !msg.IsDark() {
			t = lightTheme
		}
		m.tokenModel.setTheme(t)
		m.sourceModel.setTheme(t)
		m.downloadModel.setTheme(t)
		return m, nil

	case tea.ColorProfileMsg:
		m.downloadModel.hasColor = msg.Profile >= colorprofile.ANSI
		cmd := m.downloadModel.syncCover()
		return m, cmd

	case tea.WindowSizeMsg:
		m.windowWidth = msg.Width
		m.windowHeight = msg.Height
		m.resizeToWindow()
		cmd := m.downloadModel.syncCover()
		return m, cmd

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m.handleShutdown("ctrl_c")
		}
		if msg.String() == "q" && m.initState == UiStateSelectSource && m.sourceModel.canQuit() {
			return m.handleShutdown("quit_shortcut")
		}
		if msg.String() == "ctrl+v" {
			target := m.pasteTarget()
			if target == "" {
				return m, nil
			}
			session := m.pasteSession
			return m, func() tea.Msg { return fieldPasteMsg{target, session, readClipboard()} }
		}

	case BackToURLMsg:
		if m.initState != UiStateDownloading || msg.generation != m.downloadModel.sessionGeneration {
			return m, nil
		}
		m.initState = UiStateSelectSource
		m.downloadModel.Reset()
		m.resizeToWindow()
		if m.sourceModel.collectionOpen {
			cmd := m.sourceModel.resumeCollection()
			return m, cmd
		}
		cmd := m.sourceModel.Reset()
		return m, cmd

	case TokenOkMsg:
		if m.initState != UiStateTokenInput {
			return m, nil
		}
		m.initState = UiStateSelectSource
		m.resizeToWindow()
		m.sourceModel.cancelOpen()
		m.sourceModel.collection.cancelReads()
		m.sourceModel.collection = newCollection(m.tokenModel.uid)
		m.sourceModel.collection.filter.SetStyles(m.sourceModel.theme.input)
		cmds = append(cmds, m.sourceModel.Init())

	case sourceOpenMsg:
		if m.initState != UiStateSelectSource || msg.read == nil || msg.read != m.sourceModel.opening || msg.read.collection != m.sourceModel.collectionOpen {
			return m, nil
		}
		if msg.read.likes != nil && msg.err == nil {
			likes := &m.sourceModel.collection.likesProgress
			if msg.likesEnd <= likes.done {
				return m, nil
			}
			likes.done = msg.likesEnd
			likes.tracks = append(likes.tracks, msg.result.Tracks...)
			if likes.done < len(m.sourceModel.collection.likes) {
				cmd := m.sourceModel.nextLikesBatch()
				return m, cmd
			}
			msg.result.Tracks = likes.tracks
			msg.skipped = likes.done - len(likes.tracks)
			if len(likes.tracks) == 0 {
				*likes = likesProgress{} // Allow a fresh read when no queue could be built.
			}
		}
		m.sourceModel.cancelOpen()
		if m.sourceModel.expireCollectionIfUnauthorized(msg.unauthorized) && msg.read.collection {
			return m, nil
		}
		if msg.read.collection {
			if failure := collectionOpenFailure(msg); failure.label != "" {
				m.sourceModel.collection.notice = failure
				return m, nil
			}
		}
		if msg.err != nil {
			cmd := m.sourceModel.failOpen(msg.err, m.tokenModel.currentToken)
			return m, cmd
		}

		m.sourceModel.collection.cancelReads()
		m.initState = UiStateDownloading
		m.downloadModel.AddTracks(msg.result.Tracks)
		m.downloadModel.skippedTracks = msg.skipped
		m.downloadModel.SetSkippedAlbums(msg.result.SkippedAlbums)
		m.resizeToWindow()

		cmds = append(cmds, m.downloadModel.Init())

	case ShutdownRequestedMsg:
		return m.handleShutdown(msg.Reason)
	}

	switch m.initState {
	case UiStateSelectSource:
		newSourceModel, newCmd := m.sourceModel.Update(msg)
		m.sourceModel = newSourceModel
		cmds = append(cmds, newCmd)

	case UiStateDownloading:
		if event, ok := msg.(DownloadProgressUpdateMsg); ok {
			if event.completed && event.events == m.downloadModel.sessionEvents {
				m.sourceModel.expireCollectionIfUnauthorized(m.sourceModel.client.APIUnauthorized())
			}
			if event.progress.errMsg != "" {
				event.progress.errMsg = redactToken(event.progress.errMsg, m.tokenModel.currentToken)
				msg = event
			}
		}
		newDownloadModel, newCmd := m.downloadModel.Update(msg)
		m.downloadModel = newDownloadModel
		cmds = append(cmds, newCmd)

	case UiStateTokenInput:
		newTokenModel, newCmd := m.tokenModel.Update(msg)
		m.tokenModel = newTokenModel
		cmds = append(cmds, newCmd)
	}

	return m, tea.Batch(cmds...)
}

// A provider may echo the bare token without whitespace from the input field.
func redactToken(detail, token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return detail
	}
	return strings.ReplaceAll(detail, token, "[redacted]")
}

func (m Model) View() tea.View {
	var content string

	switch m.initState {
	case UiStateDownloading:
		content = m.downloadModel.render()
	case UiStateSelectSource:
		content = marginLeftStyle.Render(m.sourceModel.render())
	case UiStateTokenInput:
		content = marginLeftStyle.Render(m.tokenModel.render())
	}
	if m.initState == UiStateTokenInput || m.initState == UiStateSelectSource {
		padding := rootTopPadding
		if m.windowHeight > 0 {
			padding = min(padding, max(0, m.windowHeight-lipgloss.Height(content)))
		}
		content = strings.Repeat("\n", padding) + content
	}

	view := tea.NewView(content)
	view.AltScreen = true
	d := &m.downloadModel
	// OnlyWhenUnfocused alone also allows notifications when focus is unknown.
	view.ReportFocus = d.notifications
	if m.initState == UiStateDownloading {
		view.Images = d.coverImages()
	}
	if m.initState == UiStateDownloading && d.isDownloading && !d.shutdownRequested && d.sessionTotal > 0 {
		view.ProgressBar = tea.NewProgressBar(tea.ProgressBarDefault, 100*d.sessionCompletedCount/d.sessionTotal)
	}
	return view
}

func StartUi(client *ya.Client, options ...ya.DownloadOptions) Model {
	return Model{
		initState:     UiStateTokenInput,
		tokenModel:    NewTokenModel(client),
		sourceModel:   NewSourceModel(client),
		downloadModel: NewDownloadModel(client, options...),
	}
}

// StartUiWithDownloadDir is StartUi that saves downloads to downloadDir.
func StartUiWithDownloadDir(client *ya.Client, download ya.DownloadOptions, downloadDir string) Model {
	m := StartUi(client, download)
	m.downloadModel.downloadDir = downloadDir
	return m
}

// SetConcurrency limits parallel downloads in subsequent sessions.
func (m *Model) SetConcurrency(limit int) {
	m.downloadModel.concurrency = limit
}

func (m *Model) resizeToWindow() {
	m.downloadModel.Resize(m.windowWidth, m.windowHeight)
	if m.windowWidth <= 0 || m.windowHeight <= 0 {
		return
	}

	contentHeight := m.windowHeight - rootTopPadding
	if contentHeight < 1 {
		contentHeight = 1
	}

	m.tokenModel.Resize(m.windowWidth, contentHeight)
	m.sourceModel.Resize(m.windowWidth, contentHeight)
}

func resizeInput(field *textinput.Model, width int) {
	field.SetWidth(max(minInputWidth, width-ansi.StringWidth(field.Prompt)-1))
	refreshInputViewport(field)
}

func refreshInputViewport(field *textinput.Model) {
	// Bubbles only recomputes the viewport when the cursor crosses an edge.
	pos := field.Position()
	field.CursorEnd()
	field.SetCursor(pos)
}

func (m Model) handleShutdown(reason string) (Model, tea.Cmd) {
	m.sourceModel.cancelOpen()
	m.sourceModel.collection.cancelReads()
	m.sourceModel.collection = collectionModel{}
	downloadModel, cmd := m.downloadModel.quitOrCancelAfter(reason, true)
	m.downloadModel = downloadModel
	return m, cmd
}
