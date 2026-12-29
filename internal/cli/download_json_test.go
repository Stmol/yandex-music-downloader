package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"ya-music/ya"
	"ya-music/ya/model"

	"github.com/stretchr/testify/require"
)

func jsonOptions(t *testing.T, path string) downloadOptions {
	t.Helper()
	var stderr bytes.Buffer
	parsed := parseDownloadOptions([]string{"--json", "--token", "TOKEN", "--download-dir", t.TempDir(),
		"--concurrency", "1", "--link", "music.yandex.ru/" + path + "?sign=SECRET"}, &stderr)
	require.True(t, parsed.proceed, stderr.String())
	return parsed.options
}

func jsonLines(t *testing.T, output string) []map[string]any {
	t.Helper()
	require.True(t, strings.HasSuffix(output, "\n"), "missing newline in %q", output)
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		events = append(events, event)
	}
	return events
}

type jsonArtistClient struct{ multiLinkClient }

func (*jsonArtistClient) ArtistDirectAlbums(string) ([]model.Album, error) {
	return []model.Album{{ID: "1"}, {ID: "2", Title: "Authorization: OAuth SECRET"}}, nil
}

func (*jsonArtistClient) AlbumWithTracks(id string) (*model.Album, error) {
	if id == "2" {
		return nil, errors.New("private provider error")
	}
	return &model.Album{Volumes: [][]model.Track{{
		{ID: "https://example.invalid/?sign=SECRET"},
		{ID: "song-2", Available: true, Title: "SECRET\x1b[2J"},
		{ID: "TOKEN", Available: true},
		{ID: "4", Available: true},
		{ID: "song-2", Available: true},
	}}}, nil
}

func (*jsonArtistClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	switch track.ID {
	case "song-2":
		return "", nil
	case "TOKEN":
		return "", ya.ErrTrackAlreadyExists
	default:
		return "", errors.New("Authorization: OAuth TOKEN https://example.invalid/?sign=SECRET")
	}
}

func TestDownloadJSONEvents(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDownloadWithClient(jsonOptions(t, "artist/1"), &jsonArtistClient{}, nil, interruptSignals{}, &stdout, &stderr)
	require.Equal(t, 0, code)
	require.Equal(t, "Warning: an album could not be loaded and was skipped\n", stderr.String())
	events := jsonLines(t, stdout.String())
	require.Len(t, events, 10)
	require.Equal(t, map[string]any{"event": "source", "source_index": 1.0, "tracks": 5.0}, events[0])
	track := func(index float64, id, status, reason string) map[string]any {
		event := map[string]any{"event": "track", "source_index": 1.0, "index": index, "id": id, "status": status}
		if reason != "" {
			event["reason"] = reason
		}
		return event
	}
	require.ElementsMatch(t, []map[string]any{
		track(1, "", "skipped", "unavailable"),
		track(2, "song-2", "downloading", ""), track(2, "song-2", "done", ""),
		track(3, "", "downloading", ""), track(3, "", "skipped", "exists"),
		track(4, "4", "downloading", ""), track(4, "4", "error", ""),
		track(5, "song-2", "skipped", "duplicate"),
	}, events[1:9])
	require.Equal(t, map[string]any{"event": "done", "downloaded": 1.0, "skipped": 3.0, "failed": 1.0,
		"albums_not_loaded": 1.0, "interrupted": false}, events[9])
}

func TestDownloadJSONFlagValues(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"download", "--token", "TOKEN", "--json=https://example.invalid/?sign=SECRET", "--json=false"}, &stdout, &stderr)
	require.Equal(t, 2, code)
	require.Empty(t, stdout.String())
	require.Equal(t, "--json requires a boolean value\n", stderr.String())

	stderr.Reset()
	parsed := parseDownloadOptions([]string{"--json", "--json=false", "--token", "TOKEN", "--link", "music.yandex.ru/album/3"}, &stderr)
	require.True(t, parsed.proceed, stderr.String())
	require.False(t, parsed.options.json)
}

func TestDownloadJSONFlushesPendingInterruptBeforeSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		options := jsonOptions(t, "album/3")
		signals := make(chan os.Signal)
		release := make(chan struct{})
		interrupts := routeInterruptSignalsWithBeforeRoute(signals, func() {}, func() { <-release })
		defer interrupts.stop()
		signals <- os.Interrupt

		var stdout, stderr bytes.Buffer
		client := &multiLinkClient{}
		done := make(chan int, 1)
		go func() { done <- runDownloadWithClient(options, client, nil, interrupts, &stdout, &stderr) }()
		synctest.Wait()
		close(release)
		require.Equal(t, 130, <-done)
		require.Empty(t, stdout.String())
		require.Equal(t, "Interrupted: preflight cancelled\n", stderr.String())
		require.Empty(t, client.downloads)
	})
}

func TestDownloadJSONBeforeBatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	require.Equal(t, 2, Run([]string{"download", "--json", "--token", "TOKEN"}, &stdout, &stderr))
	require.Empty(t, stdout.String())
	require.Equal(t, "--link or --file is required\n", stderr.String())
	stderr.Reset()
	client := &multiLinkClient{interrupt: make(chan struct{})}
	signals := interruptSignals{first: client.interrupt}
	require.Equal(t, 1, runDownloadWithClient(jsonOptions(t, "album/5"), client, nil, signals, &stdout, &stderr))
	require.Empty(t, stdout.String())
	require.Equal(t, "failed to resolve source: request failed\n", stderr.String())
	stderr.Reset()
	require.Equal(t, 130, runDownloadWithClient(jsonOptions(t, "album/4"), client, nil, signals, &stdout, &stderr))
	require.Empty(t, stdout.String())
	require.Equal(t, "Interrupted: preflight cancelled\n", stderr.String())
	require.Empty(t, client.downloads)
}

type jsonInterruptClient struct {
	multiLinkClient
	release chan struct{}
}

func (c *jsonInterruptClient) Cancel() { close(c.release) }

func (c *jsonInterruptClient) DownloadTrackWithOptions(model.Track, string, ya.DownloadOptions) (string, error) {
	<-c.release
	return "", errors.New("cancelled TOKEN")
}

func TestDownloadJSONStreamsBeforeForcedInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		first, force := make(chan struct{}), make(chan struct{})
		signals := interruptSignals{first: first, force: force}
		client := &jsonInterruptClient{release: make(chan struct{})}
		options := jsonOptions(t, "album/3")
		done := make(chan int, 1)
		go func() { done <- runDownloadWithClient(options, client, nil, signals, &stdout, &stderr) }()
		synctest.Wait()
		start := jsonLines(t, stdout.String())
		require.Len(t, start, 2)
		require.Equal(t, "source", start[0]["event"])
		require.Equal(t, "downloading", start[1]["status"])
		close(first)
		synctest.Wait()
		require.Empty(t, done)
		close(force)
		require.Equal(t, 130, <-done)
		require.Equal(t, "Interrupted: remaining tracks stayed queued\n", stderr.String())
		events := jsonLines(t, stdout.String())
		require.Len(t, events, 4)
		require.Equal(t, map[string]any{"event": "track", "source_index": 1.0, "index": 1.0, "id": "10", "status": "error"}, events[2])
		require.Equal(t, map[string]any{"event": "done", "downloaded": 0.0, "skipped": 0.0, "failed": 1.0,
			"albums_not_loaded": 0.0, "interrupted": true}, events[3])
	})
}
