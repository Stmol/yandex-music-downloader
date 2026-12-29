package ui

import (
	"fmt"
	"regexp"
	"strconv"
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

func (m DownloadModel) detailLines(width int) []string {
	var lines []string
	appendField := func(label, text string) {
		rows := wrapDetails(label+" "+text, width)
		// Style only the known ASCII prefix after wrapping the plain text.
		for i, remaining := 0, len(label); remaining > 0; i++ {
			n := min(remaining, len(rows[i]))
			rows[i] = m.theme.muted.Render(rows[i][:n]) + rows[i][n:]
			remaining -= n
		}
		lines = append(lines, rows...)
	}
	if item, ok := m.trackList.SelectedItem().(TrackListItem); ok && item.track != nil {
		track := item.track
		field := func(label, value string) {
			if text := strings.TrimSpace(queueText(value)); text != "" {
				appendField(label+":", text)
			}
		}
		field("Title", track.FullTitle())
		field("Artist", track.ArtistsString())
		appendField("Status:", item.statusLabel())
		year := track.MetaData.Year
		if len(track.Albums) > 0 {
			album := track.Albums[0]
			field("Album", album.Title)
			if album.Year > 0 {
				year = album.Year
			} else if date := strings.TrimSpace(album.ReleaseDate); len(date) >= 4 {
				if y, err := strconv.Atoi(date[:4]); err == nil && y > 0 {
					year = y
				}
			}
			field("Genre", album.Genre)
			var position []string
			pos := album.TrackPosition
			if pos.Volume > 0 {
				position = append(position, fmt.Sprintf("Disc %d", pos.Volume))
			}
			if pos.Index > 0 {
				position = append(position, fmt.Sprintf("Track %d", pos.Index))
			}
			field("Position", strings.Join(position, " · "))
		}
		if year > 0 {
			field("Year", strconv.Itoa(year))
		}
		for _, row := range m.tracksProgress {
			if row.uid != item.uid {
				continue
			}
			if row.status == TrackStatusError && row.errMsg != "" {
				lines = append(lines, wrapDetails(queueDiagnostic(row.errMsg), width)...)
			}
			if row.hasResultFile() {
				appendField("File:", queueText(row.filename))
			}
			break
		}
	}
	if m.errorMsg != "" {
		lines = append(lines, wrapDetails(queueDiagnostic(m.errorMsg), width)...)
	}
	if m.skippedAlbumsMsg != "" {
		lines = append(lines, wrapDetails("\nSkipped albums (not retried by r)\n"+m.skippedAlbumsMsg, width)...)
	}
	return lines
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
		panelWidth := min(width-65, width*2/5)
		frame := m.trackListStyle()
		width = panelWidth - frame.GetHorizontalFrameSize()
		height -= lipgloss.Height(m.headerBlock()) + frame.GetVerticalFrameSize()
		m.trackList.SetWidth(m.windowWidth - panelWidth - 1 - frame.GetHorizontalFrameSize())
		m.trackList.SetHeight(height + 1) // The panel has a pinned heading.
		if m.cover.image != nil {
			height -= m.coverHeight()
		}
	}
	bottom := !m.detailsPage.AtTop() && m.detailsPage.AtBottom()
	m.detailsPage.SetWidth(width)
	m.detailsPage.SetHeight(max(1, height))
	m.detailsPage.SetContentLines(m.detailLines(width))
	m.detailsPage.SetXOffset(0)
	if bottom {
		m.detailsPage.GotoBottom()
	}
}

// ansi.Hardwrap counts ASCII digits separately
// even when they start a two-cell keycap grapheme.
func wrapDetails(text string, width int) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		start, cells := 0, 0
		for i := 0; i < len(line); {
			cluster, size := ansi.FirstGraphemeCluster(line[i:], ansi.GraphemeWidth)
			if cells > 0 && cells+size > width {
				lines = append(lines, line[start:i])
				start, cells = i, 0
			}
			cells += size
			i += len(cluster)
		}
		lines = append(lines, line[start:])
	}
	return lines
}

func (m DownloadModel) renderDetails() string {
	heading := "Queue details"
	if m.trackList.SelectedItem() != nil {
		heading = fmt.Sprintf("Track details · %02d / %d", m.trackList.Index()+1, len(m.trackList.VisibleItems()))
	}
	title := m.theme.active.Render(ansi.Truncate(heading, m.detailsPage.Width(), "…"))
	if m.cover.image != nil {
		title += strings.Repeat("\n", m.coverHeight())
	}
	view := title + "\n" + m.detailsPage.View()
	if m.detailsBesideList() {
		panel := m.trackListStyle().BorderForeground(m.theme.accent.GetForeground()).Render(view)
		view = m.headerBlock() + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, m.renderTrackList(), " ", panel)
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
