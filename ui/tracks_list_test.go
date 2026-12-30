package ui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renderItemAt renders items[index] through a throwaway list of the given
// width and returns the ANSI-stripped row.
func renderItemAt(items []list.Item, width, index int) string {
	modelList := list.New(items, trackDelegate{theme: darkTheme}, width, 20)
	var row bytes.Buffer
	trackDelegate{theme: darkTheme}.Render(&row, modelList, index, items[index])
	return ansi.Strip(row.String())
}

// renderRow renders a single item through a throwaway list of the given width.
func renderRow(item TrackListItem, width int) string {
	return renderItemAt([]list.Item{item}, width, 0)
}

func TestTrackListItemRenderKeepsStatusColumnAlignedForTripleDigitIndexes(t *testing.T) {
	items := make([]list.Item, 120)
	for i := range items {
		items[i] = TrackListItem{
			uid: "item",
			track: &model.Track{
				Title:   "Mystic Passage",
				Artists: []model.Artist{{Name: "Margot Reisinger"}},
			},
			trackListStatus: &trackListStatus{status: TrackStatusReady},
		}
	}

	marked := items[90].(TrackListItem)
	marked.marked = true
	items[90] = marked
	twoDigitRow := renderItemAt(items, 40, 90)
	threeDigitRow := renderItemAt(items, 40, 100)

	assert.True(t, strings.HasPrefix(twoDigitRow, "  ✓  91. Mystic"))
	assert.True(t, strings.HasPrefix(threeDigitRow, "    101. Mystic"))
	for _, row := range []string{twoDigitRow, threeDigitRow} {
		assert.Equal(t, 40, ansi.StringWidth(row))
		prefix, _, _ := strings.Cut(row, "Ready")
		assert.Equal(t, 26, ansi.StringWidth(prefix))
	}
}

func TestTrackListItemRenderFillsListWidth(t *testing.T) {
	tests := []struct {
		name     string
		item     TrackListItem
		width    int
		contains string
	}{
		{"ready track", TrackListItem{
			uid:             "item",
			track:           &model.Track{Title: "Intazrin", Artists: []model.Artist{{Name: "D"}}},
			trackListStatus: &trackListStatus{status: TrackStatusReady},
		}, 160, ""},
		{"existing file", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusAlreadyExists},
		}, 36, "Already Exists"},
		{"unavailable", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusNotAvailable},
		}, 36, "Not Available"},
		{"downloaded mp3", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusDownloaded, format: "MP3"},
		}, 80, ""},
		{"downloaded flac", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusDownloaded, format: "FLAC"},
		}, 80, "✓ FLAC"},
		{"oversized format label", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusDownloaded, format: "SUPERLONGFORMATNAME"},
		}, 80, ""},
		{"downloading marker", TrackListItem{
			uid: "item", track: &model.Track{Title: "Song"}, trackListStatus: &trackListStatus{status: TrackStatusDownloading},
		}, 80, "◐ Downloading"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := renderRow(tt.item, tt.width)
			if tt.contains != "" {
				assert.Contains(t, row, tt.contains)
			}
			assert.Equal(t, tt.width, ansi.StringWidth(row))
		})
	}
}

func TestTrackListItemDownloadedStatusDefaultsToMP3(t *testing.T) {
	item := TrackListItem{trackListStatus: &trackListStatus{status: TrackStatusDownloaded}}

	assert.Equal(t, "✓ MP3", item.statusLabel(0))
}

func TestTrackListItemKeepsNumberAndTitleColumnsStableWhenHidingDuplicates(t *testing.T) {
	m := NewDownloadModel(nil)
	m.tracksProgress = make([]*TrackProgress, 108)
	for i := range m.tracksProgress {
		status := TrackStatusReady
		if (i+1)%4 == 0 {
			status = TrackStatusDuplicate
		}
		m.tracksProgress[i] = &TrackProgress{
			uid:    fmt.Sprintf("track-%d", i),
			track:  &model.Track{Title: "Stable Track"},
			status: status,
		}
	}

	m.updateTrackList()

	renderFirstRow := func() string {
		items := m.trackList.Items()
		var row bytes.Buffer
		trackDelegate{theme: darkTheme}.Render(&row, m.trackList, 0, items[0])
		return ansi.Strip(row.String())
	}

	fullPlain := renderFirstRow()

	_, _ = m.Update(keyText("t"))
	assert.Len(t, m.trackList.Items(), 81)
	hiddenPlain := renderFirstRow()

	assert.Contains(t, fullPlain, "01. Stable Track")
	assert.Contains(t, hiddenPlain, "01. Stable Track")
	assert.Equal(t, strings.Index(fullPlain, "Stable Track"), strings.Index(hiddenPlain, "Stable Track"))
	assert.Equal(t, strings.Index(fullPlain, "Ready"), strings.Index(hiddenPlain, "Ready"))
}

func TestFormatTrackNumberAddsLeadingZeroOnlyToSingleDigits(t *testing.T) {
	assert.Equal(t, "01. ", formatTrackNumber(0, 2))
	assert.Equal(t, "10. ", formatTrackNumber(9, 2))
	assert.Equal(t, " 01. ", formatTrackNumber(0, 3))
	assert.Equal(t, " 10. ", formatTrackNumber(9, 3))
	assert.Equal(t, "100. ", formatTrackNumber(99, 3))
}

func TestTrackArtistFollowsTitleWithoutMovingStatus(t *testing.T) {
	item := TrackListItem{
		uid: "item",
		track: &model.Track{
			Title:   "広いタイトル🙂",
			Artists: []model.Artist{{Name: "演奏者"}},
		},
		trackListStatus: &trackListStatus{status: TrackStatusReady},
	}
	for _, width := range []int{80, 120, 200} {
		row := renderRow(item, width)
		require.Contains(t, row, ">   01. 広いタイトル🙂 演奏者 ")
		require.Equal(t, width, ansi.StringWidth(row))
		prefix, _, found := strings.Cut(row, "Ready")
		require.True(t, found)
		require.Equal(t, width-trackStatusColumnWidth, ansi.StringWidth(prefix))
	}
}

func TestTrackStatusKeepsGapAfterLongText(t *testing.T) {
	item := TrackListItem{
		track: &model.Track{
			Title:   strings.Repeat("Длинное", 15),
			Artists: []model.Artist{{Name: strings.Repeat("Artist", 12)}},
		},
		trackListStatus: &trackListStatus{status: TrackStatusQueued},
	}
	narrow := renderRow(item, 36)
	assert.Contains(t, narrow, "… Queued")
	assert.Equal(t, 36, ansi.StringWidth(narrow))
	wide := renderRow(item, 116)
	assert.Contains(t, wide, "… Artist")
	assert.Contains(t, wide, "… Queued")
	assert.Equal(t, 116, ansi.StringWidth(wide))
}

func TestTrackColumnsKeepKeycapsAndStatusAligned(t *testing.T) {
	const name = "1️⃣2️⃣abcdefghijklm"
	for _, tc := range []struct{ field, title, artist string }{
		{"title", name, ""},
		{"artist", "X", name},
	} {
		for _, filter := range []struct{ query, highlight string }{
			{"", ""}, {"a", "a"}, {"m", "m"}, {"2", "2️⃣"},
		} {
			t.Run(tc.field+"/"+filter.query, func(t *testing.T) {
				m := NewDownloadModel(nil)
				m.AddTracks([]model.Track{{
					ID: "1", Title: tc.title, Available: true,
					Artists: []model.Artist{{Name: tc.artist}},
				}})
				m.Resize(36, 12)
				if filter.query != "" {
					m.trackList.SetFilterText(filter.query)
				}
				var row bytes.Buffer
				trackDelegate{theme: &theme{}}.Render(&row, m.trackList, 0, m.trackList.SelectedItem())
				plain := ansi.Strip(row.String())
				prefix, _, found := strings.Cut(plain, "Ready")
				require.True(t, found)
				require.Equal(t, m.trackList.Width(), ansi.StringWidth(plain))
				require.Equal(t, m.trackList.Width()-trackStatusColumnWidth, ansi.StringWidth(prefix))
				require.True(t, strings.HasSuffix(prefix, " "))
				if filter.query != "m" {
					require.Contains(t, prefix, "1️⃣2️⃣")
				}
				if filter.highlight != "" {
					require.Contains(t, row.String(), lipgloss.NewStyle().Bold(true).Underline(true).Render(filter.highlight))
				}
			})
		}
	}
}

func TestTrackFilterHighlightsUnicodeAndKeepsStatus(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{{
		ID: "1", Title: "ab🎸1234567Яz 👩‍💻   Дом Mix", Version: "Live", Available: true,
		Artists: []model.Artist{{Name: "First"}, {Name: "🎸  Весна и лето 🌊 " + strings.Repeat("風", 100) + "Зной"}},
	}})
	for _, tc := range []struct{ query, highlight string }{
		{"я", "Я"}, {"дом", "Дом"}, {"м mi", "м Mi"}, {"live", "Live"}, {"вес", "Вес"}, {"👩", "👩‍💻"}, {"зной", "Зной"},
	} {
		m.trackList.SetFilterText(tc.query)
		require.Len(t, m.trackList.VisibleItems(), 1, tc.query)
		for _, width := range []int{31, 36, 120, 200} {
			m.trackList.SetWidth(width)
			var row bytes.Buffer
			trackDelegate{theme: &theme{}}.Render(&row, m.trackList, 0, m.trackList.SelectedItem())
			plain := ansi.Strip(row.String())
			require.True(t, utf8.ValidString(plain))
			prefix, _, found := strings.Cut(plain, "Ready")
			require.True(t, found)
			require.Equal(t, width-trackStatusColumnWidth, ansi.StringWidth(prefix))
			require.Contains(t, row.String(), lipgloss.NewStyle().Bold(true).Underline(true).Render(tc.highlight))
		}
	}
}
