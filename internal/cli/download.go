package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"ya-music/internal/batch"
	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"
)

func newLoggedClient(timeoutSeconds int, proxyURL *url.URL, stderr io.Writer) (*utils.DownloadLogger, *ya.Client, error) {
	downloadLogger, err := utils.NewDownloadLogger(utils.DefaultDownloadLogPath)
	if err != nil {
		fmt.Fprintf(stderr, "failed to initialize download logger: %v\n", err)
		downloadLogger = utils.NewDiscardDownloadLogger()
	}
	if err := downloadLogger.Reset(); err != nil {
		fmt.Fprintf(stderr, "failed to reset download log file: %v\n", err)
	}
	httpClient := utils.NewHttpClientWithLogger(downloadLogger)
	httpClient.SetDownloadTimeout(time.Duration(timeoutSeconds) * time.Second)

	if proxyURL != nil {
		if err := httpClient.SetProxy(proxyURL); err != nil {
			_ = downloadLogger.Close()
			return nil, nil, fmt.Errorf("failed to configure proxy: %w", err)
		}
	}

	return downloadLogger, ya.NewClient(httpClient), nil
}

// handleOutputDirError reports an unusable download directory. label names the
// setting by the source of its value, such as "--output" or "YAMDL_DOWNLOAD_DIR".
func handleOutputDirError(stderr io.Writer, err error, label string) int {
	if errors.Is(err, utils.ErrOutputPathNotDirectory) {
		fmt.Fprintf(stderr, "%s must be a directory\n", label)
		return 2
	}
	fmt.Fprintf(stderr, "failed to prepare output directory: %v\n", err)
	return 1
}

func runDownload(args []string, stdout, stderr io.Writer) int {
	parsed := parseDownloadOptions(args, stderr)
	if !parsed.proceed {
		return parsed.exitCode
	}
	options := parsed.options

	settings := options.settings
	downloadLogger, client, err := newLoggedClient(settings.Timeout, settings.ProxyURL, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	defer downloadLogger.Close()
	client.SetToken(options.token)

	interrupts := newInterruptSignals()
	defer interrupts.stop()

	return runDownloadWithClient(options, client, downloadLogger, interrupts, stdout, stderr)
}

type downloadClient interface {
	downloadPreflightClient
	Cancel()
	DownloadTrackWithOptions(model.Track, string, ya.DownloadOptions) (string, error)
}

func runDownloadWithClient(
	options downloadOptions,
	client downloadClient,
	downloadLogger *utils.DownloadLogger,
	interrupts interruptSignals,
	stdout, stderr io.Writer,
) int {
	settings := options.settings
	output := downloadOutput{human: stdout}
	if options.json {
		output = newJSONDownloadOutput(stdout, stderr, options.token)
	}
	preflight, interrupted := awaitDownloadPreflight(
		output.human,
		startDownloadPreflight(client, options, interrupts.first),
		interrupts.first,
		client.Cancel,
	)
	if interrupted {
		return 130
	}
	if preflight.err != nil {
		fmt.Fprintln(stderr, utils.SanitizeTerminalText(preflight.err.Error()))
		return 1
	}
	var tracks []model.Track
	skippedAlbums := 0
	for i, result := range preflight.sources {
		if i == 0 {
			tracks = result.Tracks
		} else {
			tracks = append(tracks, result.Tracks...)
		}
		skippedAlbums += len(result.SkippedAlbums)
		for _, album := range result.SkippedAlbums {
			if line := options.links[i].line; line != 0 {
				fmt.Fprintf(stderr, "--file line %d: ", line)
			} else if len(options.links) > 1 {
				fmt.Fprintf(stderr, "Source %d: ", i+1)
			}
			if options.json {
				fmt.Fprintln(stderr, "Warning: an album could not be loaded and was skipped")
				downloadLogger.Error("album skipped", "source_index", i+1)
				continue
			}
			album.Err = safePreflightError(album.Err, options.token)
			reportSkippedAlbum(stderr, album)
			downloadLogger.Error("album skipped", "source_index", i+1, "album_id", album.ID, "title", album.Title, "error", album.Err)
		}
	}

	if err := utils.EnsureOutputDir(settings.DownloadDir); err != nil {
		return handleOutputDirError(stderr, err, settings.Label("download_dir"))
	}

	if options.json {
		if interrupts.interrupted() {
			fmt.Fprintln(stderr, "Interrupted: preflight cancelled")
			return 130
		}
		if err := output.sources(preflight.sources); err != nil {
			fmt.Fprintln(stderr, "failed to write JSON output")
			return 1
		}
	}

	downloadLogger.Info("batch download started",
		"source_count", len(options.links),
		"total_tracks", len(tracks),
		"format", settings.Format,
		"output", settings.DownloadDir,
		"config_file", settings.ConfigFile,
	)

	batchContext, cancelBatch := context.WithCancel(context.Background())
	defer cancelBatch()
	// Once source events are visible, finish the stream even if a signal
	// arrived while writing them. Stop scheduling before workers can start.
	if options.json && interrupts.interrupted() {
		cancelBatch()
	}

	summary, interrupted := consumeDownloadEventsWithFlush(
		&output,
		batch.Run(batch.Config{
			Client:      client,
			Tracks:      tracks,
			OutputDir:   settings.DownloadDir,
			Context:     batchContext,
			Concurrency: settings.Concurrency,
			Options: ya.DownloadOptions{
				SkipCover:   settings.SkipCover,
				AudioFormat: settings.Format,
			},
		}),
		interrupts.first,
		interrupts.force,
		cancelBatch,
		client.Cancel,
		interrupts.flush,
	)

	err := output.done(summary, skippedAlbums, interrupted, settings.DownloadDir)
	if err != nil {
		fmt.Fprintln(stderr, "failed to write JSON output")
	}
	downloadLogger.Info("batch download finished",
		"downloaded", summary.downloaded,
		"skipped", summary.skipped,
		"failed", summary.failed,
		"albums_not_loaded", skippedAlbums,
		"interrupted", interrupted,
	)
	if interrupted {
		return 130
	}
	if err != nil {
		return 1
	}
	return 0
}

type batchSummary struct {
	downloaded int
	skipped    int
	failed     int
}

func (s *batchSummary) add(event batch.Event) {
	switch event.Status {
	case batch.StatusDone:
		s.downloaded++
	case batch.StatusSkipped:
		s.skipped++
	case batch.StatusError:
		s.failed++
	}
}

type downloadPreflightClient interface {
	source.Client
	AccountStatus() (*model.Account, error)
}

type downloadPreflightResult struct {
	sources  []source.Result
	location string // Empty for a single --link or account validation.
	err      error
}

func startDownloadPreflight(client downloadPreflightClient, options downloadOptions, interrupt <-chan struct{}) <-chan downloadPreflightResult {
	results := make(chan downloadPreflightResult, 1)
	go func() {
		defer close(results)
		results <- runDownloadPreflight(client, options, interrupt)
	}()
	return results
}

func runDownloadPreflight(client downloadPreflightClient, options downloadOptions, interrupt <-chan struct{}) downloadPreflightResult {
	account, err := client.AccountStatus()
	if err != nil || account == nil || account.Uid == 0 {
		if err == nil {
			err = errors.New("account has no user ID")
		}
		return downloadPreflightResult{err: fmt.Errorf("failed to validate token: %w", options.preflightError(err))}
	}

	var preflight downloadPreflightResult
	for i, link := range options.links {
		select {
		case <-interrupt:
			return preflight
		default:
		}

		label := "source"
		if link.line != 0 {
			preflight.location = fmt.Sprintf("--file line %d", link.line)
			label += " at " + preflight.location
		} else if len(options.links) > 1 {
			preflight.location = fmt.Sprintf("source %d", i+1)
			label = preflight.location
		}
		result, err := source.Resolve(client, link.url)
		if err != nil {
			preflight.err = fmt.Errorf("failed to resolve %s: %w", label, options.preflightError(err))
			return preflight
		}
		if len(result.Tracks) == 0 {
			preflight.err = fmt.Errorf("failed to resolve %s: no tracks found", label)
			return preflight
		}
		preflight.sources = append(preflight.sources, result)
	}
	return preflight
}

func (options downloadOptions) preflightError(err error) error {
	if options.json {
		return redactedPreflightError{err}
	}
	return safePreflightError(err, options.token)
}

type redactedPreflightError struct{ cause error }

func (e redactedPreflightError) Error() string { return "request failed" }
func (e redactedPreflightError) Unwrap() error { return e.cause }

// Match schemeless links without hiding bare hostnames in DNS errors.
var schemelessMusicURL = regexp.MustCompile(`music\.yandex\.[a-z0-9.-]+(:[0-9]+)?[/?#]`)

// Provider and transport errors may include a signed URL or authorization header.
func safePreflightError(err error, token string) error {
	message := err.Error()
	lower := strings.ToLower(message)
	if (token != "" && strings.Contains(message, token)) || strings.Contains(lower, "://") ||
		schemelessMusicURL.MatchString(lower) || strings.Contains(lower, "authorization") ||
		strings.Contains(lower, "oauth ") || strings.Contains(lower, "bearer ") {
		return redactedPreflightError{err}
	}
	return err
}

func awaitDownloadPreflight(
	stdout io.Writer,
	results <-chan downloadPreflightResult,
	firstInterrupt <-chan struct{},
	cancelInFlight func(),
) (downloadPreflightResult, bool) {
	var result downloadPreflightResult
	select {
	case <-firstInterrupt:
		if cancelInFlight != nil {
			cancelInFlight()
		}
		result = <-results
	case result = <-results:
		select {
		case <-firstInterrupt:
			if cancelInFlight != nil {
				cancelInFlight()
			}
		default:
			return result, false
		}
	}
	fmt.Fprint(stdout, "Interrupted: preflight cancelled")
	if result.location != "" {
		fmt.Fprintf(stdout, " (%s)", result.location)
	}
	fmt.Fprintln(stdout)
	return result, true
}

func consumeDownloadEventsWithFlush(
	output *downloadOutput,
	events <-chan batch.Event,
	firstInterrupt <-chan struct{},
	forceInterrupt <-chan struct{},
	stopScheduling func(),
	cancelInFlight func(),
	flushInterrupts func(),
) (summary batchSummary, interrupted bool) {
	activeForceInterrupt := (<-chan struct{})(nil)
	if firstInterrupt == nil {
		activeForceInterrupt = forceInterrupt
	}

	emit := func(event batch.Event) {
		output.track(event)
		summary.add(event)
	}
	handleFirstInterrupt := func() {
		interrupted = true
		firstInterrupt = nil
		activeForceInterrupt = forceInterrupt
		if stopScheduling != nil {
			stopScheduling()
		}
	}
	handleForceInterrupt := func() {
		interrupted = true
		forceInterrupt = nil
		activeForceInterrupt = nil
		if cancelInFlight != nil {
			cancelInFlight()
		}
	}

	for events != nil {
		select {
		case <-firstInterrupt:
			handleFirstInterrupt()
		case <-activeForceInterrupt:
			handleForceInterrupt()
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			emit(event)
		}
	}
	if flushInterrupts != nil {
		flushInterrupts()
	}

	if firstInterrupt != nil {
		select {
		case <-firstInterrupt:
			handleFirstInterrupt()
		default:
		}
	}
	if activeForceInterrupt != nil {
		select {
		case <-activeForceInterrupt:
			handleForceInterrupt()
		default:
		}
	}

	if interrupted {
		fmt.Fprintln(output.human, "Interrupted: remaining tracks stayed queued")
	}
	return summary, interrupted
}

func formatBatchEvent(event batch.Event) string {
	status := string(event.Status)
	if event.Status == batch.StatusSkipped {
		if reason := strings.TrimSpace(event.Reason); reason != "" {
			status = reason
		}
	}
	return fmt.Sprintf("[%s] %s", status, event.Track.DisplayLabel())
}

func reportSkippedAlbum(w io.Writer, album source.SkippedAlbum) {
	fmt.Fprintf(w, "Warning: album %s could not be loaded and was skipped: %s\n",
		album.Label(), utils.SanitizeTerminalText(album.Err.Error()))
}
