package ui

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
)

var (
	selectedItemStyle = lipgloss.NewStyle().Foreground(primaryTextColor).Background(focusSurfaceColor)
	emptyItemStyle    = lipgloss.NewStyle()

	// Unselected styles
	markedTrackNumberStyle = lipgloss.NewStyle().Foreground(activeColor).Bold(true)
	descriptionStyle       = lipgloss.NewStyle().Foreground(mutedColor)

	// Selected styles
	selectedTrackNumberStyle      = lipgloss.NewStyle().Foreground(accentColor).Background(focusSurfaceColor).Bold(true)
	selectedTrackDescriptionStyle = lipgloss.NewStyle().Foreground(secondaryTextColor).Background(focusSurfaceColor)

	// Status styles for unselected items: green for finished or ready tracks,
	// red for failures, gray for duplicates.
	statusDoneStyle   = greenForeground
	statusFailedStyle = redForeground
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
		return "● Downloading..."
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
	marked            bool
	track             *model.Track
	status            TrackStatus
	format            string
	trackNumberDigits int
}

func (t TrackListItem) FilterValue() string {
	return t.track.FullTitle()
}

func (t TrackListItem) Height() int                         { return 1 }
func (t TrackListItem) Spacing() int                        { return 0 }
func (t TrackListItem) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (t TrackListItem) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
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

	title := item.track.FullTitle()
	desc := item.track.ArtistsString()

	statusPlain := truncateToWidth(item.statusLabel(), trackStatusColumnWidth)
	if plainWidth := runewidth.StringWidth(statusPlain); plainWidth < trackStatusColumnWidth {
		statusPlain += strings.Repeat(" ", trackStatusColumnWidth-plainWidth)
	}
	statusStr := statusPlain

	switch item.status {
	case TrackStatusDuplicate:
		statusStr = grayForeground.Render(statusPlain)
	case TrackStatusDownloaded, TrackStatusReady, TrackStatusAlreadyExists:
		statusStr = statusDoneStyle.Render(statusPlain)
	case TrackStatusError, TrackStatusNotAvailable:
		statusStr = statusFailedStyle.Render(statusPlain)
	}

	trackNumberDigits := item.trackNumberDigits
	if trackNumberDigits <= 0 {
		trackNumberDigits = trackNumberColumnDigits(len(m.Items()))
	}
	trackNumber := formatTrackNumber(index, trackNumberDigits)
	cursor, mark := "  ", "  "
	trackNumberStyleToUse := emptyItemStyle
	if item.marked {
		mark = "✓ "
		trackNumberStyleToUse = markedTrackNumberStyle
	}
	if isSelected {
		trackNumberStyleToUse = selectedTrackNumberStyle
		cursor = "> "
	}

	titleStyleToUse := emptyItemStyle
	paddingStyleToUse := emptyItemStyle
	descStyleToUse := descriptionStyle

	if isSelected {
		titleStyleToUse = selectedItemStyle
		paddingStyleToUse = selectedItemStyle
		descStyleToUse = selectedTrackDescriptionStyle
		statusStr = selectedItemStyle.Render(statusPlain)
	}

	trackNumberRendered := trackNumberStyleToUse.Render(cursor + mark + trackNumber)
	numberWidth := lipgloss.Width(trackNumberRendered)
	statusWidth := trackStatusColumnWidth

	textWidth := m.Width() - numberWidth - statusWidth
	if textWidth < 0 {
		textWidth = 0
	}

	combined := title
	if desc != "" {
		combined = fmt.Sprintf("%s %s", title, desc)
	}
	displayText := truncateToWidth(combined, textWidth)
	titlePart, descPart := splitTrackText(displayText, title)
	paddingWidth := m.Width() - numberWidth - lipgloss.Width(displayText) - statusWidth
	if paddingWidth < 0 {
		paddingWidth = 0
	}
	padding := strings.Repeat(" ", paddingWidth)

	str := fmt.Sprintf("%s%s%s%s%s",
		trackNumberRendered,
		titleStyleToUse.Render(titlePart),
		descStyleToUse.Render(descPart),
		paddingStyleToUse.Render(padding),
		statusStr,
	)

	fmt.Fprint(w, str)
}

const trackStatusColumnWidth = 16

func splitTrackText(displayText, title string) (string, string) {
	titleWidth := runewidth.StringWidth(title)
	currentWidth := 0

	for i, r := range displayText {
		if currentWidth >= titleWidth && r == ' ' {
			return displayText[:i+1], displayText[i+1:]
		}

		currentWidth += runewidth.RuneWidth(r)
	}

	return displayText, ""
}

func truncateToWidth(s string, width int) string {
	if runewidth.StringWidth(s) <= width {
		return s
	}

	dots := "..."
	dotsWidth := runewidth.StringWidth(dots)
	if width <= dotsWidth {
		return strings.Repeat(".", width)
	}

	var b strings.Builder
	currentWidth := 0
	for _, r := range s {
		runeWidth := runewidth.RuneWidth(r)
		if currentWidth+runeWidth > width-dotsWidth {
			break
		}
		b.WriteRune(r)
		currentWidth += runeWidth
	}
	b.WriteString(dots)
	return b.String()
}

func (t TrackListItem) statusLabel() string {
	if t.status != TrackStatusDownloaded {
		return t.status.String()
	}
	format := strings.TrimSpace(t.format)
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
	if width := runewidth.StringWidth(number); width < columnWidth {
		number = strings.Repeat(" ", columnWidth-width) + number
	}
	return number
}
