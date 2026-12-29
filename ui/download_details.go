package ui

import (
	"regexp"
	"strings"
	"ya-music/utils"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Transport errors can echo headers and signed URLs. Redact before wrapping
// so a secret split across terminal rows never reaches the screen.
// A bare "Token:" inside a title can be part of a name such as Sleep Token.
var queueSecret = regexp.MustCompile(`(?im)` +
	`(?:proxy-)?authorization["']?\s*[:=]\s*[^\n]*|` +
	`(?:[\w-]+token|^\s*token|["']token|cookie|x-api-key)["']?\s*[:=]\s*[^\n]*|` +
	`token\s*=\s*[^\n]*|` +
	`(?:[a-z][a-z0-9+.-]*://|//[^/\s]+@|music\.yandex\.)\S+`)

// Standalone authentication schemes can also be ordinary artist or song
// names. Only treat them as credentials in diagnostics.
var diagnosticSecret = regexp.MustCompile(`(?i)(?:oauth|bearer)\s+\S+|token\s*:\s*[^\n]*|sign(?:ature)?\s*[:=]\s*\S+`)

func queueDiagnostic(text string) string {
	return queueText(diagnosticSecret.ReplaceAllString(text, "[redacted]"))
}

func queueText(text string) string {
	text = queueSecret.ReplaceAllString(text, "[redacted]")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = utils.SanitizeTerminalText(line)
	}
	return strings.Join(lines, "\n")
}

func (row TrackProgress) hasResultFile() bool {
	return row.filename != "" && (row.status == TrackStatusDownloaded || row.status == TrackStatusAlreadyExists)
}

func (m DownloadModel) hasDetails() bool {
	return m.trackList.SelectedItem() != nil || m.skippedAlbumsMsg != "" || m.errorMsg != ""
}

func (m DownloadModel) detailContent() string {
	var lines []string
	if item, ok := m.trackList.SelectedItem().(TrackListItem); ok && item.track != nil {
		lines = append(lines,
			"Title: "+queueText(item.track.FullTitle()),
			"Artist: "+queueText(item.track.ArtistsString()),
			"Status: "+item.statusLabel(),
		)
		for _, row := range m.tracksProgress {
			if row.uid != item.uid {
				continue
			}
			if row.status == TrackStatusError && row.errMsg != "" {
				lines = append(lines, queueDiagnostic(row.errMsg))
			}
			if row.hasResultFile() {
				lines = append(lines, "File: "+queueText(row.filename))
			}
			break
		}
	}
	if m.errorMsg != "" {
		lines = append(lines, queueDiagnostic(m.errorMsg))
	}
	if m.skippedAlbumsMsg != "" {
		lines = append(lines, "", "Skipped albums (not retried by r)", m.skippedAlbumsMsg)
	}
	return strings.Join(lines, "\n")
}

func (m DownloadModel) detailsBesideList() bool {
	// Leave at least 64 columns for the queue, a gap and 40 for details.
	return m.windowWidth >= 105 && m.windowHeight >= 12
}

func (m *DownloadModel) resizeDetails() {
	if !m.showDetails {
		return
	}
	width, height := m.windowWidth, m.windowHeight
	if width <= 0 || height <= 0 {
		width, height = m.trackList.Width(), m.trackList.Height()
	}
	height -= 2 // Title and navigation.
	if m.showProgress() {
		height--
	}
	if m.detailsBesideList() {
		width = min(width-65, width*2/5)
		frame := m.trackListStyle()
		m.trackList.SetWidth(m.windowWidth - width - 1 - frame.GetHorizontalFrameSize())
		m.trackList.SetHeight(max(1, height+1-frame.GetVerticalFrameSize()-lipgloss.Height(m.headerBlock())))
	}
	bottom := !m.detailsPage.AtTop() && m.detailsPage.AtBottom()
	m.detailsPage.SetWidth(width)
	m.detailsPage.SetHeight(max(1, height))
	m.detailsPage.SetContent(ansi.Hardwrap(m.detailContent(), width, true))
	if bottom {
		m.detailsPage.GotoBottom()
	}
}

func (m DownloadModel) renderDetails() string {
	title := m.theme.accent.Bold(true).Render("Track details")
	view := title + "\n" + m.detailsPage.View()
	if m.detailsBesideList() {
		list := m.headerBlock() + "\n" + m.renderTrackList()
		view = lipgloss.JoinHorizontal(lipgloss.Top, list, " ", view)
	}
	if m.showProgress() {
		view += "\n" + m.renderProgress()
	}
	quit := "q " + strings.ToLower(quitControlLabel(m))
	footer := "↑↓ or k/j tracks  PgUp/PgDn scroll  i/esc close  " + quit
	if lipgloss.Width(footer) > m.windowWidth {
		footer = "↑↓ track PgUp/PgDn i/esc " + quit
	}
	if lipgloss.Width(footer) > m.windowWidth {
		footer = "↑↓ PgUp/PgDn i/esc " + quit
	}
	if m.windowHeight > 0 && m.windowHeight <= lipgloss.Height(view) {
		return ansi.Truncate(footer, m.detailsPage.Width(), "")
	}
	return capLinesToWidth(view+"\n"+m.theme.key.Render(footer), m.windowWidth)
}
