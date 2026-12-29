package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
	"ya-music/internal/batch"
	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"
)

func TestRunDownloadRejectsInvalidProxyWithoutNetwork(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDownload([]string{
		"--token", "abc123",
		"--link", "https://music.yandex.ru/album/123",
		"--proxy", "ftp://127.0.0.1:21",
	}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("exit code = %d, want 2: invalid proxy must fail closed", code)
	}
	if !strings.Contains(stderr.String(), "invalid --proxy value") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestHandleOutputDirErrorKeepsFileExitCode(t *testing.T) {
	err := fmt.Errorf("%w: %s", utils.ErrOutputPathNotDirectory, "/tmp/output-file")

	for _, label := range []string{"--output", "YAMDL_DOWNLOAD_DIR", "download_dir in ./yamdl.yaml"} {
		var stderr bytes.Buffer
		if got := handleOutputDirError(&stderr, err, label); got != 2 {
			t.Fatalf("%s: exit code = %d, want 2", label, got)
		}
		if got, want := stderr.String(), label+" must be a directory\n"; got != want {
			t.Fatalf("stderr = %q, want %q", got, want)
		}
	}
}

func TestFormatBatchEventAndSummary(t *testing.T) {
	track := model.Track{
		Title:   "Track",
		Artists: []model.Artist{{Name: "Artist"}},
	}
	event := batch.Event{Index: 2, Track: track, Status: batch.StatusDone}
	tests := []struct {
		event batch.Event
		want  string
	}{
		{event: event, want: "[done] Artist — Track"},
		{event: batch.Event{Track: track, Status: batch.StatusDownloading}, want: "[downloading] Artist — Track"},
		{event: batch.Event{Track: track, Status: batch.StatusSkipped, Reason: "already exists"}, want: "[already exists] Artist — Track"},
		{event: batch.Event{Track: track, Status: batch.StatusSkipped, Reason: "unavailable"}, want: "[unavailable] Artist — Track"},
		{event: batch.Event{Track: track, Status: batch.StatusSkipped, Reason: "duplicate"}, want: "[duplicate] Artist — Track"},
		{event: batch.Event{Track: track, Status: batch.StatusError, Reason: "access denied"}, want: "[error] Artist — Track"},
	}
	for _, tt := range tests {
		if got := formatBatchEvent(tt.event); got != tt.want {
			t.Fatalf("formatBatchEvent() = %q, want %q", got, tt.want)
		}
	}

	summary := batchSummary{}
	summary.add(event)
	summary.add(batch.Event{Status: batch.StatusSkipped})
	summary.add(batch.Event{Status: batch.StatusError})
	if summary != (batchSummary{downloaded: 1, skipped: 1, failed: 1}) {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestConsumeDownloadEventsWritesEventsAsTheyArrive(t *testing.T) {
	tracks := []model.Track{
		{Title: "First", Artists: []model.Artist{{Name: "One"}}},
		{Title: "Second", Artists: []model.Artist{{Name: "Two"}}},
	}
	events := make(chan batch.Event, 3)
	events <- batch.Event{Index: 2, Track: tracks[1], Status: batch.StatusDownloading}
	events <- batch.Event{Index: 2, Track: tracks[1], Status: batch.StatusDone}
	events <- batch.Event{Index: 1, Track: tracks[0], Status: batch.StatusDone}
	close(events)

	var stdout bytes.Buffer
	summary, interrupted := consumeDownloadEventsWithFlush(&downloadOutput{human: &stdout}, events, nil, nil, nil, nil, nil)

	if interrupted {
		t.Fatal("expected interrupted = false")
	}
	if summary != (batchSummary{downloaded: 2}) {
		t.Fatalf("unexpected summary: %#v", summary)
	}
	if got, want := stdout.String(), strings.Join([]string{
		"[downloading] Two — Second",
		"[done] Two — Second",
		"[done] One — First",
	}, "\n")+"\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if strings.Contains(stdout.String(), "\x1b") {
		t.Fatalf("output contains ANSI escape sequence: %q", stdout.String())
	}
}

func TestConsumeDownloadEventsDrainsAllEventsWithoutInterrupt(t *testing.T) {
	tracks := []model.Track{
		{Title: "First", Artists: []model.Artist{{Name: "One"}}},
		{Title: "Second", Artists: []model.Artist{{Name: "Two"}}},
		{Title: "Third", Artists: []model.Artist{{Name: "Three"}}},
	}
	events := make(chan batch.Event, 3)
	events <- batch.Event{Index: 1, Track: tracks[0], Status: batch.StatusDone}
	events <- batch.Event{Index: 2, Track: tracks[1], Status: batch.StatusSkipped, Reason: "duplicate"}
	events <- batch.Event{Index: 3, Track: tracks[2], Status: batch.StatusError, Reason: "access denied"}
	close(events)

	var stdout bytes.Buffer
	cancelCalled := false
	summary, interrupted := consumeDownloadEventsWithFlush(&downloadOutput{human: &stdout}, events, make(chan struct{}), nil, func() {
		cancelCalled = true
	}, nil, nil)

	if interrupted {
		t.Fatal("expected interrupted = false")
	}
	if cancelCalled {
		t.Fatal("cancel should not be called without interrupt")
	}
	if summary != (batchSummary{downloaded: 1, skipped: 1, failed: 1}) {
		t.Fatalf("unexpected summary: %#v", summary)
	}
	if strings.Count(stdout.String(), "\n") != 3 {
		t.Fatalf("expected 3 event lines, got:\n%s", stdout.String())
	}
}

func TestConsumeDownloadEventsCallsCancelAndDrainsOnInterrupt(t *testing.T) {
	tracks := []model.Track{
		{Title: "First", Artists: []model.Artist{{Name: "One"}}},
		{Title: "Second", Artists: []model.Artist{{Name: "Two"}}},
	}
	events := make(chan batch.Event)
	interrupt := make(chan struct{})

	go func() {
		events <- batch.Event{Index: 1, Track: tracks[0], Status: batch.StatusDownloading}
		close(interrupt)
		events <- batch.Event{Index: 1, Track: tracks[0], Status: batch.StatusDone}
		close(events)
	}()

	var stdout bytes.Buffer
	cancelCalled := false
	summary, interrupted := consumeDownloadEventsWithFlush(&downloadOutput{human: &stdout}, events, interrupt, nil, func() {
		cancelCalled = true
	}, nil, nil)

	if !interrupted {
		t.Fatal("expected interrupted = true")
	}
	if !cancelCalled {
		t.Fatal("cancel should be called on interrupt")
	}
	if summary != (batchSummary{downloaded: 1}) {
		t.Fatalf("unexpected summary: %#v", summary)
	}
	if got, want := stdout.String(), strings.Join([]string{
		"[downloading] One — First",
		"[done] One — First",
		"Interrupted: remaining tracks stayed queued",
	}, "\n")+"\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestDownloadPreflightInterruptCancelsWaitsAndPrintsOnlyCancellation(t *testing.T) {
	tests := []struct {
		name    string
		link    string
		blockOn string
	}{
		{"account status", "https://music.yandex.ru/album/1", "AccountStatus"},
		{"source resolution", "https://music.yandex.com/album/1/track/2", "TrackInfo"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &preflightClientStub{
				blockOn:   tt.blockOn,
				started:   make(chan struct{}),
				cancelled: make(chan struct{}),
				returned:  make(chan struct{}),
			}
			firstInterrupt := make(chan struct{})
			results := startDownloadPreflight(client, downloadOptions{links: []downloadLink{{url: tt.link}}}, firstInterrupt)
			if got := cap(results); got != 1 {
				t.Fatalf("preflight result channel capacity = %d, want 1", got)
			}
			waitForSignalStage(t, client.started, tt.blockOn+" start")

			close(firstInterrupt)
			var stdout bytes.Buffer
			_, interrupted := awaitDownloadPreflight(&stdout, results, firstInterrupt, func() {
				close(client.cancelled)
			})

			if !interrupted {
				t.Fatal("expected interrupted preflight")
			}
			waitForSignalStage(t, client.returned, tt.blockOn+" return")
			if got, want := stdout.String(), "Interrupted: preflight cancelled\n"; got != want {
				t.Fatalf("stdout = %q, want %q", got, want)
			}
		})
	}
}

func TestConsumeDownloadEventsGracefulInterruptDrainsStartedDownload(t *testing.T) {
	track := model.Track{Title: "Track", Artists: []model.Artist{{Name: "Artist"}}}
	events := make(chan batch.Event, 2)
	firstInterrupt := make(chan struct{})
	forceInterrupt := make(chan struct{})
	stopSchedulingCalled := make(chan struct{}, 1)
	forceCancelCalled := make(chan struct{}, 1)
	resultCh := make(chan consumeResult, 1)
	var stdout bytes.Buffer

	go func() {
		summary, interrupted := consumeDownloadEventsWithFlush(
			&downloadOutput{human: &stdout},
			events,
			firstInterrupt,
			forceInterrupt,
			func() { stopSchedulingCalled <- struct{}{} },
			func() { forceCancelCalled <- struct{}{} },
			nil,
		)
		resultCh <- consumeResult{summary: summary, interrupted: interrupted}
	}()

	events <- batch.Event{Index: 1, Track: track, Status: batch.StatusDownloading}
	close(firstInterrupt)
	waitForSignalStage(t, stopSchedulingCalled, "stop scheduling callback")
	assertSignalStagePending(t, forceCancelCalled, "force cancel callback")
	events <- batch.Event{Index: 1, Track: track, Status: batch.StatusDone}
	close(events)

	result := waitForConsumeResult(t, resultCh)
	if !result.interrupted {
		t.Fatal("expected interrupted batch")
	}
	if result.summary != (batchSummary{downloaded: 1}) {
		t.Fatalf("summary = %#v, want one downloaded", result.summary)
	}
	if got, want := stdout.String(), strings.Join([]string{
		"[downloading] Artist — Track",
		"[done] Artist — Track",
		"Interrupted: remaining tracks stayed queued",
	}, "\n")+"\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestConsumeDownloadEventsForceInterruptCancelsOnlyInFlightRequests(t *testing.T) {
	events := make(chan batch.Event, 1)
	firstInterrupt := make(chan struct{})
	forceInterrupt := make(chan struct{})
	stopSchedulingCalled := make(chan struct{}, 1)
	forceCancelCalled := make(chan struct{}, 1)
	resultCh := make(chan consumeResult, 1)

	go func() {
		summary, interrupted := consumeDownloadEventsWithFlush(
			&downloadOutput{human: &bytes.Buffer{}},
			events,
			firstInterrupt,
			forceInterrupt,
			func() { stopSchedulingCalled <- struct{}{} },
			func() { forceCancelCalled <- struct{}{} },
			nil,
		)
		resultCh <- consumeResult{summary: summary, interrupted: interrupted}
	}()

	close(firstInterrupt)
	waitForSignalStage(t, stopSchedulingCalled, "stop scheduling callback")
	assertSignalStagePending(t, forceCancelCalled, "force cancel callback")

	close(forceInterrupt)
	waitForSignalStage(t, forceCancelCalled, "force cancel callback")
	assertSignalStagePending(t, stopSchedulingCalled, "second stop scheduling callback")

	events <- batch.Event{Status: batch.StatusError, Reason: context.Canceled.Error()}
	close(events)
	result := waitForConsumeResult(t, resultCh)
	if !result.interrupted || result.summary != (batchSummary{failed: 1}) {
		t.Fatalf("result = %#v", result)
	}
}

func TestConsumeDownloadEventsFlushesReceivedRouterSignalsBeforeReturning(t *testing.T) {
	signalCh := make(chan os.Signal, 2)
	firstSignalReceived := make(chan struct{})
	releaseRouter := make(chan struct{})
	var releaseOnce sync.Once
	var routed atomic.Int32
	interrupts := routeInterruptSignalsWithBeforeRoute(signalCh, func() {}, func() {
		if routed.Add(1) == 1 {
			close(firstSignalReceived)
			<-releaseRouter
		}
	})
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(releaseRouter) })
		interrupts.stop()
	})

	signalCh <- syscall.SIGINT
	signalCh <- syscall.SIGTERM
	waitForSignalStage(t, firstSignalReceived, "router receive")

	events := make(chan batch.Event)
	close(events)
	flushStarted := make(chan struct{})
	resultCh := make(chan consumeResult, 1)
	var calls []string

	go func() {
		summary, interrupted := consumeDownloadEventsWithFlush(
			&downloadOutput{human: &bytes.Buffer{}},
			events,
			interrupts.first,
			interrupts.force,
			func() { calls = append(calls, "stop scheduling") },
			func() { calls = append(calls, "cancel in-flight") },
			func() {
				close(flushStarted)
				interrupts.flush()
			},
		)
		resultCh <- consumeResult{summary: summary, interrupted: interrupted}
	}()

	waitForSignalStage(t, flushStarted, "consumer flush")
	assertConsumeResultPending(t, resultCh)
	releaseOnce.Do(func() { close(releaseRouter) })
	result := waitForConsumeResult(t, resultCh)

	if !result.interrupted {
		t.Fatal("expected interrupted batch")
	}
	if got, want := strings.Join(calls, ", "), "stop scheduling, cancel in-flight"; got != want {
		t.Fatalf("callback order = %q, want %q", got, want)
	}
}

func TestConsumeDownloadEventsPreservesSummaryWhileDrainingAfterInterrupt(t *testing.T) {
	events := make(chan batch.Event, 4)
	events <- batch.Event{Status: batch.StatusDone}
	firstInterrupt := make(chan struct{})
	close(firstInterrupt)
	events <- batch.Event{Status: batch.StatusSkipped, Reason: batch.SkipDuplicate}
	events <- batch.Event{Status: batch.StatusError, Reason: "cancelled"}
	close(events)

	var stdout bytes.Buffer
	summary, interrupted := consumeDownloadEventsWithFlush(
		&downloadOutput{human: &stdout},
		events,
		firstInterrupt,
		nil,
		func() {},
		nil,
		nil,
	)

	if !interrupted {
		t.Fatal("expected interrupted batch")
	}
	if want := (batchSummary{downloaded: 1, skipped: 1, failed: 1}); summary != want {
		t.Fatalf("summary = %#v, want %#v", summary, want)
	}
}

type consumeResult struct {
	summary     batchSummary
	interrupted bool
}

// preflightClientStub is a downloadPreflightClient for preflight tests: calls
// to methods the stub does not expect panic with the method name, and blockOn
// names the one method that must hang until the test cancels it.
type preflightClientStub struct {
	blockOn   string
	started   chan struct{}
	cancelled chan struct{}
	returned  chan struct{}
}

// block reports the call as started, waits for the test's cancellation, and
// then reports the call as returned.
func (c *preflightClientStub) block() error {
	close(c.started)
	<-c.cancelled
	close(c.returned)
	return errors.New("request cancelled")
}

func (c *preflightClientStub) AccountStatus() (*model.Account, error) {
	if c.blockOn == "AccountStatus" {
		return nil, c.block()
	}
	return &model.Account{Uid: 1}, nil
}

func (c *preflightClientStub) TrackInfo(string) (*model.Track, error) {
	if c.blockOn == "TrackInfo" {
		return nil, c.block()
	}
	panic("TrackInfo must not be called")
}

func (*preflightClientStub) AlbumWithTracks(string) (*model.Album, error) {
	panic("AlbumWithTracks must not be called")
}

func (*preflightClientStub) ArtistDirectAlbums(string) ([]model.Album, error) {
	panic("ArtistDirectAlbums must not be called")
}

func (*preflightClientStub) UsersPlaylist(string, string) (*model.Playlist, error) {
	panic("UsersPlaylist must not be called")
}

func (*preflightClientStub) PlaylistByUUID(string) (*model.Playlist, error) {
	panic("PlaylistByUUID must not be called")
}

func (*preflightClientStub) Chart(string) (*model.Playlist, error) { panic("Chart must not be called") }
func waitForConsumeResult(t *testing.T, results <-chan consumeResult) consumeResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(signalTestTimeout):
		t.Fatal("timed out waiting for event consumer")
		return consumeResult{}
	}
}

func assertConsumeResultPending(t *testing.T, results <-chan consumeResult) {
	t.Helper()
	select {
	case result := <-results:
		t.Fatalf("event consumer returned before router flush: %#v", result)
	default:
	}
}

func TestReportSkippedAlbumsEscapesTitlesIDsAndErrors(t *testing.T) {
	var stderr bytes.Buffer
	for _, album := range []source.SkippedAlbum{
		{ID: "2", Title: "SOS\x1b[2J", Err: errors.New("HTTP 503")},
		{ID: "3", Err: errors.New("HTTP 429")},
		{ID: "4\x1b[2J", Err: errors.New("album 4\x1b[2J not found")},
	} {
		reportSkippedAlbum(&stderr, album)
	}

	want := "Warning: album \"SOS\\x1b[2J\" could not be loaded and was skipped: HTTP 503\n" +
		"Warning: album #3 could not be loaded and was skipped: HTTP 429\n" +
		"Warning: album #4\\x1b[2J could not be loaded and was skipped: album 4\\x1b[2J not found\n"
	if got := stderr.String(); got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
}

// artistPreflightClient resolves an artist with two albums, one of which cannot be loaded.
type artistPreflightClient struct{ preflightClientStub }

func (*artistPreflightClient) AlbumWithTracks(id string) (*model.Album, error) {
	if id == "2" {
		return nil, &utils.HTTPStatusError{StatusCode: http.StatusNotFound}
	}
	return &model.Album{
		ID:    model.FlexibleID(id),
		Title: "Arrival",
		Volumes: [][]model.Track{
			{{ID: "10", Title: "Dancing Queen", Available: true}},
		},
	}, nil
}

func (*artistPreflightClient) ArtistDirectAlbums(string) ([]model.Album, error) {
	return []model.Album{
		{ID: "1", Title: "Arrival"},
		{ID: "2", Title: "SOS"},
	}, nil
}

type multiLinkClient struct {
	artistPreflightClient
	checks    int
	albums    []string
	interrupt chan struct{}
	mu        sync.Mutex
	downloads []string
}

func (c *multiLinkClient) AccountStatus() (*model.Account, error) {
	c.checks++
	return c.preflightClientStub.AccountStatus()
}

func (c *multiLinkClient) Cancel() {}

func (c *multiLinkClient) AlbumWithTracks(id string) (*model.Album, error) {
	if id == "1" || id == "2" {
		return c.artistPreflightClient.AlbumWithTracks(id)
	}
	c.albums = append(c.albums, id)
	a := model.Track{ID: "10", Title: "Same", Available: true}
	b := model.Track{ID: "20", Title: "Other", Available: true}
	switch id {
	case "3":
		return &model.Album{Volumes: [][]model.Track{{a, b}}}, nil
	case "4":
		if c.interrupt != nil {
			close(c.interrupt)
		}
		a.ID = "30"
		return &model.Album{Volumes: [][]model.Track{{b, a}}}, nil
	case "5":
		return nil, errors.New("GET https://example.invalid/?access_token=TOKEN")
	default:
		return &model.Album{}, nil
	}
}

func (c *multiLinkClient) DownloadTrackWithOptions(track model.Track, _ string, options ya.DownloadOptions) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.downloads = append(c.downloads, track.ID.String()+options.FilenameSuffix)
	return "", nil
}

func TestSafePreflightErrorPreservesDNSAndRedactsSecrets(t *testing.T) {
	const dns = "failed to send request: dial tcp: lookup api.music.yandex.net: no such host"
	for _, tt := range []struct {
		message string
		want    string
	}{
		{dns, dns},
		{"GET Music.Yandex.ru/album/3?sign=SECRET", "request failed"},
		{"music.yandex.kz?sign=SECRET", "request failed"},
		{"invalid token TOKEN", "request failed"},
		{"Authorization: OAuth SECRET", "request failed"},
	} {
		if got := safePreflightError(errors.New(tt.message), "TOKEN").Error(); got != tt.want {
			t.Errorf("safePreflightError(%q) = %q, want %q", tt.message, got, tt.want)
		}
	}
}

func TestDownloadMultipleLinks(t *testing.T) {
	t.Run("flags", func(t *testing.T) {
		checkMultipleLinks(t, "--link", " music.yandex.ru/album/3 ", "--link=music.yandex.ru/album/4")
	})
	t.Run("file", func(t *testing.T) {
		path := writeInputFile(t, "links.txt", "\uFEFF music.yandex.ru/album/3 \r\n\t\n\n music.yandex.ru/album/4\t")
		checkMultipleLinks(t, "--file", path)
	})
}

func checkMultipleLinks(t *testing.T, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	parsed := parseDownloadOptions(append([]string{"--token", "TOKEN", "--download-dir", t.TempDir()}, args...), &stderr)
	if !parsed.proceed {
		t.Fatal(stderr.String())
	}
	client := &multiLinkClient{}
	code := runDownloadWithClient(parsed.options, client, nil, interruptSignals{}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 || client.checks != 1 || !slices.Equal(client.albums, []string{"3", "4"}) {
		t.Fatalf("exit %d, stderr %q, checks %d, albums %v", code, stderr.String(), client.checks, client.albums)
	}
	slices.Sort(client.downloads)
	if !slices.Equal(client.downloads, []string{"10[10]", "20", "30[30]"}) {
		t.Fatalf("downloads = %v", client.downloads)
	}
	out := stdout.String()
	if strings.Count(out, "Finished:") != 1 || !strings.Contains(out, "Finished: 3 downloaded, 1 skipped, 0 failed") || !strings.Contains(out, "[duplicate]") {
		t.Fatal(out)
	}
}

func TestDownloadFileReportsPhysicalLineOnResolutionFailure(t *testing.T) {
	path := writeInputFile(t, "links.txt", "\nmusic.yandex.ru/album/3\r\n \nmusic.yandex.ru/album/5?sign=TOKEN\nmusic.yandex.ru/album/4")
	var stdout, stderr bytes.Buffer
	parsed := parseDownloadOptions([]string{"--token", "TOKEN", "--file=" + path}, &stderr)
	if !parsed.proceed {
		t.Fatal(stderr.String())
	}
	client := &multiLinkClient{}
	code := runDownloadWithClient(parsed.options, client, nil, interruptSignals{}, &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 || stderr.String() != "failed to resolve source at --file line 4: request failed\n" ||
		!slices.Equal(client.albums, []string{"3", "5"}) || len(client.downloads) != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q, albums %v, downloads %v", code, stdout.String(), stderr.String(), client.albums, client.downloads)
	}
}

func TestDownloadStopsAtSecondSource(t *testing.T) {
	for _, tt := range []struct {
		id   string
		code int
		want string
	}{
		{"4", 130, "Interrupted: preflight cancelled (source 2)"},
		{"5", 1, "failed to resolve source 2: request failed"},
		{"6", 1, "failed to resolve source 2: no tracks found"},
	} {
		t.Run(tt.id, func(t *testing.T) {
			client := &multiLinkClient{interrupt: make(chan struct{})}
			options := downloadOptions{links: []downloadLink{
				{url: "music.yandex.ru/album/3"},
				{url: "music.yandex.ru/album/" + tt.id + "?token=TOKEN"},
				{url: "music.yandex.ru/album/7"},
			}}
			var stdout, stderr bytes.Buffer
			code := runDownloadWithClient(options, client, nil, interruptSignals{first: client.interrupt}, &stdout, &stderr)
			got, other := stderr.String(), stdout.String()
			if tt.code == 130 {
				got, other = other, got
			}
			if code != tt.code || got != tt.want+"\n" || other != "" || !slices.Equal(client.albums, []string{"3", tt.id}) || len(client.downloads) != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q, albums %v, downloads %v", code, stdout.String(), stderr.String(), client.albums, client.downloads)
			}
		})
	}
}

func TestDownloadPartialDiscographyAndRepeatedAlbum(t *testing.T) {
	var stdout, stderr bytes.Buffer
	client := &multiLinkClient{}
	options := downloadOptions{links: []downloadLink{{url: "music.yandex.ru/artist/1"}, {url: "music.yandex.ru/album/3"}, {url: "music.yandex.ru/album/3"}}}
	options.settings.DownloadDir = t.TempDir()
	code := runDownloadWithClient(options, client, nil, interruptSignals{}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "Finished: 2 downloaded, 3 skipped, 0 failed\nAlbums not loaded: 1\n") ||
		stderr.String() != "Source 1: Warning: album \"SOS\" could not be loaded and was skipped: HTTP 404\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestDownloadSingleArtistKeepsOriginalOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	options := downloadOptions{links: []downloadLink{{url: "music.yandex.ru/artist/1"}}}
	options.settings.DownloadDir = t.TempDir()
	code := runDownloadWithClient(options, &multiLinkClient{}, nil, interruptSignals{}, &stdout, &stderr)
	want := "[downloading] Dancing Queen\n[done] Dancing Queen\n\n" +
		"Finished: 1 downloaded, 0 skipped, 0 failed\nAlbums not loaded: 1\nOutput: " + options.settings.DownloadDir + "\n"
	if code != 0 || stdout.String() != want ||
		stderr.String() != "Warning: album \"SOS\" could not be loaded and was skipped: HTTP 404\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

type gatedDownloadClient struct {
	multiLinkClient
	started chan string
	release chan struct{}
}

func (c *gatedDownloadClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	c.started <- track.ID.String()
	<-c.release
	return "", nil
}

func TestDownloadConcurrency(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				parsed := parseDownloadOptions([]string{
					"--token", "TOKEN", "--download-dir", t.TempDir(),
					"--link", "music.yandex.ru/album/3", "--link", "music.yandex.ru/album/4",
					"--concurrency", strconv.Itoa(limit),
				}, &stderr)
				if !parsed.proceed {
					t.Fatal(stderr.String())
				}
				client := &gatedDownloadClient{started: make(chan string, 4), release: make(chan struct{})}
				done := make(chan int, 1)
				go func() {
					done <- runDownloadWithClient(parsed.options, client, nil, interruptSignals{}, &stdout, &stderr)
				}()
				// Each release lets one download finish. The two albums share one track.
				for released := 0; released < 3; released++ {
					synctest.Wait()
					if active, want := len(client.started)-released, min(3-released, limit); active != want {
						t.Errorf("active downloads = %d, want %d", active, want)
						break
					}
					client.release <- struct{}{}
				}
				close(client.release)
				if code := <-done; code != 0 || len(client.started) != 3 {
					t.Fatalf("exit %d, starts %d, stderr %q", code, len(client.started), stderr.String())
				}
			})
		})
	}
}
