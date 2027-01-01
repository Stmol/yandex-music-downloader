package batch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"ya-music/ya"
	"ya-music/ya/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClient struct {
	results map[string]fakeResult
	// panicOn makes the download of the track with this ID panic.
	panicOn string
}

type fakeResult struct {
	filename string
	err      error
}

func (c fakeClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	if c.panicOn != "" && track.ID.String() == c.panicOn {
		panic("boom")
	}
	result := c.results[track.ID.String()]
	return result.filename, result.err
}

func TestRunReportsTrackLifecycleAndContinuesAfterErrors(t *testing.T) {
	events := collect(Run(Config{
		Client: fakeClient{results: map[string]fakeResult{
			"1": {filename: "first.mp3"},
			"2": {err: errors.New("access denied")},
		}},
		Tracks: []model.Track{
			{ID: "1", Title: "First", Available: true},
			{ID: "2", Title: "Second", Available: true},
		},
		Concurrency: 1,
	}))

	require.Len(t, events, 4)
	assert.Equal(t, StatusDownloading, findEvent(t, events, 1, StatusDownloading).Status)
	assert.Equal(t, StatusDownloading, findEvent(t, events, 2, StatusDownloading).Status)
	findEvent(t, events, 1, StatusDone)
	failed := findEvent(t, events, 2, StatusError)
	assert.Equal(t, "access denied", failed.Reason)
}

func TestRunSkipsUnavailableDuplicatesAndExistingFiles(t *testing.T) {
	events := collect(Run(Config{
		Client: fakeClient{results: map[string]fakeResult{
			"1": {filename: "first.mp3", err: ya.ErrTrackAlreadyExists},
		}},
		Tracks: []model.Track{
			{ID: "1", Title: "First", Available: true},
			{ID: "1", Title: "First", Available: true},
			{ID: "3", Title: "Hidden", Available: false},
		},
		Concurrency: 1,
	}))

	require.Len(t, events, 4)
	assert.Equal(t, StatusDownloading, findEvent(t, events, 1, StatusDownloading).Status)
	assert.Equal(t, string(SkipDuplicate), findEvent(t, events, 2, StatusSkipped).Reason)
	assert.Equal(t, string(SkipUnavailable), findEvent(t, events, 3, StatusSkipped).Reason)
	assert.Equal(t, string(SkipAlreadyExists), findEvent(t, events, 1, StatusSkipped).Reason)
}

type recordedDownload struct {
	id      string
	options ya.DownloadOptions
}

type recordingClient struct {
	mu        sync.Mutex
	downloads []recordedDownload
}

func (c *recordingClient) DownloadTrackWithOptions(track model.Track, _ string, options ya.DownloadOptions) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.downloads = append(c.downloads, recordedDownload{id: track.ID.String(), options: options})
	return track.ID.String() + ".mp3", nil
}

func (c *recordingClient) downloadsByID() map[string]recordedDownload {
	c.mu.Lock()
	defer c.mu.Unlock()

	result := make(map[string]recordedDownload, len(c.downloads))
	for _, download := range c.downloads {
		result[download.id] = download
	}
	return result
}

func (c *recordingClient) allDownloads() []recordedDownload {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]recordedDownload(nil), c.downloads...)
}

func (c *recordingClient) downloadCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.downloads)
}

func TestRunDeduplicatesOnlyIDsAndSuffixesFilenameCollisions(t *testing.T) {
	client := &recordingClient{}
	events := collect(Run(Config{
		Client: client,
		Tracks: []model.Track{
			{ID: "1", Title: "Café/Σ", Artists: []model.Artist{{Name: "Artist"}}, Available: true},
			{ID: "2", Title: "CAFE\u0301:ς", Artists: []model.Artist{{Name: "Artist"}}, Available: true},
			{ID: "1", Title: "Café/Σ", Artists: []model.Artist{{Name: "Artist"}}, Available: true},
			{ID: "3", Title: "Artist - Cafe\u0301_σ [1]", Available: true},
			{ID: "4", Available: true},
			{Title: "Missing ID One", Available: true},
			{Title: "Missing ID Two", Available: true},
		},
		Concurrency: 1,
	}))

	downloads := client.downloadsByID()
	allDownloads := client.allDownloads()
	require.Len(t, events, 13)
	assert.Equal(t, 6, client.downloadCount())
	require.Len(t, downloads, 5)
	assert.Equal(t, "[1-2]", downloads["1"].options.FilenameSuffix)
	assert.Equal(t, "[2]", downloads["2"].options.FilenameSuffix)
	assert.Empty(t, downloads["3"].options.FilenameSuffix)
	assert.Empty(t, downloads["4"].options.FilenameSuffix)

	var emptyIDDownloads []recordedDownload
	for _, download := range allDownloads {
		if download.id == "" {
			emptyIDDownloads = append(emptyIDDownloads, download)
		}
	}
	require.Len(t, emptyIDDownloads, 2)
	assert.Empty(t, emptyIDDownloads[0].options.FilenameSuffix)
	assert.Empty(t, emptyIDDownloads[1].options.FilenameSuffix)
	assert.Equal(t, SkipDuplicate, findEvent(t, events, 3, StatusSkipped).Reason)
}

type blockingClient struct {
	started chan string
	release chan struct{}
	mu      sync.Mutex
	called  []string
}

func (c *blockingClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	c.mu.Lock()
	c.called = append(c.called, track.ID.String())
	c.mu.Unlock()
	c.started <- track.ID.String()
	<-c.release
	return track.ID.String() + ".mp3", nil
}

func (c *blockingClient) calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.called...)
}

func TestRunStopsSchedulingTracksWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &blockingClient{
		started: make(chan string, 1),
		release: make(chan struct{}),
	}

	events := Run(Config{
		Client: client,
		Tracks: []model.Track{
			{ID: "1", Title: "First", Available: true},
			{ID: "2", Title: "Second", Available: true},
		},
		Concurrency: 1,
		Context:     ctx,
	})

	first := <-events
	assert.Equal(t, Event{Index: 1, Track: model.Track{ID: "1", Title: "First", Available: true}, Status: StatusDownloading}, first)
	assert.Equal(t, "1", <-client.started)

	cancel()
	close(client.release)

	remaining := collect(events)
	assert.Len(t, remaining, 1)
	assert.Equal(t, StatusDone, remaining[0].Status)
	assert.Equal(t, 1, remaining[0].Index)
	assert.Equal(t, []string{"1"}, client.calls())
}

func TestRunRecoversWorkerPanicAndContinues(t *testing.T) {
	events := collect(Run(Config{
		Client: fakeClient{
			panicOn: "1",
			results: map[string]fakeResult{"2": {filename: "second.mp3"}},
		},
		Tracks: []model.Track{
			{ID: "1", Title: "First", Available: true},
			{ID: "2", Title: "Second", Available: true},
		},
		Concurrency: 1,
	}))

	require.Len(t, events, 4)
	findEvent(t, events, 2, StatusDone)
	panicEvent := findEvent(t, events, 1, StatusError)
	assert.True(t, strings.HasPrefix(panicEvent.Reason, "panic: "))
}

func collect(events <-chan Event) []Event {
	var result []Event
	for event := range events {
		result = append(result, event)
	}
	return result
}

func findEvent(t *testing.T, events []Event, index int, status Status) Event {
	t.Helper()
	for _, event := range events {
		if event.Index == index && event.Status == status {
			return event
		}
	}
	t.Fatalf("event with index %d and status %q not found in %#v", index, status, events)
	return Event{}
}

func TestRunCancelWhileWaitingToReportStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		client := &recordingClient{}
		events := Run(Config{Client: client, Context: ctx, Tracks: []model.Track{{ID: "1", Available: true}}})
		synctest.Wait()
		cancel()
		assert.Empty(t, collect(events))
		assert.Zero(t, client.downloadCount())
	})
}

func TestRunCancelAfterReportingStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		client := &recordingClient{}
		track := model.Track{ID: "1", Available: true}
		events := Run(Config{Client: client, Context: ctx, Tracks: []model.Track{track}})
		synctest.Wait()
		start := <-events
		cancel()
		assert.Equal(t, Event{Index: 1, Track: track, Status: StatusDownloading}, start)
		assert.Equal(t, []Event{{Index: 1, Track: track, Status: StatusDone}}, collect(events))
		assert.Equal(t, 1, client.downloadCount())
	})
}
