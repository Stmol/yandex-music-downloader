package ui

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"
)

const defaultTrackListHeight = 18
const clearedSelectionHint = "Press D again for all. Marks cleared."

var marginLeftStyle = lipgloss.NewStyle().MarginLeft(2)

// Focusable represents which view element is currently focused.
type focusable int

// UI view constants.
const (
	viewList focusable = iota
	viewFormatMP3
	viewFormatFLAC
	viewBackButton
	viewDownloadButton
	viewRefreshButton
	viewQuitButton
)

var actionFocusOrder = []focusable{
	viewFormatMP3,
	viewFormatFLAC,
	viewDownloadButton,
	viewRefreshButton,
	viewBackButton,
	viewQuitButton,
}

var downloadKeys = downloadKeyMap{
	Next: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "next control"),
	),
	Prev: key.NewBinding(
		key.WithKeys("shift+tab"),
		key.WithHelp("shift+tab", "previous control"),
	),
	Left: key.NewBinding(
		key.WithKeys("left", "h"),
		key.WithHelp("←/h", "move horizontally"),
	),
	Right: key.NewBinding(
		key.WithKeys("right", "l"),
		key.WithHelp("→/l", "move horizontally"),
	),
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("↑/k", "move vertically"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
		key.WithHelp("↓/j", "move vertically"),
	),
	Activate: key.NewBinding(
		key.WithKeys("enter", "space"),
		key.WithHelp("enter/space", "select action"),
	),
	FocusList: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "tracks"),
	),
	Duplicates: key.NewBinding(
		key.WithKeys("t", "T"),
		key.WithHelp("t", "duplicates"),
	),
	Order: key.NewBinding(
		key.WithKeys("o"),
		key.WithHelp("o", "toggle order"),
	),
	FormatMP3: key.NewBinding(
		key.WithKeys("1"),
		key.WithHelp("1", "MP3"),
	),
	FormatFLAC: key.NewBinding(
		key.WithKeys("2"),
		key.WithHelp("2", "FLAC"),
	),
	Mark: key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "mark"),
	),
	MarkVisible: key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "toggle matches"),
	),
	Refresh: key.NewBinding(
		key.WithKeys("R"),
		key.WithHelp("R", "refresh files"),
	),
	RetryFailed: key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "retry failed"),
	),
	Download: key.NewBinding(
		key.WithKeys("D"),
		key.WithHelp("D", "download marked tracks (including hidden) or all remaining if none marked"),
	),
	Back: key.NewBinding(
		key.WithKeys("b"),
		key.WithHelp("b", "back"),
	),
	Quit: key.NewBinding(
		key.WithKeys("q"),
		key.WithHelp("q", "quit/cancel"),
	),
	Details:       key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "details")),
	NextError:     key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "next visible error")),
	Notifications: key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "toggle background download alerts")),
	Help: key.NewBinding(
		key.WithKeys("?"),
		key.WithHelp("?", "more help"),
	),
}

type downloadKeyMap struct {
	Next          key.Binding
	Prev          key.Binding
	Left          key.Binding
	Right         key.Binding
	Up            key.Binding
	Down          key.Binding
	Activate      key.Binding
	FocusList     key.Binding
	Duplicates    key.Binding
	Order         key.Binding
	FormatMP3     key.Binding
	FormatFLAC    key.Binding
	Mark          key.Binding
	MarkVisible   key.Binding
	Refresh       key.Binding
	RetryFailed   key.Binding
	Download      key.Binding
	Back          key.Binding
	Quit          key.Binding
	Details       key.Binding
	NextError     key.Binding
	Notifications key.Binding
	Help          key.Binding
}

type DownloadEndMsg struct {
	events <-chan DownloadSessionEvent
}

type queueFilterMsg struct {
	generation uint64
	matches    list.FilterMatchesMsg
}

type downloadSessionStartedMsg struct {
	generation uint64
	events     <-chan DownloadSessionEvent
}

type downloadTickMsg struct {
	events <-chan DownloadSessionEvent
}

type DownloadProgressUpdateMsg struct {
	events    <-chan DownloadSessionEvent
	progress  TrackProgress
	completed bool
}

type downloadClient interface {
	downloadTrackClient
	Logger() *utils.DownloadLogger
	Cancel()
	ResetCancel()
}

type DownloadModel struct {
	// External dependencies.
	client          downloadClient
	downloadOptions ya.DownloadOptions
	// downloadDir is where downloads are saved; empty means utils.DefaultOutputDir.
	downloadDir   string
	concurrency   int
	cancelSession context.CancelFunc

	// Error message.
	errorMsg string
	// Warning about albums of an artist discography that could not be loaded.
	skippedAlbumsMsg string
	skippedTracks    int

	// UI components.
	theme          *theme
	progress       progress.Model
	trackList      list.Model
	help           help.Model
	helpPage       viewport.Model
	detailsPage    viewport.Model
	showDetails    bool
	hasColor       bool
	cover          coverPreview
	coverTransport http.RoundTripper

	// Download progress channel and tracking.
	filterGeneration  uint64
	refreshGeneration uint64
	cancelRefresh     context.CancelFunc
	pendingDownload   downloadRequest
	selectionCleared  bool
	sessionGeneration uint64
	sessionEvents     <-chan DownloadSessionEvent
	downloadTicks     <-chan time.Time
	downloadFrame     int
	sourceTracks      []*TrackProgress // Original occurrences, sharing row state with tracksProgress.
	tracksProgress    []*TrackProgress
	marked            map[string]bool
	sessionSelection  map[string]bool // nil for Download all

	// Counters.
	tracksTotalCount      int
	downloadedCount       int
	downloadableCount     int
	queuedCount           int
	sessionTotal          int
	sessionCompletedCount int
	sessionSavedCount     int
	sessionExistingCount  int
	errorCount            int

	// UI state.
	isDownloading     bool
	notifications     bool
	windowBlurred     bool
	shutdownRequested bool
	quitAfterCancel   bool
	focusedView       focusable
	lastActionFocus   focusable
	selectedTrackInfo string
	errorsHiddenHint  bool
	hideDuplicates    bool
	bySource          bool
	detailsRows       int
	windowWidth       int
	windowHeight      int
}

func NewDownloadModel(client *ya.Client, options ...ya.DownloadOptions) DownloadModel {
	p := progress.New(
		progress.WithDefaultBlend(),
		progress.WithFillCharacters(progress.DefaultFullCharFullBlock, progress.DefaultEmptyCharBlock),
		progress.WithWidth(75),
		progress.WithoutPercentage(),
	)

	l := list.New([]list.Item{}, trackDelegate{theme: darkTheme}, 60, defaultTrackListHeight)
	l.Filter = filterTracks
	l.DisableQuitKeybindings()
	l.SetShowTitle(false)
	// Show the filter and page number in the header, without blank list rows.
	l.SetShowFilter(false)
	l.SetShowPagination(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.KeyMap.ShowFullHelp.SetEnabled(false)
	l.KeyMap.CloseFullHelp.SetEnabled(false)

	m := DownloadModel{
		client:            client,
		coverTransport:    client.Transport(),
		downloadOptions:   downloadOptionsOrDefault(options),
		progress:          p,
		trackList:         l,
		help:              help.New(),
		helpPage:          viewport.New(),
		detailsPage:       viewport.New(),
		tracksProgress:    []*TrackProgress{},
		marked:            make(map[string]bool),
		focusedView:       viewList,
		lastActionFocus:   viewFormatMP3,
		hideDuplicates:    false,
		shutdownRequested: false,
		selectedTrackInfo: "",
	}
	m.help.ShortSeparator = "  "
	m.setTheme(darkTheme)
	return m
}

func (m *DownloadModel) setDownloadFrame(frame int) {
	m.downloadFrame = frame
	m.trackList.SetDelegate(trackDelegate{theme: m.theme, frame: frame})
}

func (m *DownloadModel) setTheme(t *theme) {
	m.theme = t
	m.setDownloadFrame(m.downloadFrame)
	m.trackList.FilterInput.SetStyles(t.input)
	m.trackList.Styles.NoItems = t.muted
	h := &m.help.Styles
	h.ShortKey, h.FullKey = t.key, t.key
	h.ShortDesc, h.FullDesc = t.muted, t.muted
	h.ShortSeparator, h.FullSeparator = t.divider, t.divider
	h.Ellipsis = t.muted
	m.resizeHelp()
	m.resizeDetails()
}

// targetDir is the directory downloads are saved to.
func (m DownloadModel) targetDir() string {
	if m.downloadDir == "" {
		return utils.DefaultOutputDir
	}
	return m.downloadDir
}

func downloadOptionsOrDefault(options []ya.DownloadOptions) ya.DownloadOptions {
	if len(options) == 0 {
		return ya.DownloadOptions{}
	}
	return options[0]
}

func (m *DownloadModel) Init() tea.Cmd {
	return m.refreshFiles()
}

func (m *DownloadModel) Reset() {
	m.clearCover()
	m.stopRefresh()
	m.selectionCleared = false
	m.sessionGeneration++
	m.sourceTracks = nil
	m.bySource = false
	m.tracksProgress = nil
	m.marked = make(map[string]bool)
	m.sessionSelection = nil
	m.sessionTotal = 0
	m.sessionEvents = nil
	m.downloadTicks = nil
	m.tracksTotalCount = 0
	m.downloadedCount = 0
	m.downloadableCount = 0
	m.queuedCount = 0
	m.sessionCompletedCount = 0
	m.sessionSavedCount = 0
	m.sessionExistingCount = 0
	m.errorCount = 0
	m.isDownloading = false
	m.shutdownRequested = false
	m.quitAfterCancel = false
	m.focusedView = viewList
	m.lastActionFocus = viewFormatMP3
	m.help.ShowAll = false
	m.showDetails = false
	m.detailsRows = 0
	m.selectedTrackInfo = ""
	m.errorsHiddenHint = false
	m.errorMsg = ""
	m.skippedAlbumsMsg = ""
	m.skippedTracks = 0
	m.hideDuplicates = false
	m.trackList.ResetFilter()
	m.trackList.ResetSelected()
	m.trackList.SetItems(nil)
}

func (m *DownloadModel) AddTracks(tracks []model.Track) {
	for _, track := range tracks {
		status := TrackStatusReady
		if !track.Available {
			status = TrackStatusNotAvailable
		}

		progress := &TrackProgress{
			uid:    uuid.New().String(),
			track:  &track,
			status: status,
		}

		m.sourceTracks = append(m.sourceTracks, progress)
	}

	findDuplicates(m.sourceTracks)
	m.applyTrackOrder()
	m.refreshQueueCounts()
}

func (m *DownloadModel) applyTrackOrder() {
	m.tracksProgress = slices.Clone(m.sourceTracks)
	if !m.bySource {
		sortTracksByTitle(m.tracksProgress)
	}
	m.updateTrackList()
}

func (m *DownloadModel) updateList(msg tea.Msg) tea.Cmd {
	editing := m.isFiltering()
	var before string
	if editing {
		before = m.trackList.FilterValue()
	}
	next, cmd := m.trackList.Update(msg)
	m.trackList = next
	if !m.isFiltering() {
		return cmd
	}
	if !editing {
		m.filterGeneration++ // Ignore searches from a previous editing session.
		return cmd
	}
	if cmd == nil || m.trackList.FilterValue() == before {
		return cmd
	}
	// Bubbles' async search retains the input's rune slice. Give subsequent
	// edits a separate buffer while preserving the cursor position.
	input := &m.trackList.FilterInput
	input.SetValue(input.Value())
	m.filterGeneration++
	return tagFilterMatches(cmd, m.filterGeneration)
}

// The list can batch its search with cursor commands.
func tagFilterMatches(cmd tea.Cmd, generation uint64) tea.Cmd {
	return func() tea.Msg {
		msg := cmd()
		switch result := msg.(type) {
		case list.FilterMatchesMsg:
			return queueFilterMsg{generation, result}
		case tea.BatchMsg:
			batch := make(tea.BatchMsg, len(result))
			for i, child := range result {
				batch[i] = tagFilterMatches(child, generation)
			}
			return batch
		}
		return msg
	}
}

func (m *DownloadModel) Update(msg tea.Msg) (DownloadModel, tea.Cmd) {
	if !m.showDetails {
		return m.updateQueue(msg)
	}
	// Queue keys and asynchronous filter results can change the selected
	// occurrence without changing its index, or resize the space for artwork.
	switch msg.(type) {
	case tea.KeyPressMsg, queueFilterMsg, list.FilterMatchesMsg:
	default:
		return m.updateQueue(msg)
	}
	before, _ := m.trackList.SelectedItem().(TrackListItem)
	height := m.coverHeight()
	next, cmd := m.updateQueue(msg)
	if next.showDetails {
		after, _ := next.trackList.SelectedItem().(TrackListItem)
		if before.uid != after.uid {
			next.detailsPage.GotoTop()
			next.resizeToWindow()
		}
		if before.uid != after.uid || height != next.coverHeight() {
			cmd = tea.Batch(cmd, next.syncCover())
		}
	}
	return next, cmd
}

func (m *DownloadModel) updateQueue(msg tea.Msg) (DownloadModel, tea.Cmd) {
	var cmds []tea.Cmd
	var cmd tea.Cmd

	if tick, ok := msg.(downloadTickMsg); ok {
		if m.sessionEvents == nil || tick.events != m.sessionEvents {
			return *m, nil
		}
		if !m.shutdownRequested {
			m.setDownloadFrame((m.downloadFrame + 1) % len(downloadFrames))
			if item, ok := m.trackList.SelectedItem().(TrackListItem); ok && item.status == TrackStatusDownloading {
				m.resizeDetails()
			}
		}
		return *m, nextDownloadSessionEvent(m.sessionEvents, m.downloadTicks)
	}
	if result, ok := msg.(coverLoadedMsg); ok {
		if result.generation == m.cover.generation {
			m.cover.cancel = nil
			m.cover.image = result.image
			m.resizeDetails()
		}
		return *m, nil
	}
	if result, ok := msg.(queueFilterMsg); ok {
		if result.generation != m.filterGeneration {
			return *m, nil
		}
		msg = result.matches
	}
	// Filter commands capture old list items. Once applied, only use current rows.
	if _, ok := msg.(list.FilterMatchesMsg); ok && !m.isFiltering() {
		return *m, nil
	}
	if result, ok := msg.(filesCheckedMsg); ok {
		cmd = m.applyFileCheck(result)
		return *m, cmd
	}
	keyMsg, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if m.errorMsg == clearedSelectionHint {
			m.errorMsg = ""
		}
		m.errorsHiddenHint = false
	}
	if isKey && m.isFiltering() {
		if query := m.trackList.FilterValue(); query != "" && key.Matches(keyMsg, m.trackList.KeyMap.AcceptWhileFiltering) {
			// Bubbles clears an empty result on accept, which would let 'a' mark the entire queue.
			m.trackList.FilterInput.Blur()
			m.trackList.SetFilterText(query)
		} else {
			cmd = m.updateList(msg)
		}
		m.syncSelectedTrackInfo()
		if !m.isFiltering() {
			m.resizeToWindow()
		}
		return *m, cmd
	}
	if isKey && m.help.ShowAll {
		switch {
		case key.Matches(keyMsg, downloadKeys.Notifications):
			m.notifications = !m.notifications
			m.windowBlurred = false
		case key.Matches(keyMsg, downloadKeys.Help, downloadKeys.FocusList):
			m.help.ShowAll = false
		case key.Matches(keyMsg, downloadKeys.Quit):
			return m.quitOrCancel("quit_shortcut")
		default:
			m.helpPage, cmd = m.helpPage.Update(msg)
		}
		return *m, cmd
	}
	if isKey && key.Matches(keyMsg, downloadKeys.Details) {
		if m.showDetails || m.hasDetails() {
			m.showDetails = !m.showDetails
			m.detailsPage.GotoTop()
			m.resizeToWindow()
			cmd = m.syncCover()
		}
		return *m, cmd
	}
	if isKey && m.showDetails {
		switch keyMsg.String() {
		case "K":
			m.detailsPage.PageUp()
			return *m, nil
		case "J":
			m.detailsPage.PageDown()
			return *m, nil
		}
	}
	if isKey && key.Matches(keyMsg, downloadKeys.Help) {
		m.help.ShowAll = true
		m.resizeHelp()
		m.helpPage.GotoTop()
		return *m, nil
	}
	if isKey && key.Matches(keyMsg, downloadKeys.Back) {
		// Reserve b even when Back is disabled. Bubbles also uses it for PrevPage.
		if m.isDownloading {
			return *m, nil
		}
		m.focusedView = viewBackButton
		m.resizeToWindow()
		return m.activateFocusedControl()
	}
	if isKey && key.Matches(keyMsg, downloadKeys.Refresh) && !m.isDownloading {
		cmd = m.refreshFiles()
		return *m, cmd
	}
	if isKey && key.Matches(keyMsg, downloadKeys.Order) {
		page := m.trackList.Paginator.Page
		m.bySource = !m.bySource
		m.applyTrackOrder()
		m.trackList.Select(page * m.trackList.Paginator.PerPage)
		m.syncQueueHeader()
		m.resizeToWindow()
		return *m, nil
	}
	if isKey && m.controlEnabled(viewDownloadButton) && key.Matches(keyMsg, downloadKeys.Download) {
		cmd = m.startDownloadSession(downloadQueue)
		return *m, cmd
	}
	if isKey && key.Matches(keyMsg, downloadKeys.RetryFailed) {
		cmd = m.startDownloadSession(retryFailed)
		return *m, cmd
	}
	if isKey && m.focusedView == viewList && key.Matches(keyMsg, downloadKeys.NextError) {
		m.selectNextError()
		return *m, nil
	}
	if isKey && !m.isDownloading && m.focusedView == viewList {
		switch {
		case key.Matches(keyMsg, downloadKeys.Mark):
			if item, ok := m.selectedReadyTrack(); ok {
				m.setMarked(item, !item.marked)
				m.resizeToWindow()
			}
			return *m, nil
		case key.Matches(keyMsg, downloadKeys.MarkVisible):
			m.toggleVisibleMarks()
			m.resizeToWindow()
			return *m, nil
		}
	}

	_, wasReady := m.selectedReadyTrack()
	if m.focusedView == viewList {
		previousIndex := m.trackList.Index()
		cmds = append(cmds, m.updateList(msg))
		if previousIndex != m.trackList.Index() {
			m.syncSelectedTrackInfo()
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Resize(msg.Width, msg.Height)
		cmd = m.syncCover()

	case tea.KeyPressMsg:
		previousFocus := m.focusedView
		switch {
		case key.Matches(msg, downloadKeys.FormatMP3):
			cmd = m.setAudioFormat(ya.AudioFormatMP3)

		case key.Matches(msg, downloadKeys.FormatFLAC):
			cmd = m.setAudioFormat(ya.AudioFormatFLAC)

		case key.Matches(msg, downloadKeys.Quit):
			*m, cmd = m.quitOrCancel("quit_shortcut")

		case key.Matches(msg, downloadKeys.Activate):
			*m, cmd = m.activateFocusedControl()

		case key.Matches(msg, downloadKeys.Next):
			if m.focusedView == viewList {
				m.focusFirstAction()
			} else {
				m.focusedView = viewList
			}

		case key.Matches(msg, downloadKeys.Prev):
			m.focusPrevious()

		case key.Matches(msg, downloadKeys.Right):
			if m.focusedView != viewList {
				m.focusAction(1)
			}

		case key.Matches(msg, downloadKeys.Left):
			if m.focusedView != viewList {
				m.focusAction(-1)
			}

		case key.Matches(msg, downloadKeys.Down):
			if m.focusedView != viewList {
				m.focusVerticalAction(true)
			}

		case key.Matches(msg, downloadKeys.Up):
			if m.focusedView != viewList {
				m.focusVerticalAction(false)
			}

		case key.Matches(msg, downloadKeys.FocusList):
			m.focusedView = viewList
			m.syncSelectedTrackInfo()

		case key.Matches(msg, downloadKeys.Duplicates):
			if m.focusedView == viewList {
				m.hideDuplicates = !m.hideDuplicates
				m.updateTrackList()
			}
		}
		_, ready := m.selectedReadyTrack()
		if previousFocus != m.focusedView || wasReady != ready || m.isFiltering() ||
			key.Matches(msg, downloadKeys.FocusList, downloadKeys.Duplicates) {
			m.resizeToWindow()
		}

	case downloadSessionStartedMsg:
		if !m.isDownloading || m.sessionEvents != nil || msg.generation != m.sessionGeneration {
			return *m, nil
		}
		m.sessionEvents = msg.events
		if !m.shutdownRequested {
			m.downloadTicks = time.Tick(150 * time.Millisecond)
		}
		cmd = nextDownloadSessionEvent(m.sessionEvents, m.downloadTicks)

	case DownloadProgressUpdateMsg:
		// Retries reuse row UIDs, but each run has its own event channel.
		if msg.events != m.sessionEvents {
			return *m, nil
		}
		if m.applyProgress(msg.progress) {
			if msg.completed {
				m.sessionCompletedCount++
				switch msg.progress.status {
				case TrackStatusDownloaded:
					m.sessionSavedCount++
				case TrackStatusAlreadyExists:
					m.sessionExistingCount++
				}
			}
			m.refreshQueueCounts()
			m.updateTrackStatus(msg.progress)
			m.resizeDetails()
		}
		cmd = nextDownloadSessionEvent(m.sessionEvents, m.downloadTicks)

	case DownloadEndMsg:
		if msg.events != m.sessionEvents {
			return *m, nil
		}
		if m.notifications && m.windowBlurred && m.isDownloading && !m.shutdownRequested &&
			m.sessionTotal > 0 && m.sessionCompletedCount == m.sessionTotal {
			failed := m.sessionCompletedCount - m.sessionSavedCount - m.sessionExistingCount
			cmd = tea.SendNotification(tea.Notification{
				Title:             "YAMDL",
				Body:              fmt.Sprintf("Saved %d, already on disk %d, failed %d", m.sessionSavedCount, m.sessionExistingCount, failed),
				OnlyWhenUnfocused: true,
			})
		}
		if m.cancelSession != nil {
			m.cancelSession()
			m.cancelSession = nil
		}
		m.isDownloading = false
		if m.shutdownRequested {
			m.normalizeCanceledTracks()
			m.shutdownRequested = false
			if m.client != nil {
				m.client.ResetCancel()
			}
		}
		m.sessionEvents = nil
		m.downloadTicks = nil
		m.sessionSelection = nil
		if m.queuedCount > 0 {
			m.updateTrackList()
		}
		m.resizeToWindow()
		if m.quitAfterCancel {
			m.quitAfterCancel = false
			return *m, tea.Quit
		}
		cmds = append(cmds, m.syncCover())

	case list.FilterMatchesMsg:
		m.syncSelectedTrackInfo()
	}

	cmds = append(cmds, cmd)
	return *m, tea.Batch(cmds...)
}

func (m *DownloadModel) selectNextError() {
	rows := m.trackList.VisibleItems()
	start := m.trackList.Index()
	for offset := 1; offset <= len(rows); offset++ {
		index := (start + offset) % len(rows)
		if rows[index].(TrackListItem).status == TrackStatusError {
			m.trackList.Select(index)
			m.syncSelectedTrackInfo()
			m.resizeToWindow()
			return
		}
	}
	m.errorsHiddenHint = m.errorCount > 0 && m.trackList.IsFiltered()
}

func (m DownloadModel) selectedReadyTrack() (TrackListItem, bool) {
	item, ok := m.trackList.SelectedItem().(TrackListItem)
	return item, ok && item.status == TrackStatusReady
}

func (m DownloadModel) isFiltering() bool {
	return m.focusedView == viewList && m.trackList.FilterState() == list.Filtering
}

func (m *DownloadModel) Resize(width, height int) {
	m.windowWidth = width
	m.windowHeight = height
	m.resizeToWindow()
}

func (m DownloadModel) render() string {
	if m.help.ShowAll {
		return m.renderHelpPage()
	}
	width := m.trackList.Width()
	header, bar := m.headerBlock(), renderActionBar(m)
	if m.windowHeight > 0 && (width < 30 || m.fixedDownloadHeight(header, bar) >= m.windowHeight) {
		hint := "? help  q " + strings.ToLower(quitControlLabel(m))
		if m.isFiltering() {
			hint = "esc cancel"
		}
		if lipgloss.Height(hint) < m.windowHeight {
			hint += "\nResize window"
		}
		return lipgloss.NewStyle().MaxWidth(width).MaxHeight(m.windowHeight).Render(hint)
	}
	body := m.renderTrackList()
	if m.showDetails && m.detailsBesideList() {
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, " ", m.renderDetails())
	} else if m.detailsRows > 0 {
		body += "\n" + m.renderDetails()
	}
	view := header + "\n" + body
	if m.showProgress() {
		view += "\n" + m.renderProgress()
	}
	return view + "\n" + bar
}

func (m DownloadModel) showProgress() bool {
	return m.sessionTotal > 0 && (m.isDownloading || m.sessionCompletedCount > 0)
}

func (m *DownloadModel) resizeToWindow() {
	if m.windowWidth <= 0 || m.windowHeight <= 0 {
		return
	}
	width := max(1, m.windowWidth-m.trackListStyle().GetHorizontalFrameSize())
	m.progress.SetWidth(width)
	if m.showDetails && m.detailsBesideList() {
		width -= m.detailsPanelWidth() + 1
	}
	m.trackList.SetWidth(width)
	if m.isFiltering() {
		refreshInputViewport(&m.trackList.FilterInput)
	}
	height := m.availableTrackListHeight()
	m.detailsRows = 0
	if m.showDetails && !m.detailsBesideList() {
		m.detailsRows = min(height-1, (height+1)/2)
	}
	m.trackList.SetHeight(height - m.detailsRows)
	m.resizeHelp()
	m.resizeDetails()
}

func (m DownloadModel) availableTrackListHeight() int {
	return max(1, m.windowHeight-m.fixedDownloadHeight(m.headerBlock(), renderActionBar(m)))
}

func (m DownloadModel) fixedDownloadHeight(header, bar string) int {
	height := lipgloss.Height(header) + m.trackListStyle().GetVerticalFrameSize() + lipgloss.Height(bar)
	if m.showProgress() {
		height++
	}
	return height
}

func (m DownloadModel) queueWidth() int {
	if m.showDetails && m.detailsBesideList() {
		return m.windowWidth
	}
	return m.trackList.Width()
}

func (m DownloadModel) headerBlock() string {
	width := m.queueWidth()
	header := m.renderQueueHeader()
	if m.skippedTracks > 0 {
		notice := trackCountLabel(m.skippedTracks) + " not in queue: missing metadata"
		if len(notice) > width {
			notice = fmt.Sprintf("%d omitted: no metadata", m.skippedTracks)
		}
		header += "\n" + m.theme.muted.Render(ansi.Truncate(notice, width, "…"))
	}
	if m.skippedAlbumsMsg != "" {
		lines := maxSkippedAlbumsLines
		if m.windowHeight > 0 && m.windowHeight < 18 {
			lines = 1
		}
		header += "\n" + m.theme.failure.Render(wrapToLines(m.skippedAlbumsMsg, width, lines))
	}
	if m.isFiltering() {
		return header + "\n" + capLinesToWidth(m.trackList.FilterInput.View(), width)
	}
	info, style := m.selectedTrackInfo, lipgloss.NewStyle()
	if m.trackList.IsFiltered() && m.trackList.SelectedItem() == nil {
		info, style = "Filter applied", m.theme.muted
	}
	if m.errorMsg != "" {
		info, style = strings.Join(strings.Fields(queueDiagnostic(m.errorMsg)), " "), m.theme.failure
	}
	if m.errorsHiddenHint {
		info, style = "Errors hidden · Esc to clear", m.theme.muted
	}
	if info == "" {
		info, style = "Select a track to inspect its details", m.theme.muted
	}
	page := ""
	if p := m.trackList.Paginator; p.TotalPages > 1 {
		page = m.theme.muted.Render(fmt.Sprintf("  %d/%d", p.Page+1, p.TotalPages))
	}
	space := max(1, width-lipgloss.Width(page))
	info = style.Render(truncatePlainText(info, space, "…"))
	return header + "\n" + lipgloss.NewStyle().Width(space).Render(info) + page
}

// SetSkippedAlbums shows a warning for albums that could not be loaded,
// so an incomplete artist discography is visible before the download starts.
func (m *DownloadModel) SetSkippedAlbums(skipped []source.SkippedAlbum) {
	defer m.resizeToWindow()
	if len(skipped) == 0 {
		m.skippedAlbumsMsg = ""
		return
	}
	labels := make([]string, len(skipped))
	for i, album := range skipped {
		labels[i] = trackText(album.Label())
	}
	noun := "albums"
	if len(skipped) == 1 {
		noun = "album"
	}
	m.skippedAlbumsMsg = fmt.Sprintf("%d %s could not be loaded and will not be downloaded: %s",
		len(skipped), noun, strings.Join(labels, ", "))
}

func (m DownloadModel) trackListStyle() lipgloss.Style {
	if !(m.showDetails && m.detailsBesideList()) && (m.windowWidth < 90 || m.windowHeight < 26) {
		return lipgloss.NewStyle()
	}
	borderColor := m.theme.divider.GetForeground()
	if m.focusedView == viewList {
		borderColor = m.theme.accent.GetForeground()
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderColor).Padding(0, 1)
}

func (m DownloadModel) renderTrackList() string {
	var content string
	if m.trackList.IsFiltered() && len(m.trackList.VisibleItems()) == 0 {
		message := "No matches"
		if m.focusedView == viewList {
			message += " · Esc clear filter"
		}
		content = m.theme.muted.Render(message)
	} else {
		content = m.trackList.View()
	}
	content = capLinesToWidth(content, m.trackList.Width())
	if missingRows := m.trackList.Height() - lipgloss.Height(content); missingRows > 0 {
		content += strings.Repeat("\n ", missingRows)
	}
	frame := m.trackListStyle()
	return frame.Width(m.trackList.Width() + frame.GetHorizontalFrameSize()).Render(content)
}

// maxSkippedAlbumsLines limits how much of the queue header the skipped-albums warning can take.
const maxSkippedAlbumsLines = 3

// wrapToLines word-wraps plain text to width and keeps at most maxLines lines,
// ending the last one with an ellipsis when the text was cut.
func wrapToLines(text string, width, maxLines int) string {
	if width <= 0 {
		return text
	}
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = ansi.Truncate(lines[maxLines-1], width-1, "") + "…"
	}
	return strings.Join(lines, "\n")
}

func capLinesToWidth(content string, width int) string {
	if width <= 0 || content == "" {
		return content
	}

	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if ansi.StringWidth(line) > width {
			lines[i] = ansi.Truncate(line, width, "")
		}
	}
	return strings.Join(lines, "\n")
}

type downloadScope int

const (
	_ downloadScope = iota
	downloadQueue
	retryFailed
)

type downloadRequest struct {
	scope downloadScope
	retry map[string]bool
}

func (m *DownloadModel) startDownloadSession(scope downloadScope) tea.Cmd {
	if m.isDownloading {
		return nil
	}
	if scope == downloadQueue && m.selectionCleared {
		m.selectionCleared = false
		m.errorMsg = clearedSelectionHint
		m.focusedView = viewList
		m.resizeToWindow()
		return nil
	}
	request := downloadRequest{scope: scope}
	if scope == retryFailed {
		request.retry = make(map[string]bool, m.errorCount)
		for _, row := range m.tracksProgress {
			if row.status == TrackStatusError {
				request.retry[row.uid] = true
			}
		}
		if len(request.retry) == 0 {
			return nil
		}
	}
	if m.cancelRefresh != nil {
		m.pendingDownload = request
		return nil
	}
	return m.runDownloadRequest(request)
}

func (m *DownloadModel) runDownloadRequest(request downloadRequest) tea.Cmd {
	selection := request.retry
	if request.scope == downloadQueue {
		if !m.controlEnabled(viewDownloadButton) {
			return nil
		}
		if len(m.marked) > 0 {
			selection = m.marked
		}
	}
	m.errorMsg = ""
	targetDir := m.targetDir()
	if err := utils.EnsureOutputDir(targetDir); err != nil {
		downloadLogger(m.client).Error("failed to prepare output directory", "error", err, "path", targetDir)
		m.errorMsg = fmt.Sprintf("Directory error: %v", err)
		m.resizeToWindow()
		return nil
	}

	if request.scope != retryFailed {
		m.marked = make(map[string]bool)
	}
	m.sessionGeneration++
	generation := m.sessionGeneration
	m.sessionSelection = selection
	m.isDownloading = true
	m.setDownloadFrame(0)
	if selection == nil || request.scope == retryFailed {
		m.resetFailedTracks()
	}
	m.recountQueue()
	if selection != nil {
		m.sessionTotal = len(selection)
	}
	m.focusedView = viewList
	m.resizeToWindow()

	progress := make([]TrackProgress, 0, m.sessionTotal)
	for _, item := range m.tracksProgress {
		if item.status == TrackStatusReady && (selection == nil || selection[item.uid]) {
			progress = append(progress, *item)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelSession = cancel
	session := NewDownloadSession(m.client, downloadLogger(m.client), m.downloadOptions, targetDir)
	session.filenameSuffixes = queueFilenameSuffixes(m.sourceTracks)
	if m.concurrency > 0 {
		session.concurrency = m.concurrency
	}
	return func() tea.Msg {
		return downloadSessionStartedMsg{generation: generation, events: session.run(ctx, progress)}
	}
}

func (m *DownloadModel) applyProgress(progress TrackProgress) bool {
	if m.sessionSelection != nil && !m.sessionSelection[progress.uid] {
		return false
	}
	for _, current := range m.tracksProgress {
		if current.uid == progress.uid {
			// A progress event never changes the metadata used by the filter.
			current.status, current.format = progress.status, progress.format
			current.filename, current.errMsg = progress.filename, progress.errMsg
			current.checkFailed = progress.checkFailed
			return true
		}
	}
	return false
}

func (m *DownloadModel) resetFailedTracks() {
	for _, tp := range m.tracksProgress {
		if tp.status == TrackStatusError && (m.sessionSelection == nil || m.sessionSelection[tp.uid]) {
			*tp = TrackProgress{uid: tp.uid, track: tp.track, status: TrackStatusReady, checkFailed: tp.checkFailed}
		}
	}
}

func (m *DownloadModel) setMarked(item TrackListItem, marked bool) {
	if m.pendingDownload.scope == downloadQueue {
		m.pendingDownload = downloadRequest{}
	}
	m.selectionCleared = false
	item.marked = marked
	if marked {
		m.marked[item.uid] = true
	} else {
		delete(m.marked, item.uid)
	}
}

func (m *DownloadModel) toggleVisibleMarks() {
	visible := m.trackList.VisibleItems()
	mark := slices.ContainsFunc(visible, func(row list.Item) bool {
		item := row.(TrackListItem)
		return item.status == TrackStatusReady && !item.marked
	})
	for _, row := range visible {
		item := row.(TrackListItem)
		if item.status == TrackStatusReady && item.marked != mark {
			m.setMarked(item, mark)
		}
	}
}

func (m *DownloadModel) updateTrackList() {
	m.filterGeneration++
	items := make([]list.Item, 0, len(m.tracksProgress))
	m.queuedCount = 0
	trackNumberDigits := trackNumberColumnDigits(len(m.tracksProgress))
	for _, tp := range m.tracksProgress {
		if m.hideDuplicates && tp.status == TrackStatusDuplicate {
			continue
		}
		status := tp.status
		if status == TrackStatusReady && m.isDownloading && (m.sessionSelection == nil || m.sessionSelection[tp.uid]) {
			status = TrackStatusQueued
			m.queuedCount++
		}
		items = append(items, TrackListItem{
			uid:               tp.uid,
			track:             tp.track,
			trackListStatus:   &trackListStatus{status: status, format: tp.format, marked: m.marked[tp.uid]},
			trackNumberDigits: trackNumberDigits,
		})
	}
	index := m.trackList.Index()
	selected, hadSelection := m.trackList.SelectedItem().(TrackListItem)
	if filter := m.trackList.SetItems(items); filter != nil {
		// SetItems clears filtered rows. Rebuild them before restoring the cursor.
		m.trackList, _ = m.trackList.Update(filter())
		m.trackList.SetHeight(m.trackList.Height())
	}
	visible := m.trackList.VisibleItems()
	if hadSelection {
		for i, row := range visible {
			if row.(TrackListItem).uid == selected.uid {
				index = i
				break
			}
		}
	}
	m.trackList.Select(max(0, min(index, len(visible)-1)))
	m.syncQueueHeader()
}

func (m *DownloadModel) updateTrackStatus(progress TrackProgress) {
	for _, row := range m.trackList.Items() {
		item := row.(TrackListItem)
		if item.uid != progress.uid {
			continue
		}
		if item.status == TrackStatusQueued {
			m.queuedCount--
		}
		item.status, item.format = progress.status, progress.format
		break
	}
	m.syncQueueHeader()
}

func (m *DownloadModel) syncQueueHeader() {
	if m.errorsHiddenHint {
		m.errorsHiddenHint = m.errorCount > 0 && !slices.ContainsFunc(m.trackList.VisibleItems(), func(row list.Item) bool {
			return row.(TrackListItem).status == TrackStatusError
		})
	}
	m.syncSelectedTrackInfo()
}

func (m *DownloadModel) getTrackInfo(uid string) string {
	var info string
	for _, tp := range m.tracksProgress {
		if tp.uid == uid {
			info = fmt.Sprintf("%s - %s", tp.track.FullTitle(), tp.track.ArtistsString())
			if tp.hasResultFile() {
				info = fmt.Sprintf("Downloaded: %s", tp.filename)
			}
			if tp.errMsg != "" {
				return strings.Join(strings.Fields(queueDiagnostic(tp.errMsg)), " ")
			}
			break
		}
	}

	return trackText(info)
}

func (m DownloadModel) renderProgress() string {
	width := m.windowWidth
	if width <= 0 {
		width = m.trackList.Width()
	}
	done, total, saved := m.sessionCompletedCount, m.sessionTotal, m.sessionSavedCount
	active := total - done - m.queuedCount
	stats := fmt.Sprintf("%d/%d processed · %d saved · %d active · %d queued", done, total, saved, active, m.queuedCount)
	if lipgloss.Width(stats) > width {
		stats = fmt.Sprintf("%d/%d jobs %d saved %d active %d queued", done, total, saved, active, m.queuedCount)
	}
	if lipgloss.Width(stats) > width {
		stats = fmt.Sprintf("%d/%d jobs %d saved %da %dq", done, total, saved, active, m.queuedCount)
	}
	remaining := width - lipgloss.Width(stats) - 2
	if remaining < 6 {
		return ansi.Truncate(stats, width, "…")
	}
	m.progress.SetWidth(remaining)
	bar := m.progress.ViewAs(m.sessionProgress())
	// Stop at the center of the border cell, keeping the gradient's foreground
	// without painting a background that can extend into the terminal margin.
	if !strings.ContainsRune(bar, m.progress.Empty) {
		full := string(m.progress.Full)
		if i := strings.LastIndex(bar, full); i >= 0 {
			bar = bar[:i] + string(progress.DefaultFullCharHalfBlock) + bar[i+len(full):]
		}
	}
	return stats + "  " + bar
}

func (m DownloadModel) sessionProgress() float64 {
	if m.sessionTotal <= 0 {
		return 0
	}

	percent := float64(m.sessionCompletedCount) / float64(m.sessionTotal)
	if percent > 1 {
		return 1
	}
	return percent
}

func countStatus(tracks []*TrackProgress, status TrackStatus) int {
	count := 0
	for _, tp := range tracks {
		if tp.status == status {
			count++
		}
	}
	return count
}

func completedTrackCount(tracks []*TrackProgress) int {
	return countStatus(tracks, TrackStatusDownloaded) +
		countStatus(tracks, TrackStatusAlreadyExists)
}

func (m DownloadModel) renderQueueHeader() string {
	width := m.queueWidth()

	format := strings.ToUpper(string(m.downloadOptions.FormatOrDefault()))
	ready := m.downloadableCount - m.queuedCount
	verboseStats := fmt.Sprintf("%d total · %d ready · %d files · %d errors",
		m.tracksTotalCount, ready, m.downloadedCount, m.errorCount)
	compactStats := fmt.Sprintf("%dt/%dr/%df/%de",
		m.tracksTotalCount, ready, m.downloadedCount, m.errorCount)

	if n := len(m.marked); n > 0 {
		selection := fmt.Sprintf("%d selected", n)
		if m.trackList.FilterState() != list.Unfiltered {
			hidden := n
			for _, row := range m.trackList.VisibleItems() {
				if m.marked[row.(TrackListItem).uid] {
					hidden--
				}
			}
			if hidden > 0 {
				selection += fmt.Sprintf(" · %d hidden", hidden)
			}
		}
		verboseStats = selection + " · " + verboseStats
		compactStats = selection + " · " + compactStats
	}

	formatLabel := m.theme.active.Render("[ " + format + " ]")
	render := func(section, stats string) string {
		return lipgloss.JoinHorizontal(
			lipgloss.Center,
			m.theme.accent.Bold(true).Render("yamdl"),
			m.theme.divider.Render("  //  "),
			m.theme.muted.Bold(true).Render(section),
			m.theme.divider.Render("  "),
			m.theme.primary.Bold(true).Render(stats),
			m.theme.divider.Render("  "),
			formatLabel,
		)
	}

	header := render("DOWNLOAD QUEUE", verboseStats)
	if lipgloss.Width(header) <= width {
		return header
	}

	header = render("QUEUE", compactStats)
	if lipgloss.Width(header) <= width {
		return header
	}

	header = render("Q", compactStats)
	if (len(m.marked) > 0 || m.isDownloading) && lipgloss.Width(header) > width {
		stats := ansi.Truncate(compactStats, max(1, width-lipgloss.Width(formatLabel)-2), "…")
		return m.theme.primary.Bold(true).Render(stats) + "  " + formatLabel
	}
	return ansi.Truncate(header, width, "…")
}

// setAudioFormat switches the download format while no session is running.
func (m *DownloadModel) setAudioFormat(format ya.AudioFormat) tea.Cmd {
	if m.isDownloading || m.downloadOptions.FormatOrDefault() == format {
		return nil
	}
	m.downloadOptions.AudioFormat = format
	// Do not let the previous format block a quick Space or a before the
	// asynchronous check resolves. The check removes marks for existing files.
	for _, row := range m.tracksProgress {
		if row.hasResultFile() || row.checkFailed {
			*row = TrackProgress{uid: row.uid, track: row.track, status: TrackStatusReady}
		}
	}
	m.recountQueue()
	m.resizeToWindow()
	m.pendingDownload = downloadRequest{}
	return m.refreshFiles()
}

// refreshQueueCounts recomputes the queue counters from the current track statuses.
func (m *DownloadModel) refreshQueueCounts() {
	m.downloadedCount = completedTrackCount(m.tracksProgress)
	m.errorCount = countStatus(m.tracksProgress, TrackStatusError)
	m.downloadableCount = countStatus(m.tracksProgress, TrackStatusReady)
	m.tracksTotalCount = len(m.tracksProgress)
}

func (m *DownloadModel) recountQueue() {
	m.refreshQueueCounts()
	m.sessionCompletedCount = 0
	m.sessionSavedCount = 0
	m.sessionExistingCount = 0
	m.sessionTotal = m.downloadableCount
	m.updateTrackList()
}

// syncSelectedTrackInfo refreshes the header info for the selected list item.
func (m *DownloadModel) syncSelectedTrackInfo() {
	m.selectedTrackInfo = ""
	if item, ok := m.trackList.SelectedItem().(TrackListItem); ok && item.track != nil {
		m.selectedTrackInfo = m.getTrackInfo(item.uid)
		if artist, _ := item.matchedArtist(m.trackList.MatchesForItem(m.trackList.Index())); artist != "" {
			if item.status != TrackStatusError && item.status != TrackStatusAlreadyExists && item.status != TrackStatusDownloaded {
				m.selectedTrackInfo = trackText(item.track.FullTitle())
			}
			m.selectedTrackInfo = "Artist: " + artist + " · " + m.selectedTrackInfo
		}
	}
}

func (m *DownloadModel) activateFocusedControl() (DownloadModel, tea.Cmd) {
	switch m.focusedView {
	case viewFormatMP3:
		cmd := m.setAudioFormat(ya.AudioFormatMP3)
		return *m, cmd

	case viewFormatFLAC:
		cmd := m.setAudioFormat(ya.AudioFormatFLAC)
		return *m, cmd

	case viewBackButton:
		if !m.isDownloading {
			m.stopRefresh()
			back := BackToURLMsg{generation: m.sessionGeneration}
			return *m, func() tea.Msg { return back }
		}

	case viewDownloadButton:
		cmd := m.startDownloadSession(downloadQueue)
		return *m, cmd

	case viewRefreshButton:
		if !m.isDownloading {
			cmd := m.refreshFiles()
			return *m, cmd
		}

	case viewQuitButton:
		return m.quitOrCancel("quit_button")
	}

	return *m, nil
}

// quitOrCancelAfter cancels an active download session instead of quitting;
// when the session ends, the app quits afterwards only if quitAfterCancel is
// set. An idle app quits immediately.
func (m *DownloadModel) quitOrCancelAfter(reason string, quitAfterCancel bool) (DownloadModel, tea.Cmd) {
	if !m.isDownloading || quitAfterCancel {
		m.clearCover()
		m.resizeDetails()
	}
	if m.isDownloading {
		m.requestShutdown(reason, quitAfterCancel)
		return *m, nil
	}

	m.stopRefresh()
	downloadLogger(m.client).Info("application quit requested",
		"reason", reason,
		"is_downloading", false,
	)
	return *m, tea.Quit
}

func (m *DownloadModel) quitOrCancel(reason string) (DownloadModel, tea.Cmd) {
	return m.quitOrCancelAfter(reason, false)
}

func (m *DownloadModel) focusPrevious() {
	index := len(actionFocusOrder)
	if m.focusedView != viewList {
		index = actionIndex(m.focusedView)
	}
	for i := index - 1; i >= 0; i-- {
		control := actionFocusOrder[i]
		if m.controlEnabled(control) {
			m.focusedView = control
			m.lastActionFocus = control
			return
		}
	}
	m.focusedView = viewList
}

func (m *DownloadModel) focusFirstAction() {
	if m.controlEnabled(m.lastActionFocus) {
		m.focusedView = m.lastActionFocus
		return
	}
	m.focusedView = firstEnabledAction(*m)
}

// focusAction moves focus delta positions around the action bar, wrapping
// around both ends.
func (m *DownloadModel) focusAction(delta int) {
	index := actionIndex(m.focusedView)
	for offset := 1; offset <= len(actionFocusOrder); offset++ {
		next := actionFocusOrder[(index+delta*offset+len(actionFocusOrder))%len(actionFocusOrder)]
		if m.controlEnabled(next) {
			m.focusedView = next
			m.lastActionFocus = next
			return
		}
	}
}

func (m *DownloadModel) focusVerticalAction(down bool) {
	_, _, wrapped := m.actionGroups(m.actionBarWidth())
	format := m.focusedView == viewFormatMP3 || m.focusedView == viewFormatFLAC
	navigation := m.focusedView == viewBackButton || m.focusedView == viewQuitButton
	var target focusable
	switch {
	case m.isDownloading:
		target = viewQuitButton
	case down && format:
		target = viewDownloadButton
		if !m.controlEnabled(target) {
			target = viewRefreshButton
		}
	case down && !wrapped:
		target = viewQuitButton
	case down && navigation:
		target = viewRefreshButton
	case !down && m.focusedView == viewDownloadButton:
		target = viewFormatMP3
	case !down && wrapped && m.focusedView == viewRefreshButton:
		target = viewBackButton
	case !down && !wrapped && !format:
		target = viewFormatFLAC
	default:
		return
	}
	m.focusedView = target
	m.lastActionFocus = target
}

func firstEnabledAction(m DownloadModel) focusable {
	for _, control := range actionFocusOrder {
		if m.controlEnabled(control) {
			return control
		}
	}
	return viewList
}

func actionIndex(view focusable) int {
	for i, control := range actionFocusOrder {
		if control == view {
			return i
		}
	}
	return -1
}

func (m DownloadModel) controlEnabled(control focusable) bool {
	switch control {
	case viewDownloadButton:
		return !m.isDownloading && (m.cancelRefresh != nil || m.downloadableCount+m.errorCount > 0)
	case viewFormatMP3, viewFormatFLAC, viewBackButton, viewRefreshButton:
		return !m.isDownloading
	case viewQuitButton:
		return true
	default:
		return false
	}
}

func (m DownloadModel) actionBarWidth() int {
	if m.windowWidth > 0 {
		return m.windowWidth
	}
	return m.trackList.Width() + m.trackListStyle().GetHorizontalFrameSize()
}

func (m DownloadModel) actionGroups(width int) (actions, navigation string, wrapped bool) {
	downloadLabel := "Download all"
	if len(m.marked) > 0 {
		downloadLabel = "Download selected"
	}
	actions = renderActionControl(m, viewDownloadButton, downloadLabel, "D")
	back := renderActionControl(m, viewBackButton, "Back", "b")
	navigation = renderActionControl(m, viewQuitButton, quitControlLabel(m), "q")
	if m.isDownloading {
		// Leave room for the longer Cancel and Cancelling labels.
		actions += back
	} else {
		actions += renderActionControl(m, viewRefreshButton, "Refresh", "R")
		navigation = back + navigation
	}
	return actions, navigation, lipgloss.Width(actions+navigation) > width
}

func renderActionBar(m DownloadModel) string {
	width := m.actionBarWidth()
	if m.isFiltering() {
		return m.renderDownloadHelp(width)
	}
	formatRow := lipgloss.JoinHorizontal(lipgloss.Center,
		renderFormatSegment(m, viewFormatMP3, ya.AudioFormatMP3, "MP3", "1"),
		renderFormatSegment(m, viewFormatFLAC, ya.AudioFormatFLAC, "FLAC", "2"),
	)
	actionRow, navigation, wrapped := m.actionGroups(width)
	// Keep download and refresh together without taking another row from the list.
	if wrapped {
		gap := max(0, width-lipgloss.Width(formatRow+navigation))
		formatRow += strings.Repeat(" ", gap) + navigation
	} else {
		formatRow = m.theme.withCommandLabel("FORMAT", formatRow, width)
		actionRow += navigation
	}
	actionRow = m.theme.withCommandLabel("ACTIONS", actionRow, width)
	content := formatRow + "\n" + actionRow
	if lipgloss.Width(formatRow)+lipgloss.Width(actionRow)+2 <= width {
		gap := width - lipgloss.Width(formatRow) - lipgloss.Width(actionRow)
		content = formatRow + strings.Repeat(" ", gap) + actionRow
	}

	helpView := m.renderDownloadHelp(width)
	if helpView != "" {
		content += "\n" + helpView
	}

	if m.trackListStyle().GetVerticalFrameSize() == 0 {
		content = m.theme.divider.Render(strings.Repeat("─", width)) + "\n" + content
	}
	return lipgloss.NewStyle().Width(width).Render(content)
}

func (t *theme) withCommandLabel(label, controls string, width int) string {
	if lipgloss.Width(label)+1+lipgloss.Width(controls) > width {
		return controls
	}
	return t.muted.Bold(true).Render(label+" ") + controls
}

func renderFormatSegment(m DownloadModel, control focusable, format ya.AudioFormat, label, shortcut string) string {
	focused := m.focusedView == control
	active := m.downloadOptions.FormatOrDefault() == format
	enabled := m.controlEnabled(control)
	marker := "○"
	if active {
		marker = "●"
	}
	return m.theme.renderControl(fmt.Sprintf("%s %s %s", shortcut, marker, label), focused, active, enabled)
}

func renderActionControl(m DownloadModel, control focusable, label, shortcut string) string {
	return m.theme.renderControl(fmt.Sprintf("%s %s", shortcut, label), m.focusedView == control, false, m.controlEnabled(control))
}

func (t *theme) renderControl(label string, focused bool, active bool, enabled bool) string {
	style := lipgloss.NewStyle()
	switch {
	case !enabled:
		style = t.muted
	case focused:
		style = t.focusedControl
	case active:
		style = t.active
	}

	parts := strings.SplitN(label, " ", 2)
	if len(parts) != 2 {
		return style.Padding(0, 1).Render(label)
	}

	shortcutStyle := t.key.PaddingLeft(1)
	if !enabled {
		shortcutStyle = t.muted.Bold(true).PaddingLeft(1)
	}
	if focused {
		shortcutStyle = shortcutStyle.Background(t.surface).PaddingLeft(0)
		parts[0] = "▶" + parts[0]
	}

	return lipgloss.JoinHorizontal(lipgloss.Top,
		shortcutStyle.Render(parts[0]),
		style.PaddingRight(1).Render(" "+parts[1]),
	)
}

func quitControlLabel(m DownloadModel) string {
	if m.shutdownRequested && m.isDownloading {
		return "Cancelling..."
	}
	if m.isDownloading {
		return "Cancel"
	}
	return "Quit"
}

// Keep a single reader for the session, even while the workers are silent.
func nextDownloadSessionEvent(events <-chan DownloadSessionEvent, ticks <-chan time.Time) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ticks:
			return downloadTickMsg{events: events}
		case event, ok := <-events:
			if !ok {
				return DownloadEndMsg{events: events}
			}
			return DownloadProgressUpdateMsg{
				events:    events,
				progress:  event.Progress,
				completed: event.Completed,
			}
		}
	}
}

func sortTracksByTitle(tracks []*TrackProgress) {
	sort.SliceStable(tracks, func(i, j int) bool {
		return tracks[i].track.FullTitle() < tracks[j].track.FullTitle()
	})
}

func findDuplicates(tracks []*TrackProgress) {
	const toleranceMS = 2000
	type trackName struct{ title, artists string }
	seenIDs := make(map[model.FlexibleID]bool, len(tracks))
	candidates := make(map[trackName][]*model.Track, len(tracks))
	sameArtist := func(a, b model.Artist) bool { return a.Name == b.Name }

	for _, tp := range tracks {
		if tp.status == TrackStatusNotAvailable {
			continue
		}

		id := tp.track.ID
		name := trackName{tp.track.FullTitle(), tp.track.ArtistsString()}
		duration := tp.track.DurationMS
		if seenIDs[id] || duration > 0 && slices.ContainsFunc(candidates[name], func(previous *model.Track) bool {
			diff := previous.DurationMS - duration
			// A single artist's name can contain the display separator ", ".
			return -toleranceMS <= diff && diff <= toleranceMS &&
				slices.EqualFunc(previous.Artists, tp.track.Artists, sameArtist)
		}) {
			tp.status = TrackStatusDuplicate
			continue
		}

		if id != "" {
			seenIDs[id] = true
		}
		if duration > 0 {
			candidates[name] = append(candidates[name], tp.track)
		}
	}
}

func skipDownloadReason(status TrackStatus) (string, bool) {
	switch status {
	case TrackStatusDownloading:
		return "already_downloading", true
	case TrackStatusDuplicate:
		return "duplicate", true
	case TrackStatusNotAvailable:
		return "not_available", true
	default:
		return "", false
	}
}

func downloadFormatFromFilename(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".flac":
		return "FLAC"
	case ".m4a", ".mp4":
		return "M4A"
	default:
		return "MP3"
	}
}

func (m *DownloadModel) requestShutdown(reason string, quitAfterCancel bool) {
	// Ctrl+C or a signal can arrive while a user-initiated cancel is draining.
	m.quitAfterCancel = m.quitAfterCancel || quitAfterCancel
	if m.shutdownRequested {
		return
	}

	m.shutdownRequested = true
	m.downloadTicks = nil
	downloadLogger(m.client).Info("application quit requested",
		"reason", reason,
		"is_downloading", m.isDownloading,
	)

	if m.cancelSession != nil {
		m.cancelSession()
	}
	if m.client != nil {
		m.client.Cancel()
	}
	// The longer Cancelling... label can wrap the action bar or its hints.
	m.resizeToWindow()
}

func (m *DownloadModel) normalizeCanceledTracks() {
	for _, tp := range m.tracksProgress {
		if m.sessionSelection != nil && !m.sessionSelection[tp.uid] {
			continue
		}
		if tp.status == TrackStatusDownloaded || tp.status == TrackStatusAlreadyExists {
			continue
		}

		if tp.status == TrackStatusDownloading || isCanceledError(tp.errMsg) {
			tp.status = TrackStatusReady
			tp.errMsg = ""
			tp.filename = ""
			tp.format = ""
		}
	}

	m.recountQueue()
}

func isCanceledError(errMsg string) bool {
	errMsg = strings.ToLower(strings.TrimSpace(errMsg))
	if errMsg == "" {
		return false
	}

	return strings.Contains(errMsg, "context canceled") ||
		strings.Contains(errMsg, "operation was canceled") ||
		strings.Contains(errMsg, "request canceled")
}
