package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	"github.com/stretchr/testify/require"
)

func jsonOptions(t *testing.T, path string) downloadOptions {
	t.Helper()
	return jsonInput(t, "--link", "music.yandex.ru/"+path+"?sign=SECRET")
}

func jsonInput(t *testing.T, args ...string) downloadOptions {
	t.Helper()
	var stderr bytes.Buffer
	base := []string{"--json", "--token", "TOKEN", "--download-dir", t.TempDir(), "--concurrency", "1"}
	parsed := parseDownloadOptions(append(base, args...), &stderr)
	require.True(t, parsed.proceed, stderr.String())
	return parsed.options
}

type reverseJSONClient struct{ multiLinkClient }

func (*reverseJSONClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	// The synctest clock advances only after all workers are blocked.
	switch track.ID {
	case "10":
		time.Sleep(3 * time.Second)
	case "20":
		time.Sleep(2 * time.Second)
	case "30":
		time.Sleep(time.Second)
	}
	return "", nil
}

func TestDownloadJSONMultipleSources(t *testing.T) {
	const a, b, artist = "music.yandex.ru/album/3", "music.yandex.ru/album/4", "music.yandex.ru/artist/1"
	for _, tt := range []struct {
		name    string
		args    []string
		warning string
	}{
		{"flags", []string{"--link", a, "--link", b, "--link", artist, "--link", a}, "Source 3"},
		{"file", []string{"--file", writeInputFile(t, "links.txt", strings.Join([]string{a, "", b, artist, a}, "\n"))}, "--file line 4"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			options := jsonInput(t, tt.args...)
			options.settings.Concurrency = 3
			var stdout, stderr bytes.Buffer
			synctest.Test(t, func(t *testing.T) {
				code := runDownloadWithClient(options, &reverseJSONClient{}, nil, interruptSignals{}, &stdout, &stderr)
				require.Equal(t, 0, code)
			})
			require.Equal(t, tt.warning+": Warning: an album could not be loaded and was skipped\n", stderr.String())
			events := jsonLines(t, stdout.String())
			require.Len(t, events, 15)
			for i, count := range []float64{2, 2, 1, 2} {
				require.Equal(t, map[string]any{"event": "source", "source_index": float64(i + 1), "tracks": count}, events[i])
			}
			track := func(source, index float64, id, status string) map[string]any {
				event := map[string]any{"event": "track", "source_index": source, "index": index, "id": id, "status": status}
				if status == "skipped" {
					event["reason"] = "duplicate"
				}
				return event
			}
			require.ElementsMatch(t, []map[string]any{
				track(1, 1, "10", "downloading"), track(1, 2, "20", "downloading"),
				track(2, 3, "20", "skipped"), track(2, 4, "30", "downloading"),
				track(3, 5, "10", "skipped"), track(4, 6, "10", "skipped"), track(4, 7, "20", "skipped"),
			}, events[4:11])
			require.Equal(t, []map[string]any{
				track(2, 4, "30", "done"), track(1, 2, "20", "done"), track(1, 1, "10", "done"),
				{"event": "done", "downloaded": 3.0, "skipped": 4.0, "failed": 0.0, "albums_not_loaded": 1.0, "interrupted": false},
			}, events[11:])
		})
	}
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
	options := jsonInput(t, "--link", "music.yandex.ru/album/3", "--link", "music.yandex.ru/album/5?sign=SECRET")
	require.Equal(t, 1, runDownloadWithClient(options, client, nil, signals, &stdout, &stderr))
	require.Empty(t, stdout.String())
	require.Equal(t, "failed to resolve source 2: request failed\n", stderr.String())
	stderr.Reset()
	options = jsonInput(t, "--link", "music.yandex.ru/album/3", "--link", "music.yandex.ru/album/4")
	require.Equal(t, 130, runDownloadWithClient(options, client, nil, signals, &stdout, &stderr))
	require.Empty(t, stdout.String())
	require.Equal(t, "Interrupted: preflight cancelled (source 2)\n", stderr.String())
	require.Empty(t, client.downloads)
}

type interruptSourceWriter struct {
	bytes.Buffer
	pending bool
}

func (w *interruptSourceWriter) Write(p []byte) (int, error) {
	if w.Len() == 0 {
		w.pending = true
	}
	return w.Buffer.Write(p)
}

func TestDownloadJSONInterruptDuringSources(t *testing.T) {
	var stdout interruptSourceWriter
	var stderr bytes.Buffer
	first := make(chan struct{})
	// Deliver the signal queued by the first write only when flushed.
	signals := interruptSignals{first: first, flush: func() {
		if stdout.pending {
			close(first)
			stdout.pending = false
		}
	}}
	client := &multiLinkClient{}
	options := jsonInput(t, "--link", "music.yandex.ru/album/3", "--link", "music.yandex.ru/album/4")
	code := runDownloadWithClient(options, client, nil, signals, &stdout, &stderr)
	require.Equal(t, 130, code)
	require.Empty(t, client.downloads)
	require.Equal(t, "Interrupted: remaining tracks stayed queued\n", stderr.String())
	require.Equal(t, []map[string]any{
		{"event": "source", "source_index": 1.0, "tracks": 2.0},
		{"event": "source", "source_index": 2.0, "tracks": 2.0},
		{"event": "done", "downloaded": 0.0, "skipped": 0.0, "failed": 0.0, "albums_not_loaded": 0.0, "interrupted": true},
	}, jsonLines(t, stdout.String()))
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
		options := jsonInput(t, "--link", "music.yandex.ru/album/3", "--link", "music.yandex.ru/album/4")
		done := make(chan int, 1)
		go func() { done <- runDownloadWithClient(options, client, nil, signals, &stdout, &stderr) }()
		synctest.Wait()
		start := jsonLines(t, stdout.String())
		require.Len(t, start, 3)
		require.Equal(t, "source", start[0]["event"])
		require.Equal(t, "source", start[1]["event"])
		require.Equal(t, "downloading", start[2]["status"])
		close(first)
		synctest.Wait()
		require.Empty(t, done)
		close(force)
		require.Equal(t, 130, <-done)
		require.Equal(t, "Interrupted: remaining tracks stayed queued\n", stderr.String())
		events := jsonLines(t, stdout.String())
		require.Len(t, events, 5)
		require.Equal(t, map[string]any{"event": "track", "source_index": 1.0, "index": 1.0, "id": "10", "status": "error"}, events[3])
		require.Equal(t, map[string]any{"event": "done", "downloaded": 0.0, "skipped": 0.0, "failed": 1.0,
			"albums_not_loaded": 0.0, "interrupted": true}, events[4])
	})
}

type destinationClient struct{ *ya.Client }

func (c *destinationClient) AccountStatus() (*model.Account, error) {
	return &model.Account{Uid: 1}, nil
}

func (c *destinationClient) TrackInfo(string) (*model.Track, error) {
	return &model.Track{ID: "1", Title: "Song", Available: true}, nil
}

type unexpectedDownload struct{ t *testing.T }

func (s unexpectedDownload) RoundTrip(*http.Request) (*http.Response, error) {
	s.t.Error("destination conflict should prevent audio requests")
	return nil, errors.New("unexpected request")
}

func TestDownloadJSONDirectoryAtDestination(t *testing.T) {
	options := jsonOptions(t, "album/1/track/1")
	path := filepath.Join(options.settings.DownloadDir, "Song.mp3")
	require.NoError(t, os.Mkdir(path, 0700))
	httpClient := utils.NewHttpClient()
	httpClient.SetTransport(unexpectedDownload{t})
	client := &destinationClient{Client: ya.NewClient(httpClient)}
	var stdout, stderr bytes.Buffer
	code := runDownloadWithClient(options, client, nil, interruptSignals{}, &stdout, &stderr)
	require.Equal(t, 0, code)
	require.Empty(t, stderr.String())
	events := jsonLines(t, stdout.String())
	require.Len(t, events, 4)
	require.Equal(t, "error", events[2]["status"])
	require.Equal(t, 1.0, events[3]["failed"])
	require.Equal(t, 0.0, events[3]["skipped"])
	require.DirExists(t, path)
}
