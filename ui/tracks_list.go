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
	"github.com/charmbracelet/x/ansi"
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

	title := strings.Join(strings.Fields(item.track.FullTitle()), " ")
	desc := strings.Join(strings.Fields(item.track.ArtistsString()), " ")

	statusPlain := lipgloss.NewStyle().Width(trackStatusColumnWidth).Render(ansi.Truncate(item.statusLabel(), trackStatusColumnWidth, "…"))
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
	descStyleToUse := descriptionStyle

	if isSelected {
		titleStyleToUse = selectedItemStyle
		descStyleToUse = selectedTrackDescriptionStyle
		statusStr = selectedItemStyle.Render(statusPlain)
	}

	trackNumberRendered := trackNumberStyleToUse.Render(cursor + mark + trackNumber)
	textWidth := max(0, m.Width()-lipgloss.Width(trackNumberRendered)-trackStatusColumnWidth)

	// Leave room for both columns and a gap before the status.
	titleWidth := min(textWidth, lipgloss.Width(title)+1)
	if textWidth >= 64 {
		titleWidth = textWidth * 3 / 5
	}
	fmt.Fprint(w, trackNumberRendered,
		titleStyleToUse.Render(trackColumn(title, titleWidth)),
		descStyleToUse.Render(trackColumn(desc, textWidth-titleWidth)), statusStr)
}

const trackStatusColumnWidth = 16

func trackColumn(text string, width int) string {
	if width <= 1 {
		return strings.Repeat(" ", width)
	}
	text = ansi.Truncate(text, width-1, "…")
	return text + strings.Repeat(" ", width-lipgloss.Width(text))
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
	if width := lipgloss.Width(number); width < columnWidth {
		number = strings.Repeat(" ", columnWidth-width) + number
	}
	return number
}
