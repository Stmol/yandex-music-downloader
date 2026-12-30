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
	appendField := func(label, text string, valueStyle *lipgloss.Style) {
		rows := wrapDetails(label+" "+text, width)
		// Style after wrapping so ANSI codes never count toward the width.
		if valueStyle != nil {
			skip := len(label) + 1 // ASCII prefix and separator
			for i, row := range rows {
				n := min(skip, len(row))
				skip -= n
				if n < len(row) {
					rows[i] = row[:n] + valueStyle.Render(row[n:])
				}
			}
		}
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
				appendField(label+":", text, nil)
			}
		}
		field("Title", track.FullTitle())
		field("Artist", track.ArtistsString())
		var statusStyle *lipgloss.Style
		if item.status == TrackStatusNotAvailable {
			statusStyle = &m.theme.unavailable
		}
		appendField("Status:", item.detailsStatusLabel(m.downloadFrame), statusStyle)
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
				appendField("File:", queueText(row.filename), nil)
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

func (m DownloadModel) detailsPanelWidth() int {
	return min(m.windowWidth-65, m.windowWidth*2/5)
}

func (m *DownloadModel) resizeDetails() {
	if !m.showDetails {
		return
	}
	width, height := m.trackList.Width(), m.detailsRows-1
	if m.detailsBesideList() {
		width = m.detailsPanelWidth() - m.trackListStyle().GetHorizontalFrameSize()
		height = m.trackList.Height() - 1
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
	if m.detailsBesideList() {
		return m.trackListStyle().BorderForeground(m.theme.divider.GetForeground()).Render(title + "\n" + m.detailsPage.View())
	}
	if m.detailsRows == 1 {
		return m.detailsPage.View()
	}
	return title + "\n" + m.detailsPage.View()
}
