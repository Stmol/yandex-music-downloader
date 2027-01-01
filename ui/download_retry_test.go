package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type retryClient struct {
	*ya.Client
	download func(model.Track, string, ya.DownloadOptions) (string, error)
}

func (c retryClient) DownloadTrackWithOptions(track model.Track, dir string, options ya.DownloadOptions) (string, error) {
	return c.download(track, dir, options)
}

func TestPagePastFailedTrack(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Alpha", Available: true},
		{ID: "2", Title: "Bravo", Available: true},
	})
	m.trackList.SetHeight(1)
	m.tracksProgress[0].status = TrackStatusError
	m.tracksProgress[0].errMsg = "Network failure"
	m.recountQueue()
	require.Contains(t, ansi.Strip(m.headerBlock()), "Network failure")
	m, _ = m.Update(keyText("f"))
	require.Equal(t, 1, m.trackList.Index())
	assert.Contains(t, ansi.Strip(m.headerBlock()), "Bravo")
	assert.NotContains(t, ansi.Strip(m.headerBlock()), "Network failure")
}

func TestRetryFailed(t *testing.T) {
	m := NewDownloadModel(nil)
	m.Resize(45, 28)
	dir := t.TempDir()
	m.downloadDir = dir
	m.AddTracks([]model.Track{
		{ID: "1", Title: "A", Available: true},
		{ID: "2", Title: "B", Available: true},
		{ID: "3", Title: "C", Available: true},
		{ID: "4", Title: "D"},
		{ID: "5", Title: "Echo", Available: true},
		{ID: "5", Title: "Echo copy", Available: true},
		{ID: "6", Title: "Green", Available: true},
	})
	m, _ = m.Update(keyCode(tea.KeySpace))
	m.trackList.SetHeight(1)
	m, _ = m.Update(keyText("f"))
	require.Equal(t, 1, m.trackList.Paginator.Page)
	rows := m.tracksProgress
	rows[1].status, rows[1].filename = TrackStatusDownloaded, "B.mp3"
	rows[2].status, rows[2].filename = TrackStatusAlreadyExists, filepath.Join(dir, "C.flac")
	require.NoError(t, os.WriteFile(rows[2].filename, nil, 0600))
	for _, row := range []*TrackProgress{rows[4], rows[6]} {
		row.status, row.errMsg, row.filename = TrackStatusError, "old error", "old.mp3"
	}
	m.recountQueue()
	m, _ = m.Update(keyText("f"))
	require.Equal(t, 2, m.trackList.Paginator.Page)
	require.False(t, m.isDownloading)
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("r"))
	assert.Equal(t, "r", m.trackList.FilterValue())
	assert.NotContains(t, ansi.Strip(renderActionBar(m)), "retry failed")
	m, _ = m.Update(keyCode(tea.KeyEnter))
	assert.Contains(t, ansi.Strip(m.headerBlock()), "old error")
	m, check := m.Update(keyText("2"))
	m, _ = m.Update(check())
	require.Equal(t, TrackStatusReady, rows[1].status)
	require.Equal(t, TrackStatusAlreadyExists, rows[2].status)
	before := snapshotTracks(rows)
	for _, hint := range []string{"r retry failed (2)", "r retry failed tracks"} {
		view := ansi.Strip(m.render())
		assert.LessOrEqual(t, lipgloss.Width(view), 45)
		assert.Contains(t, strings.Join(strings.Fields(view), " "), hint)
		m, _ = m.Update(keyText("?"))
	}

	calls := make(chan string, len(rows))
	m.client = retryClient{download: func(track model.Track, target string, options ya.DownloadOptions) (string, error) {
		calls <- track.Title
		assert.Equal(t, dir, target)
		assert.Equal(t, ya.AudioFormatFLAC, options.AudioFormat)
		if track.Title == "Green" {
			return "", errors.New("new error")
		}
		return track.Title + ".flac", nil
	}}
	m, cmd := m.Update(keyText("r"))
	require.NotNil(t, cmd)
	assert.Equal(t, 2, m.sessionTotal)
	assert.Zero(t, m.errorCount)
	assert.NotContains(t, ansi.Strip(renderActionBar(m)), "retry failed")
	var completed []string
	for cmd != nil {
		msg := cmd()
		m, cmd = m.Update(msg)
		if event, ok := msg.(DownloadProgressUpdateMsg); ok {
			if event.completed {
				completed = append(completed, event.progress.uid)
			} else {
				assert.Empty(t, event.progress.errMsg)
				assert.Empty(t, event.progress.filename)
			}
			assert.Equal(t, float64(len(completed))/2, m.sessionProgress())
		}
	}
	close(calls)
	var titles []string
	for title := range calls {
		titles = append(titles, title)
	}
	assert.ElementsMatch(t, []string{"Echo", "Green"}, titles)
	assert.ElementsMatch(t, []string{rows[4].uid, rows[6].uid}, completed)
	assert.Equal(t, before[:4], snapshotTracks(rows[:4]))
	assert.Equal(t, before[5], *rows[5])
	assert.Equal(t, "Echo.flac", rows[4].filename)
	assert.Equal(t, "new error", rows[6].errMsg)
	assert.Contains(t, ansi.Strip(m.headerBlock()), "new error")
	assert.Equal(t, 2, m.downloadedCount)
	assert.Equal(t, 1, m.errorCount)
	assert.Contains(t, ansi.Strip(renderActionBar(m)), "r retry failed (1)")

	m.client = selectionClient{}
	m, _ = m.Update(keyCode(tea.KeyTab))
	m, cmd = m.Update(keyText("r"))
	require.NotNil(t, cmd)
	assert.Zero(t, m.sessionProgress())
	assert.Equal(t, 1, m.sessionTotal)
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	assert.Equal(t, 1, m.sessionCompletedCount)
	assert.Equal(t, 3, m.downloadedCount)
	assert.Zero(t, m.errorCount)
	assert.Equal(t, "Green.mp3", rows[6].filename)
	assert.Equal(t, "r", m.trackList.FilterValue())
	assert.Equal(t, map[string]bool{rows[0].uid: true}, m.marked)
	assert.NotContains(t, ansi.Strip(renderActionBar(m)), "retry failed")
	m, cmd = m.Update(keyText("r"))
	assert.Nil(t, cmd)
	assert.False(t, m.isDownloading)
}

func TestCancelRetryFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewDownloadModel(nil)
		m.downloadDir = t.TempDir()
		m.concurrency = 1
		m.AddTracks([]model.Track{
			{ID: "1", Title: "A", Available: true},
			{ID: "2", Title: "B", Available: true},
			{ID: "3", Title: "C", Available: true},
		})
		for _, row := range m.tracksProgress {
			row.status, row.errMsg = TrackStatusError, "old error"
		}
		m.recountQueue()
		release := make(chan struct{})
		m.client = retryClient{download: func(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
			if track.Title == "A" {
				return "", errors.New("still failed")
			}
			assert.Equal(t, "B", track.Title)
			<-release
			return "", context.Canceled
		}}
		m, cmd := m.Update(keyText("r"))
		require.NotNil(t, cmd)
		for m.tracksProgress[1].status != TrackStatusDownloading {
			require.NotNil(t, cmd)
			m, cmd = m.Update(cmd())
		}
		synctest.Wait()
		assert.Equal(t, 1, m.errorCount)
		assert.Contains(t, ansi.Strip(m.renderTrackList()), "Queued")
		m, _ = m.Update(keyText("q"))
		m, second := m.Update(keyText("r"))
		assert.Nil(t, second)
		assert.True(t, m.shutdownRequested)
		close(release)
		for cmd != nil {
			m, cmd = m.Update(cmd())
		}
		assert.Equal(t, 2, m.downloadableCount)
		assert.NotContains(t, ansi.Strip(m.renderTrackList()), "Queued")
		assert.Equal(t, 1, m.errorCount)
		m.client = selectionClient{}
		m, cmd = m.Update(keyText("r"))
		require.NotNil(t, cmd)
		assert.Equal(t, 1, m.sessionTotal)
		for cmd != nil {
			m, cmd = m.Update(cmd())
		}
		assert.Equal(t, "A.mp3", m.tracksProgress[0].filename)
		assert.Equal(t, 2, m.downloadableCount)
		assert.Zero(t, m.errorCount)
	})
}

func TestNextErrorAcrossFilteredPages(t *testing.T) {
	m := NewDownloadModel(nil)
	m.AddTracks([]model.Track{
		{ID: "1", Title: "Live C", Available: true},
		{ID: "2", Title: "Live A", Available: true},
		{ID: "3", Title: "Live B", Available: true},
		{ID: "4", Title: "Other", Available: true},
		{ID: "5", Title: "Live D", Available: true},
	})
	rows := m.tracksProgress
	a, b, c, d, hidden := rows[0], rows[1], rows[2], rows[3], rows[4]
	m, _ = m.Update(keyCode(tea.KeySpace))
	for _, row := range []*TrackProgress{b, c, d, hidden} {
		row.status, row.errMsg = TrackStatusError, "Failed "+row.track.Title
	}
	m.recountQueue()
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("Live"))
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m.trackList.SetHeight(1)
	jump := func(want *TrackProgress, page int) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = m.Update(keyText("]"))
		require.Nil(t, cmd)
		require.Equal(t, page, m.trackList.Paginator.Page)
		require.Equal(t, want.uid, m.trackList.SelectedItem().(TrackListItem).uid)
		require.Contains(t, ansi.Strip(m.headerBlock()), want.errMsg)
		require.Equal(t, "Live", m.trackList.FilterValue())
		require.Equal(t, map[string]bool{a.uid: true}, m.marked)
	}
	jump(b, 1)
	jump(c, 2)
	jump(d, 3)
	jump(b, 1)
	require.False(t, m.isDownloading)
	m, _ = m.Update(keyText("o"))
	require.Equal(t, a.uid, m.trackList.SelectedItem().(TrackListItem).uid)
	jump(b, 2)
	jump(d, 3)
	jump(c, 0)
	m.isDownloading = true
	m.sessionSelection = map[string]bool{b.uid: true}
	m.sessionTotal = 1
	fixed := *b
	fixed.status, fixed.errMsg, fixed.filename = TrackStatusDownloaded, "", "B.mp3"
	m, _ = m.Update(DownloadProgressUpdateMsg{progress: fixed, completed: true})
	jump(d, 3)
	require.True(t, m.isDownloading)
	require.Equal(t, map[string]bool{b.uid: true}, m.sessionSelection)

	m.Resize(45, 16)
	m, _ = m.Update(keyText("i"))
	m, _ = m.Update(keyText("]"))
	require.Contains(t, ansi.Strip(m.renderDetails()), c.errMsg)
}

func TestNextErrorHiddenOrAbsent(t *testing.T) {
	m := NewDownloadModel(nil)
	tracks := nTracks(19)
	for i := range tracks {
		tracks[i].ID = model.FlexibleID(fmt.Sprint(i + 1))
		tracks[i].Title = fmt.Sprintf("Track %02d ]", i)
	}
	tracks[1].Title = "Track 01"
	m.AddTracks(tracks)
	m.Resize(36, 12)
	m, _ = m.Update(keyText("]"))
	require.Zero(t, m.trackList.Index())
	require.NotContains(t, ansi.Strip(m.render()), "Errors hidden")
	m.tracksProgress[1].status = TrackStatusError
	m.recountQueue()
	m, _ = m.Update(keyText("/"))
	m, _ = m.Update(keyText("]"))
	require.Equal(t, "]", m.trackList.FilterValue())
	m, _ = m.Update(keyCode(tea.KeyEnter))
	m, _ = m.Update(keyText("]"))
	require.Equal(t, m.tracksProgress[0].uid, m.trackList.SelectedItem().(TrackListItem).uid)
	require.Greater(t, m.trackList.Paginator.TotalPages, 1)
	require.Contains(t, ansi.Strip(m.render()), "Errors hidden · Esc to clear")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	for range 2 {
		m, _ = m.Update(keyText("]"))
		require.Equal(t, 1, m.trackList.Index())
		require.NotContains(t, ansi.Strip(m.render()), "Errors hidden")
	}
}
