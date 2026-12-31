package ui

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDownloadClient struct {
	filename string
	err      error
}

func (f *fakeDownloadClient) DownloadTrackWithOptions(
	model.Track,
	string,
	ya.DownloadOptions,
) (string, error) {
	return f.filename, f.err
}

// newTestSession builds a download session over a temp directory.
func newTestSession(t *testing.T, client downloadTrackClient, logger *utils.DownloadLogger) *DownloadSession {
	t.Helper()
	return NewDownloadSession(client, logger, ya.DownloadOptions{}, t.TempDir())
}

// collectEvents drains a session event channel and returns the events in order.
func collectEvents(events <-chan DownloadSessionEvent) []DownloadSessionEvent {
	var collected []DownloadSessionEvent
	for event := range events {
		collected = append(collected, event)
	}
	return collected
}

// snapshotTracks copies the queue into the value slice a session run consumes,
// mirroring DownloadModel.startDownloadSession.
func snapshotTracks(tracks []*TrackProgress) []TrackProgress {
	progress := make([]TrackProgress, 0, len(tracks))
	for _, item := range tracks {
		progress = append(progress, *item)
	}
	return progress
}

// readyProgress is a single ready track queue for a session run.
func readyProgress(uid string) []TrackProgress {
	return []TrackProgress{{
		uid: uid, track: &model.Track{ID: model.FlexibleID("1"), Title: "Song"}, status: TrackStatusReady,
	}}
}

func TestQueueFilenameSuffixesIgnoreCase(t *testing.T) {
	rows := []*TrackProgress{
		{uid: "a", track: &model.Track{ID: "1", Title: "Song"}},
		{uid: "b", track: &model.Track{ID: "2", Title: "SONG"}},
		{uid: "c", track: &model.Track{ID: "3", Title: "song [1]"}},
	}
	assert.Equal(t, map[string]string{"a": "[1-2]", "b": "[2]"}, queueFilenameSuffixes(rows))
}

func TestDownloadSessionUsesFullQueueForFilenameSuffixes(t *testing.T) {
	m := NewDownloadModel(nil)
	m.downloadDir = t.TempDir()
	m.AddTracks([]model.Track{
		{ID: "101", Title: "Song", Available: true},
		{ID: "102", Title: "Song", Available: true},
		{ID: "103", Title: "Solo", Available: true},
		{ID: "101", Title: "Solo", Available: true}, // Duplicate ID.
		{ID: "104", Title: "Solo"},                  // Unavailable.
	})

	for i, suffix := range []string{"[101]", "[102]", ""} {
		row := m.sourceTracks[i]
		m.client = retryClient{download: func(track model.Track, _ string, options ya.DownloadOptions) (string, error) {
			assert.Equal(t, row.track.ID, track.ID)
			assert.Equal(t, suffix, options.FilenameSuffix, "track %s", track.ID)
			return track.Title + options.FilenameSuffix + ".mp3", nil
		}}
		m.marked[row.uid] = true
		for cmd := m.startDownloadSession(downloadQueue); cmd != nil; {
			m, cmd = m.Update(cmd())
		}
		require.Equal(t, TrackStatusDownloaded, row.status)
	}
}

func TestDownloadSessionEmitsSnapshotsWithoutMutatingInput(t *testing.T) {
	input := readyProgress("track-1")
	session := newTestSession(t, &fakeDownloadClient{filename: "downloads/Song.mp3"}, utils.NewDownloadLoggerForWriter(io.Discard))

	events := collectEvents(session.Run(input))

	require.Len(t, events, 2)
	assert.Equal(t, TrackStatusReady, input[0].status)
	assert.Equal(t, TrackStatusDownloading, events[0].Progress.status)
	assert.Equal(t, TrackStatusDownloaded, events[1].Progress.status)
	assert.True(t, events[1].Completed)
}

func TestDownloadSessionTurnsClientErrorIntoCompletedErrorEvent(t *testing.T) {
	session := newTestSession(t, &fakeDownloadClient{err: context.Canceled}, utils.NewDownloadLoggerForWriter(io.Discard))

	var final DownloadSessionEvent
	for event := range session.Run(readyProgress("track-1")) {
		if event.Completed {
			final = event
		}
	}

	assert.Equal(t, TrackStatusError, final.Progress.status)
	assert.Contains(t, final.Progress.errMsg, "context canceled")
}

type blockingDownloadClient struct {
	started chan struct{}
	release chan struct{}
	path    string
}

func (c *blockingDownloadClient) DownloadTrackWithOptions(
	model.Track,
	string,
	ya.DownloadOptions,
) (string, error) {
	close(c.started)
	<-c.release
	return c.path, nil
}

func TestDownloadSessionClosesOnlyAfterWorkersFinish(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	client := &blockingDownloadClient{started: started, release: release, path: "song.mp3"}
	session := newTestSession(t, client, utils.NewDiscardDownloadLogger())
	events := session.Run(readyProgress("track-1"))

	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("session closed before worker started")
		}
		if event.Progress.status != TrackStatusDownloading {
			t.Fatalf("first event status = %v, want Downloading", event.Progress.status)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Downloading event")
	}

	<-started
	select {
	case _, ok := <-events:
		if !ok {
			t.Fatal("session closed before worker release")
		}
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	for range events {
	}
}

func TestDownloadSessionLogsSkippedTracks(t *testing.T) {
	var logs bytes.Buffer
	session := newTestSession(t, &fakeDownloadClient{}, utils.NewDownloadLoggerForWriter(&logs))

	for range session.Run([]TrackProgress{
		{uid: "duplicate", track: &model.Track{ID: model.FlexibleID("1"), Title: "Duplicate"}, status: TrackStatusDuplicate},
		{uid: "unavailable", track: &model.Track{ID: model.FlexibleID("2"), Title: "Unavailable"}, status: TrackStatusNotAvailable},
	}) {
	}

	logOutput := logs.String()
	for _, want := range []string{
		"download session started",
		"reason=duplicate",
		"reason=not_available",
		"track_title=Duplicate",
		"track_title=Unavailable",
		"download session finished",
	} {
		assert.Contains(t, logOutput, want)
	}
}

type panicDownloadClient struct{}

func (panicDownloadClient) DownloadTrackWithOptions(
	model.Track,
	string,
	ya.DownloadOptions,
) (string, error) {
	panic("download failure")
}

func TestDownloadSessionConvertsWorkerPanicToCompletedErrorEvent(t *testing.T) {
	session := newTestSession(t, panicDownloadClient{}, utils.NewDiscardDownloadLogger())

	events := collectEvents(session.Run(readyProgress("track-1")))

	require.Len(t, events, 2)
	assert.Equal(t, TrackStatusError, events[1].Progress.status)
	assert.True(t, events[1].Completed)
	assert.Contains(t, events[1].Progress.errMsg, "download failure")
}
