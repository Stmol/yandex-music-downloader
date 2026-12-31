package ui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m DownloadModel) renderDownloadHelp(width int) string {
	keys := m.trackList.KeyMap
	if m.isFiltering() {
		return m.help.ShortHelpView([]key.Binding{keys.AcceptWhileFiltering, keys.CancelWhileFiltering})
	}
	if width < 55 {
		// Keep both control hints together even at 36 columns.
		m.help.ShortSeparator = " "
	}
	// The action row already shows q, format, download, refresh and back.
	more, tab, order := downloadKeys.Help, downloadKeys.Next, downloadKeys.Order
	more.SetHelp("?", "help")
	tab.SetHelp("tab", "controls")
	// Keep both labels the same width so toggling order never repaginates the list.
	order.SetHelp("o", "By title ")
	if m.bySource {
		order.SetHelp("o", "By source")
	}
	hints := []key.Binding{more, order}
	if m.showDetails || m.hasDetails() {
		hints = append(hints, downloadKeys.Details)
	}
	if !m.isDownloading && m.errorCount > 0 {
		retry := downloadKeys.RetryFailed
		retry.SetHelp("r", fmt.Sprintf("retry failed (%d)", m.errorCount))
		hints = append(hints, retry)
	}
	var extra []key.Binding
	if m.focusedView == viewList {
		extra = []key.Binding{keys.Filter, tab, downloadKeys.Duplicates}
		if !m.isDownloading {
			matches := downloadKeys.MarkVisible
			if width < 55 {
				matches.SetHelp("a", "matches")
			}
			for _, row := range m.trackList.VisibleItems() {
				if row.(TrackListItem).status != TrackStatusReady {
					continue
				}
				action := downloadKeys.Mark
				if _, ready := m.selectedReadyTrack(); !ready {
					// Match the width of "space mark" so sorting cannot repaginate the list.
					action = keys.Filter
					action.SetHelp("/", "filter  ")
					extra = extra[1:]
				}
				hints = append(hints, action, matches)
				break
			}
		}
	} else {
		hints = append(hints, downloadKeys.FocusList, downloadKeys.Activate)
		if !m.isDownloading {
			extra = []key.Binding{downloadKeys.Left, downloadKeys.Right}
		}
	}
	var lines []string
	start := 0
	for i := range hints {
		if i > start && lipgloss.Width(m.help.ShortHelpView(hints[start:i+1])) > width {
			lines = append(lines, m.help.ShortHelpView(hints[start:i]))
			start = i
		}
	}
	hints = hints[start:]
	view := m.help.ShortHelpView(hints)
	for _, item := range extra {
		if candidate := m.help.ShortHelpView(append(hints, item)); lipgloss.Width(candidate) <= width {
			hints = append(hints, item)
			view = candidate
		}
	}
	return strings.Join(append(lines, view), "\n")
}

func (m DownloadModel) helpFooter() string {
	footer := "↑↓ scroll  ?/esc close  q " + strings.ToLower(quitControlLabel(m))
	if lipgloss.Width(footer) > m.helpPage.Width() {
		footer = "↑↓  ?/esc  q " + strings.ToLower(quitControlLabel(m))
	}
	return m.theme.key.Render(ansi.Truncate(footer, m.helpPage.Width(), ""))
}

func (m *DownloadModel) resizeHelp() {
	if !m.help.ShowAll {
		return
	}
	width, height := m.windowWidth, m.windowHeight
	if width <= 0 || height <= 0 {
		width, height = m.trackList.Width(), m.trackList.Height()
	}
	height -= 2 // Title and controls stay visible while scrolling.
	if m.showProgress() {
		height--
	}
	bottom := !m.helpPage.AtTop() && m.helpPage.AtBottom()
	m.helpPage.SetWidth(width)
	m.helpPage.SetHeight(max(1, height))
	m.helpPage.SetContent(ansi.Wrap(m.helpContent(), width, ""))
	if bottom {
		m.helpPage.GotoBottom()
	}
}

func (m DownloadModel) renderHelpPage() string {
	state := "off"
	if m.notifications {
		state = "on"
	}
	title := m.theme.accent.Bold(true).Render("Keyboard shortcuts") + "  " +
		m.theme.key.Render(downloadKeys.Notifications.Help().Key) + " alerts " + state
	content := title + "\n" + m.helpPage.View()
	if m.showProgress() {
		content += "\n" + m.renderProgress()
	}
	if m.windowHeight > 0 && lipgloss.Height(content) >= m.windowHeight {
		if m.windowHeight == 1 {
			return m.helpFooter()
		}
		content = m.helpPage.View()
	}
	return capLinesToWidth(content+"\n"+m.helpFooter(), m.helpPage.Width())
}

func (m DownloadModel) helpContent() string {
	var lines []string
	group := func(name string) { lines = append(lines, m.theme.accent.Bold(true).Render(name)) }
	command := func(keys, action string) {
		lines = append(lines, m.theme.key.Render(keys)+"  "+m.theme.primary.Render(action))
	}
	group("Tracks")
	command("↑/↓ or k/j", "move between tracks")
	command("←/→ or PgUp/PgDn", "change pages")
	command("i", "toggle track details")
	command("K/J", "scroll details up/down")
	nextError := downloadKeys.NextError.Help()
	command(nextError.Key, nextError.Desc)
	command("Home/End", "first/last track")
	command("o", "sort by title or source order")
	command("t", "show or hide duplicates")
	command("/", "filter title, version or artist")
	command("Enter/Esc", "apply or clear filter")
	group("Selection · idle list")
	command("space", "mark a Ready track")
	command("a", "toggle all Ready matches")
	group("Downloads · idle queue")
	command("1/2", "MP3 / FLAC")
	download := downloadKeys.Download.Help()
	command(download.Key, download.Desc)
	command("r", "retry failed tracks, including hidden, and keep marks")
	refresh := downloadKeys.Refresh.Help()
	command(refresh.Key, refresh.Desc+" across the queue (new or missing)")
	command("b", "back to URL or collection, clear marks")
	group("Focus")
	command("tab", "switch list and controls")
	command("shift+tab", "previous control")
	command("arrows or hjkl", "move between controls")
	command("enter/space", "select action")
	command("esc", "return to tracks")
	group("Session")
	alerts := downloadKeys.Notifications.Help()
	command(alerts.Key, alerts.Desc+" (in help)")
	command("q", "cancel download or quit when idle")
	command("ctrl+c", "cancel and quit")
	return strings.Join(lines, "\n")
}
