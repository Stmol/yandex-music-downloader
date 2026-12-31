package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"ya-music/internal/batch"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"
)

// TrackProgress represents the download progress and state of a track.
type TrackProgress struct {
	uid         string
	track       *model.Track
	status      TrackStatus
	errMsg      string
	checkFailed bool // A successful local check can clear this error.
	filename    string
	format      string
}

type downloadTrackClient interface {
	DownloadTrackWithOptions(model.Track, string, ya.DownloadOptions) (string, error)
}

type DownloadSessionEvent struct {
	Progress  TrackProgress
	Completed bool
}

type DownloadSession struct {
	client           downloadTrackClient
	logger           *utils.DownloadLogger
	options          ya.DownloadOptions
	outputDir        string
	concurrency      int
	filenameSuffixes map[string]string
}

// Use the full source queue so marking, sorting or retrying one version keeps
// the same output path. Never append arbitrary provider text to a filename.
func queueFilenameSuffixes(rows []*TrackProgress) map[string]string {
	groups := make(map[string][]*TrackProgress)
	for _, row := range rows {
		if row.status == TrackStatusDuplicate || row.status == TrackStatusNotAvailable {
			continue
		}
		key := strings.ToLower(ya.TrackFilenameKey(*row.track))
		groups[key] = append(groups[key], row)
	}

	suffixes := make(map[string]string)
	for key, group := range groups {
		if len(group) < 2 {
			continue
		}
		for i, row := range group {
			id := row.track.ID.String()
			if _, err := strconv.ParseUint(id, 10, 64); err != nil {
				id = fmt.Sprintf("row-%d", i+1)
			}
			suffix := "[" + id + "]"
			// A different track may already have the suffixed title.
			for n := 2; groups[strings.ToLower(key+" "+suffix)] != nil; n++ {
				suffix = fmt.Sprintf("[%s-%d]", id, n)
			}
			suffixes[row.uid] = suffix
		}
	}
	return suffixes
}

func NewDownloadSession(
	client downloadTrackClient,
	logger *utils.DownloadLogger,
	options ya.DownloadOptions,
	outputDir string,
) *DownloadSession {
	if logger == nil {
		logger = utils.NewDiscardDownloadLogger()
	}

	return &DownloadSession{
		client:      client,
		logger:      logger,
		options:     options,
		outputDir:   outputDir,
		concurrency: batch.DefaultConcurrency,
	}
}

func (s *DownloadSession) Run(progress []TrackProgress) <-chan DownloadSessionEvent {
	return s.run(context.Background(), progress)
}

func (s *DownloadSession) run(ctx context.Context, progress []TrackProgress) <-chan DownloadSessionEvent {
	events := make(chan DownloadSessionEvent)
	work := append([]TrackProgress(nil), progress...)

	go func() {
		defer close(events)
		s.logger.Info("download session started",
			"total_tracks", len(work),
			"max_concurrent_downloads", s.concurrency,
			"format", s.options.FormatOrDefault(),
		)

		var wg sync.WaitGroup
		sem := make(chan struct{}, s.concurrency)
	schedule:
		for _, item := range work {
			if ctx.Err() != nil {
				break
			}
			if reason, shouldSkip := skipDownloadReason(item.status); shouldSkip {
				s.logger.LogTrack(slog.LevelInfo, utils.NewTrackLogContext(*item.track), "skipped",
					"stage", "queue",
					"reason", reason,
				)
				continue
			}

			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				break schedule
			}
			// Announce starts in queue order before handing work to parallel workers.
			item.status = TrackStatusDownloading
			select {
			case events <- DownloadSessionEvent{Progress: item}:
			case <-ctx.Done():
				break schedule
			}
			wg.Go(func() {
				defer func() { <-sem }()
				if ctx.Err() == nil {
					s.runTrack(item, events)
				}
			})
		}

		wg.Wait()
		s.logger.Info("download session finished")
	}()

	return events
}

func (s *DownloadSession) runTrack(item TrackProgress, events chan<- DownloadSessionEvent) {
	trackCtx := utils.NewTrackLogContext(*item.track)

	defer func() {
		if r := recover(); r != nil {
			item.status = TrackStatusError
			item.errMsg = fmt.Sprintf("panic: %v", r)
			s.logger.LogTrack(slog.LevelError, trackCtx, "panic recovered",
				"stage", "download_track",
				"error", fmt.Sprintf("%v", r),
				"stack", string(debug.Stack()),
			)
			events <- DownloadSessionEvent{Progress: item, Completed: true}
		}
	}()

	s.logger.LogTrack(slog.LevelInfo, trackCtx, "worker started",
		"stage", "download_track",
	)

	options := s.options
	if suffix := s.filenameSuffixes[item.uid]; suffix != "" {
		options.FilenameSuffix = suffix
	}
	// Retry local conflicts before contacting the provider. A lossless
	// fallback must not hide a blocked destination behind an existing MP3.
	if item.checkFailed {
		check := checkDestinations(ya.TrackDestinations(*item.track, s.outputDir, options))
		item.checkFailed = check.err != nil
		if check.err != nil || check.path != "" {
			item.setFileCheckResult(check)
			events <- DownloadSessionEvent{Progress: item, Completed: true}
			return
		}
	}
	filePath, err := s.client.DownloadTrackWithOptions(*item.track, s.outputDir, options)
	if err != nil {
		item.status = TrackStatusError
		item.errMsg = err.Error()
		item.filename = filePath

		if errors.Is(err, ya.ErrTrackAlreadyExists) {
			item.status = TrackStatusAlreadyExists
			item.format = downloadFormatFromFilename(filePath)
			s.logger.LogTrack(slog.LevelInfo, trackCtx, "worker skipped",
				"stage", "download_track",
				"status", item.status.String(),
				"filename", filePath,
				"reason", "already_exists",
			)
			events <- DownloadSessionEvent{Progress: item, Completed: true}
			return
		}

		s.logger.LogTrack(slog.LevelError, trackCtx, "worker finished with error",
			"stage", "download_track",
			"status", item.status.String(),
			"filename", filePath,
			"error", err,
		)
	} else {
		item.status = TrackStatusDownloaded
		item.filename = filePath
		item.format = downloadFormatFromFilename(filePath)
		item.errMsg = ""

		s.logger.LogTrack(slog.LevelInfo, trackCtx, "worker finished",
			"stage", "download_track",
			"status", item.status.String(),
			"filename", filePath,
		)
	}

	events <- DownloadSessionEvent{Progress: item, Completed: true}
}
