package ui

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type TrackStatus int

const (
	TrackStatusReady TrackStatus = iota
	TrackStatusDownloaded
	TrackStatusDownloading
	TrackStatusError
	TrackStatusNotAvailable
	TrackStatusDuplicate
	TrackStatusAlreadyExists
	TrackStatusQueued // Display only. The session receives Ready rows.
)

func (t TrackStatus) String() string {
	switch t {
	case TrackStatusDuplicate:
		return "Duplicate"
	case TrackStatusDownloading:
		return "Downloading"
	case TrackStatusDownloaded:
		return "✓"
	case TrackStatusError:
		return "Error"
	case TrackStatusReady:
		return "Ready"
	case TrackStatusQueued:
		return "Queued"
	case TrackStatusNotAvailable:
		return "Not Available"
	case TrackStatusAlreadyExists:
		return "Already Exists"
	default:
		return "Unknown"
	}
}

type TrackListItem struct {
	uid               string
	track             *model.Track
	trackNumberDigits int
	*trackListStatus
}

// Filter commands copy items and read only immutable track metadata.
// The UI owns the status shared by the full and filtered views of a row.
type trackListStatus struct {
	status TrackStatus
	format string
	marked bool
}

func (t TrackListItem) FilterValue() string {
	// Keep fields separate so a fuzzy match cannot span two names.
	fields := []string{trackText(t.track.FullTitle())}
	for _, artist := range t.track.Artists {
		fields = append(fields, trackText(artist.Name))
	}
	return strings.Join(fields, "\n")
}

func trackText(s string) string {
	return strings.Join(strings.Fields(queueText(s)), " ")
}

func filterTracks(query string, targets []string) []list.Rank {
	var ranks []list.Rank
	for i, target := range targets {
		fields := strings.Split(target, "\n")
		matches := list.UnsortedFilter(query, fields)
		if len(matches) == 0 {
			continue
		}
		// Prefer a title match. Map the first matching field back to the
		// rune positions in FilterValue expected by MatchesForItem.
		match := matches[0]
		offset := 0
		for _, field := range fields[:match.Index] {
			offset += utf8.RuneCountInString(field) + 1
		}
		for j := range match.MatchedIndexes {
			match.MatchedIndexes[j] += offset
		}
		match.Index = i
		ranks = append(ranks, match)
	}
	return ranks
}

func (t TrackListItem) matchedArtist(matches []int) (string, []int) {
	if len(matches) == 0 {
		return "", nil
	}
	offset := 0
	for i, field := range strings.Split(t.FilterValue(), "\n") {
		end := offset + utf8.RuneCountInString(field)
		if matches[0] < end {
			if i == 0 {
				break
			}
			local := make([]int, len(matches))
			for j, index := range matches {
				local[j] = index - offset
			}
			return field, local
		}
		offset = end + 1
	}
	return "", nil
}

type trackDelegate struct {
	*theme
	frame int
}

func (t trackDelegate) Height() int                         { return 1 }
func (t trackDelegate) Spacing() int                        { return 0 }
func (t trackDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (t trackDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	item, ok := listItem.(TrackListItem)
	if !ok {
		return
	}

	isSelected := index == m.Index()
	if m.FilterState() == list.Filtering {
		// A late filter result can predate a progress update. Resolve its row
		// against the current items using only the delegate's copy of the list.
		m.Select(index)
		if i := m.GlobalIndex(); i < len(m.Items()) {
			if current, ok := m.Items()[i].(TrackListItem); ok && current.uid == item.uid {
				item = current
			}
		}
	}

	title := trackText(item.track.FullTitle())
	desc := trackText(item.track.ArtistsString())

	statusPlain := lipgloss.NewStyle().Width(trackStatusColumnWidth).Render(ansi.Truncate(item.statusLabel(t.frame), trackStatusColumnWidth, "…"))
	statusStr := statusPlain

	switch item.status {
	case TrackStatusDuplicate:
		statusStr = t.muted.Render(statusPlain)
	case TrackStatusDownloaded:
		statusStr = t.success.Render(statusPlain)
	case TrackStatusNotAvailable:
		statusStr = t.unavailable.Render(statusPlain)
	case TrackStatusError:
		statusStr = t.failure.Render(statusPlain)
	}

	trackNumberDigits := item.trackNumberDigits
	if trackNumberDigits <= 0 {
		trackNumberDigits = trackNumberColumnDigits(len(m.Items()))
	}
	trackNumber := formatTrackNumber(index, trackNumberDigits)
	cursor, mark := "  ", "  "
	trackNumberStyleToUse := lipgloss.NewStyle()
	if item.marked {
		mark = "✓ "
		trackNumberStyleToUse = t.active
	}
	if isSelected {
		trackNumberStyleToUse = t.selectedNumber
		cursor = "> "
	}

	titleStyleToUse := lipgloss.NewStyle()
	descStyleToUse := t.muted

	if isSelected {
		titleStyleToUse = t.selected
		descStyleToUse = t.selectedArtist
		statusStyle := t.selected
		if item.status == TrackStatusNotAvailable {
			statusStyle = t.unavailable.Background(t.surface)
		}
		statusStr = statusStyle.Render(statusPlain)
	}

	trackNumberRendered := trackNumberStyleToUse.Render(cursor + mark + trackNumber)
	textWidth := max(0, m.Width()-lipgloss.Width(trackNumberRendered)-trackStatusColumnWidth)

	// Keep the artist next to the title. On wide rows cap long titles
	// so the artist still has room before the status.
	titleWidth := min(textWidth, lipgloss.Width(title)+1)
	if textWidth >= 64 {
		titleWidth = min(titleWidth, textWidth*3/5)
	}
	titleMatches := m.MatchesForItem(index)
	artist, artistMatches := item.matchedArtist(titleMatches)
	if artist != "" {
		titleMatches = nil
		desc = artist
		// Reserve space for the matching name even when a long title
		// would normally push the artist off the right edge.
		titleWidth = min(titleWidth, max(textWidth/3, textWidth-lipgloss.Width(desc)-1))
	}
	fmt.Fprint(w, trackNumberRendered,
		trackColumn(title, titleWidth, titleMatches, titleStyleToUse),
		trackColumn(desc, textWidth-titleWidth, artistMatches, descStyleToUse), statusStr)
}

const trackStatusColumnWidth = 13

func trackColumn(text string, width int, matches []int, style lipgloss.Style) string {
	if width <= 1 {
		return strings.Repeat(" ", width)
	}
	limit := width - 1
	tail := "…"
	var indices []int
	if len(matches) > 0 {
		text, indices, tail = trackMatchWindow(text, limit, matches)
	}
	text = truncatePlainText(text, limit, tail)
	padding := strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
	if len(indices) == 0 {
		return style.Render(text + padding)
	}
	return lipgloss.StyleRunes(text, indices, style.Bold(true).Underline(true), style) + style.Render(padding)
}

// Truncate before styling. ansi.Truncate counts ASCII bases separately
// from their combining marks in keycap emoji.
func truncatePlainText(text string, limit int, tail string) string {
	if lipgloss.Width(text) <= limit {
		return text
	}
	remaining := limit - lipgloss.Width(tail)
	end := 0
	for end < len(text) {
		cluster, size := ansi.FirstGraphemeCluster(text[end:], ansi.GraphemeWidth)
		if size > remaining {
			break
		}
		remaining -= size
		end += len(cluster)
	}
	return text[:end] + tail
}

func trackMatchWindow(text string, width int, matches []int) (string, []int, string) {
	// Keep graphemes intact when a match hits part of a joined emoji.
	var indices []int
	pos, cells, first, last := 0, 0, 0, 0
	for rest := text; len(rest) > 0 && len(matches) > 0; {
		cluster, size := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		end := pos + utf8.RuneCountInString(cluster)
		if matches[0] < end {
			if len(indices) == 0 {
				first = cells
			}
			last = cells + size
			for i := pos; i < end; i++ {
				indices = append(indices, i)
			}
			for len(matches) > 0 && matches[0] < end {
				matches = matches[1:]
			}
		}
		rest, pos, cells = rest[len(cluster):], end, cells+size
	}
	if last < width || lipgloss.Width(text) <= width {
		return text, indices, "…"
	}
	start, prefix, tail := last-width+2, "…", "…"
	// In a narrow column the match takes priority over ellipses.
	if last-first > width-2 {
		start, prefix, tail = first, "", ""
	}
	// Round up to a grapheme boundary and rebase the matched rune indices.
	offset := -utf8.RuneCountInString(prefix)
	for cut := 0; cut < start; {
		cluster, size := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
		text = text[len(cluster):]
		cut += size
		offset += utf8.RuneCountInString(cluster)
	}
	for i := range indices {
		indices[i] -= offset
	}
	return prefix + text, indices, tail
}

var downloadFrames = [...]string{"◐", "◓", "◑", "◒"}

func (t TrackListItem) statusLabel(frame int) string {
	if t.status == TrackStatusAlreadyExists {
		return "On disk"
	}
	return t.detailsStatusLabel(frame)
}

func (t TrackListItem) detailsStatusLabel(frame int) string {
	switch t.status {
	case TrackStatusDownloading:
		return downloadFrames[frame] + " " + t.status.String()
	case TrackStatusAlreadyExists:
		return "Already exists"
	case TrackStatusNotAvailable:
		return "Not available"
	}
	if t.status != TrackStatusDownloaded {
		return t.status.String()
	}
	format := trackText(t.format)
	if format == "" {
		format = "MP3"
	}
	return t.status.String() + " " + format
}

func trackNumberColumnDigits(totalItems int) int {
	return max(2, len(strconv.Itoa(totalItems)))
}

func formatTrackNumber(index int, numberDigits int) string {
	numberDigits = max(2, numberDigits)
	number := fmt.Sprintf("%02d. ", index+1)
	columnWidth := numberDigits + 2
	if width := lipgloss.Width(number); width < columnWidth {
		number = strings.Repeat(" ", columnWidth-width) + number
	}
	return number
}
