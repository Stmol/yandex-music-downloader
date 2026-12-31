package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"unicode/utf8"
	"ya-music/source"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestDetailsHintWithNoMatches(t *testing.T) {
	m := NewDownloadModel(nil)
	addReadyTracks(&m, 1)
	m.Resize(62, 16)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("no-such-track"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	require.Contains(t, ansi.Strip(m.render()), "No matches")
	require.NotContains(t, ansi.Strip(m.render()), "i details")
	m, _ = m.Update(keyText("i"))
	require.False(t, m.showDetails)

	m.SetSkippedAlbums([]source.SkippedAlbum{{Title: "Missing"}})
	require.Contains(t, ansi.Strip(m.render()), "i details")
	require.Equal(t, 16, lipgloss.Height(m.render()))
	m, _ = m.Update(keyText("i"))
	require.Contains(t, ansi.Strip(m.render()), "Skipped albums")
	m, _ = m.Update(keyText("i"))
	m.SetSkippedAlbums(nil)
	require.NotContains(t, ansi.Strip(m.render()), "i details")
	require.Equal(t, 16, lipgloss.Height(m.render()))

	m.downloadDir = filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(m.downloadDir, nil, 0o600))
	m, _ = m.Update(keyText("D"))
	require.Contains(t, ansi.Strip(m.render()), "i details")
	require.Equal(t, 16, lipgloss.Height(m.render()))
	m, _ = m.Update(keyText("i"))
	require.Contains(t, ansi.Strip(m.render()), "Directory error")
}

func TestDetailsWrapKeycapAndNavigate(t *testing.T) {
	const title = "1️⃣ Acoustic version / live in San Francisco feat. DJ"
	for _, width := range []int{36, 45, 105, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := NewDownloadModel(nil)
			m.AddTracks([]model.Track{
				{ID: "1", Title: title, Available: true},
				{ID: "2", Title: "Bravo", Available: true,
					Albums: []model.Album{{Title: strings.Repeat("1️⃣  ", 200) + "\nEnd"}}},
			})
			m.Resize(width, 12)
			m, _ = m.Update(keyText("i"))
			content := m.detailsPage.GetContent()
			require.LessOrEqual(t, lipgloss.Width(content), m.detailsPage.Width())
			require.Contains(t, strings.ReplaceAll(ansi.Strip(content), "\n", ""), "Title: "+title)
			view := ansi.Strip(m.render())
			require.Contains(t, view, "Title: 1️⃣ Acoustic")
			if width >= 105 {
				lines := strings.Split(view, "\n")
				require.True(t, strings.HasSuffix(lines[2], "╮"), view)
				require.True(t, strings.HasSuffix(lines[len(lines)-3], "╯"), view)
			}

			m, _ = m.Update(keyCode(tea.KeyRight))
			m, _ = m.Update(keyCode(tea.KeyDown))
			view = ansi.Strip(m.render())
			require.Contains(t, view, "Title: Bravo")
			require.Contains(t, view, "Status: Ready")
			content = m.detailsPage.GetContent()
			require.Equal(t, 200, strings.Count(content, "1️⃣"))
			want := "Title: BravoStatus: ReadyAlbum: " + strings.Repeat("1️⃣  ", 200) + "End"
			require.Equal(t, want, strings.ReplaceAll(ansi.Strip(content), "\n", ""))
			require.True(t, strings.HasSuffix(content, "\nEnd"))
			m, _ = m.Update(keyText("J"))
			require.False(t, m.detailsPage.AtTop())
		})
	}
}

func TestDetailsNavigateFilteredPages(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 24}, {Width: 36, Height: 12}} {
		m := NewDownloadModel(nil)
		tracks := nTracks(80)
		for i := range tracks {
			tracks[i].ID = model.FlexibleID(fmt.Sprint(i + 1))
			tracks[i].Title = fmt.Sprintf("Song %02d", i)
			if i%2 == 0 {
				tracks[i].Title += " live"
			}
		}
		m.AddTracks(tracks)
		m.Resize(size.Width, size.Height)
		m.SetSkippedAlbums([]source.SkippedAlbum{{Title: strings.Repeat("Album ", 200)}})
		m, _ = m.Update(keyText("/"))
		m, _ = m.Update(keyText("live"))
		m, _ = m.Update(keyCode(tea.KeyEnter))
		m, _ = m.Update(keyCode(tea.KeySpace))
		marked := m.trackList.SelectedItem().(TrackListItem).uid
		m, _ = m.Update(keyText("i"))
		pageSize := m.trackList.Paginator.PerPage
		require.Less(t, pageSize, len(m.trackList.VisibleItems()))
		m, _ = m.Update(keyText("J"))
		require.False(t, m.detailsPage.AtTop())
		m, _ = m.Update(keyText("K"))
		require.True(t, m.detailsPage.AtTop())
		for _, step := range []struct {
			key   tea.KeyPressMsg
			index int
		}{{keyCode(tea.KeyPgDown), pageSize}, {keyCode(tea.KeyPgUp), 0}, {keyText("j"), 1}, {keyText("k"), 0}} {
			m, _ = m.Update(keyText("J"))
			m, _ = m.Update(step.key)
			require.Equal(t, step.index, m.trackList.Index())
			require.True(t, m.detailsPage.AtTop())
			title := fmt.Sprintf("Song %02d live", 2*step.index)
			require.Contains(t, ansi.Strip(m.render()), "Title: "+title)
			require.Contains(t, m.selectedTrackInfo, title)
		}
		m, _ = m.Update(keyCode(tea.KeyTab))
		m, _ = m.Update(keyCode(tea.KeyRight))
		require.Equal(t, viewFormatFLAC, m.focusedView)
		m, _ = m.Update(keyText("i"))
		require.False(t, m.showDetails)
		require.Equal(t, viewFormatFLAC, m.focusedView)
		require.Equal(t, marked, m.trackList.SelectedItem().(TrackListItem).uid)
		require.True(t, m.marked[marked])
		require.Equal(t, "live", m.trackList.FilterValue())
	}
}

func TestDetailsScrollAndReturnToFilteredControl(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(32)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(fmt.Sprint(i + 1))
		tracks[i].Title = fmt.Sprintf("Имя %02d", i)
		tracks[i].Artists = []model.Artist{{Name: "Артист"}}
	}
	m.AddTracks(tracks)
	m.Resize(64, 20)
	m, _ = m.Update(keyText("o"))
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("i"))
	require.Equal(t, "i", m.trackList.FilterValue())
	m, _ = m.Update(keyCode(tea.KeyEsc))
	m.trackList.SetFilterText("Имя")
	m.trackList.Select(21)
	m, _ = m.Update(keyCode(tea.KeySpace))
	uid := m.trackList.SelectedItem().(TrackListItem).uid
	m, _ = m.Update(keyCode(tea.KeyDown))
	row := m.tracksProgress[22]
	row.status = TrackStatusError
	row.filename = "incomplete.mp3"
	row.errMsg = "Ошибка\n" + strings.Repeat("е́👩‍💻", 240) + "Конец\nAuthorization: OAuth SECRET\nhttps://user:SECRET@host/?sign=SECRET\n\x1b]52;c;payload\a"
	m.recountQueue()
	m.SetSkippedAlbums([]source.SkippedAlbum{{Title: strings.Repeat("Альбом ", 40)}, {Title: "Последний"}})
	m, _ = m.Update(keyCode(tea.KeyTab))
	m, _ = m.Update(keyText("i"))
	for _, sz := range []tea.WindowSizeMsg{{Width: 120, Height: 34}, {Width: 80, Height: 24}, {Width: 64, Height: 20}, {Width: 45, Height: 16}, {Width: 36, Height: 12}} {
		m, _ = m.Update(sz)
		view := m.render()
		require.True(t, utf8.ValidString(view))
		require.LessOrEqual(t, lipgloss.Height(view), sz.Height)
		require.LessOrEqual(t, lipgloss.Width(view), sz.Width)
		plain := ansi.Strip(view)
		require.Contains(t, plain, "i details")
		require.Contains(t, plain, "Download selected")
		require.Contains(t, plain, "Title: Имя 22")
		require.Contains(t, plain, ">   23.")
		if sz.Height >= 20 {
			require.Contains(t, plain, "Artist: Артист")
			require.Contains(t, view, "Ошибка")
		}
	}
	var seen strings.Builder
	for range m.detailsPage.TotalLineCount() {
		view := m.render()
		require.NotContains(t, view, "SECRET")
		require.NotContains(t, view, "\x1b]")
		require.NotContains(t, view, "incomplete.mp3")
		seen.WriteString(ansi.Strip(m.detailsPage.View()))
		if m.detailsPage.AtBottom() {
			break
		}
		m, _ = m.Update(keyText("J"))
	}
	require.Equal(t, 240, strings.Count(seen.String(), "е́👩‍💻"))
	require.Contains(t, seen.String(), "Конец")
	require.Contains(t, seen.String(), "Последний")
	m, _ = m.Update(keyText("i"))
	require.Equal(t, viewFormatMP3, m.focusedView)
	require.Equal(t, "Имя", m.trackList.FilterValue())
	require.True(t, m.bySource)
	require.True(t, m.marked[uid])
	require.Equal(t, row.uid, m.trackList.SelectedItem().(TrackListItem).uid)
	require.NotContains(t, m.render(), "SECRET")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	m, _ = m.Update(keyCode(tea.KeyDown))
	m, _ = m.Update(keyText("i"))
	require.Contains(t, m.render(), "Имя 23")
	require.NotContains(t, m.render(), "Ошибка")
}

func TestDetailsFollowProgressAndMissingFile(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "1", Title: "First"},
		{ID: "2", Title: "Second", Available: true},
	})
	m.Resize(80, 24)
	m, _ = m.Update(keyText("D"))
	require.Contains(t, ansi.Strip(m.render()), "i details")
	m, _ = m.Update(keyText("i"))
	m, _ = m.Update(keyCode(tea.KeyDown))
	require.True(t, m.isDownloading)
	row := *m.tracksProgress[1]
	require.Equal(t, row.uid, m.trackList.SelectedItem().(TrackListItem).uid)
	row.status = TrackStatusDownloaded
	row.filename = filepath.Join(m.downloadDir, strings.Repeat("Путь👩‍💻", 10)+".mp3")
	m, cmd := m.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
	require.NotNil(t, cmd)
	for _, sz := range []tea.WindowSizeMsg{{Width: 105, Height: 12}, {Width: 120, Height: 34}} {
		m.Resize(sz.Width, sz.Height)
		view := ansi.Strip(m.render())
		require.Contains(t, view, "1/1 processed")
		require.Equal(t, sz.Height, lipgloss.Height(view))
		require.LessOrEqual(t, lipgloss.Width(view), sz.Width)
		require.Contains(t, strings.ReplaceAll(m.detailsPage.GetContent(), "\n", ""), row.filename)
	}
	m, _ = m.Update(DownloadEndMsg{})
	m, cmd = m.Update(keyText("R"))
	require.NotNil(t, cmd)
	m, _ = m.Update(cmd())
	require.Contains(t, ansi.Strip(m.render()), "Status: Ready")
	require.NotContains(t, m.render(), ".mp3")
}

func TestDetailsKeepSearchableTitleWithToken(t *testing.T) {
	const title = "Sleep Token: Live in London"
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{{Title: title, Available: true}})
	m.Resize(80, 24)
	m.trackList.SetFilterText("London")
	require.Len(t, m.trackList.VisibleItems(), 1)
	m, _ = m.Update(keyText("i"))
	require.Contains(t, ansi.Strip(m.render()), "Title: "+title)
	require.NotContains(t, queueText("X-Auth-Token: PRIVATE\nToken: PRIVATE\ntoken=PRIVATE"), "PRIVATE")
	require.NotContains(t, queueDiagnostic("rejected token: PRIVATE"), "PRIVATE")
}

func TestDetailsDistinguishCredentialsFromNames(t *testing.T) {
	root := StartUi(nil)
	root.tokenModel.currentToken = " SECRET "
	root.initState = UiStateDownloading
	m := &root.downloadModel
	m.AddTracks([]model.Track{{Title: "Authorization", Artists: []model.Artist{{Name: "Bearer of Light"}}, Available: true}})
	m.Resize(120, 34)
	row := *m.tracksProgress[0]
	row.status = TrackStatusError
	row.errMsg = "rejected SECRET\nBearer PRIVATE\nhttps://host/path?sign=PRIVATE\n\x1b[2J"
	updated, _ := root.Update(DownloadProgressUpdateMsg{progress: row, completed: true})
	updated, _ = updated.Update(keyText("i"))
	view := updated.View().Content
	require.NotContains(t, view, "SECRET")
	require.NotContains(t, view, "PRIVATE")
	require.NotContains(t, view, "\x1b[2J")
	require.Contains(t, view, "Authorization")
	require.Contains(t, view, "Bearer of Light")
	require.Equal(t, "Sign: Love.mp3", queueText("Sign: Love.mp3"))
}

func TestDetailsStyleOnlyFieldLabels(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{{
		Title: "Song\nFile: subtitle", Artists: []model.Artist{{Name: "Band"}},
		Albums: []model.Album{{Title: "Record", Genre: "Rock", Year: 2024,
			TrackPosition: model.TrackPosition{Index: 7}}},
		Available: true,
	}})
	row := m.tracksProgress[0]
	row.status, row.filename = TrackStatusDownloaded, "song.mp3"
	m.errorMsg = "Error\nArtist: diagnostic"
	m.Resize(80, 36)
	m, _ = m.Update(keyText("i"))
	for _, palette := range []*theme{darkTheme, lightTheme} {
		m.setTheme(palette)
		view := m.render()
		for _, label := range []string{"Title:", "Artist:", "Status:", "Album:", "Genre:", "Position:", "Year:", "File:"} {
			require.Contains(t, view, palette.muted.Render(label)+" ")
		}
		require.Contains(t, view, "File: subtitle")
		require.Contains(t, view, "Artist: diagnostic")
		rows := m.detailLines(4)
		require.Equal(t, palette.muted.Render("Titl"), rows[0])
		require.Equal(t, palette.muted.Render("e:")+" S", rows[1])
	}
}

func TestDetailsPanelLayoutAndMetadata(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "2", Title: "Second", Artists: []model.Artist{{Name: "Artist"}},
			Albums: []model.Album{{
				Title: "Album name", Genre: "Rock\nAuthorization: SECRET", Year: 2024,
				TrackPosition: model.TrackPosition{Volume: 2, Index: 7},
			}}},
		{ID: "1", Title: "First", MetaData: model.MetaData{Year: 2001}},
	})
	m.Resize(105, 12)
	m, _ = m.Update(keyText("i"))
	content := ansi.Strip(m.detailsPage.GetContent())
	require.Contains(t, content, "Year: 2001")
	require.NotContains(t, content, "Album:")
	require.NotContains(t, content, "Artist:")
	m, _ = m.Update(keyText("j"))
	for _, sz := range []tea.WindowSizeMsg{{Width: 105, Height: 12}, {Width: 36, Height: 12}, {Width: 120, Height: 34}} {
		m, _ = m.Update(sz)
		view := ansi.Strip(m.render())
		require.Equal(t, sz.Height, lipgloss.Height(view))
		require.LessOrEqual(t, lipgloss.Width(view), sz.Width)
		require.Contains(t, view, "Track details · 02 / 2")
		require.Contains(t, view, "Title: Second")
		require.NotContains(t, view, "SECRET")
		if sz.Width == 36 {
			require.NotContains(t, view, "╭")
			continue
		}
		lines := strings.Split(view, "\n")
		require.Contains(t, lines[0], "DOWNLOAD QUEUE")
		require.Contains(t, lines[2], "╮ ╭")
		require.Contains(t, lines[3], "│ Track details")
		require.Contains(t, lines[4], ">   02. Second")
		require.Contains(t, lines[sz.Height-3], "╯ ╰")
		for _, line := range lines[2 : sz.Height-2] {
			require.Equal(t, sz.Width, lipgloss.Width(line), line)
		}
	}
	view := ansi.Strip(m.render())
	for _, field := range []string{"Album: Album name", "Year: 2024", "Genre: Rock", "Position: Disc 2 · Track 7"} {
		require.Contains(t, view, field)
	}
	m, _ = m.Update(keyText("o"))
	view = ansi.Strip(m.render())
	require.Contains(t, view, "Track details · 01 / 2")
	require.Contains(t, view, "Title: Second")
	_, back := m.Update(keyText("b"))
	require.NotNil(t, back)
	require.IsType(t, BackToURLMsg{}, back())
}

func TestDetailsKeepQueueActions(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	addReadyTracks(&m, 4)
	m.Resize(80, 24)
	m, _ = m.Update(keyText("i"))
	m, _ = m.Update(keyCode(tea.KeySpace))
	require.Len(t, m.marked, 1)
	require.Contains(t, ansi.Strip(m.render()), "Download selected")
	m, check := m.Update(keyText("2"))
	m, _ = m.Update(check())
	require.Equal(t, "flac", strings.ToLower(string(m.downloadOptions.AudioFormat)))
	m, _ = m.Update(keyText("D"))
	require.True(t, m.isDownloading)
	defer m.cancelSession()
	require.Len(t, m.sessionSelection, 1)
	require.Contains(t, ansi.Strip(m.render()), "Status: Queued")
	m, _ = m.Update(keyText("q"))
	require.True(t, m.shutdownRequested)
}

func TestFilteredQueueStatusDetails(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Beta", Available: true},
		{ID: "3", Title: "Bravo"},
	})
	m.tracksProgress[1].status = TrackStatusAlreadyExists
	m.updateTrackList()
	m.trackList.SetFilterText("B")
	m, _ = m.Update(keyText("i"))
	for _, palette := range []*theme{darkTheme, lightTheme} {
		m.setTheme(palette)
		for _, width := range []int{36, 120} {
			m.Resize(width, 24)
			view := m.render()
			require.Contains(t, ansi.Strip(view), "On disk")
			require.Contains(t, view, palette.unavailable.Render("Not available"))
			require.Contains(t, ansi.Strip(view), "Status: Already exists")
			m, _ = m.Update(keyCode(tea.KeyDown))
			view = m.render()
			require.Contains(t, view, palette.unavailable.Background(palette.surface).Render("Not available"))
			require.Contains(t, view, palette.muted.Render("Status:")+" "+palette.unavailable.Render("Not available"))
			m, _ = m.Update(keyCode(tea.KeyUp))
		}
	}
}

func TestDownloadSpinnerFollowsSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewDownloadModel(nil)
		m.downloadDir = t.TempDir()
		m.Resize(120, 34)
		client := gatedClient{started: make(chan string, 2), release: make(chan struct{})}
		m.client = client
		m.AddTracks([]model.Track{
			{ID: "1", Title: "Alpha", Available: true},
			{ID: "2", Title: "Beta", Available: true},
		})
		m, cmd := m.Update(keyText("D"))
		m, _ = m.Update(keyText("i"))
		for range 3 { // Session and two active tracks.
			m, cmd = m.Update(cmd())
		}
		for _, frame := range []string{"◐", "◓", "◑", "◒", "◐"} {
			view := ansi.Strip(m.render())
			require.Equal(t, 3, strings.Count(view, frame+" Downloading"), view)
			require.Contains(t, view, "Status: "+frame+" Downloading")
			require.NotContains(t, view, "Downloading...")
			tick := cmd()
			require.IsType(t, downloadTickMsg{}, tick)
			m, cmd = m.Update(tick)
		}

		// A tick in flight during cancellation must still drain the event stream.
		late := cmd()
		m, _ = m.Update(keyText("q"))
		close(client.release)
		m, cmd = m.Update(late)
		require.NotNil(t, cmd)
		for cmd != nil {
			m, cmd = m.Update(cmd())
		}
		require.False(t, m.isDownloading)
		require.NotContains(t, ansi.Strip(m.render()), "Downloading")
		m, cmd = m.Update(late)
		require.Nil(t, cmd)

		m.client = selectionClient{}
		m, cmd = m.Update(keyText("R"))
		m, _ = m.Update(cmd())
		m, cmd = m.Update(keyText("D"))
		m, cmd = m.Update(cmd())
		m, stale := m.Update(late)
		require.Nil(t, stale)
		require.Zero(t, m.downloadFrame)
		for cmd != nil {
			m, cmd = m.Update(cmd())
		}
		require.Equal(t, 2, m.sessionSavedCount)
	})
}
