package ui

import (
	"context"
	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
)

type filesCheckedMsg struct {
	generation uint64
	results    map[string]fileCheckResult
}

type fileCheckResult struct {
	path string
	err  error
}

func (m *DownloadModel) stopRefresh() {
	m.pendingDownload = downloadRequest{}
	m.cancelFileCheck()
}

func (m *DownloadModel) cancelFileCheck() {
	if m.cancelRefresh != nil {
		m.cancelRefresh()
		m.cancelRefresh = nil
	}
	m.refreshGeneration++
}

func (m *DownloadModel) refreshFiles() tea.Cmd {
	m.cancelFileCheck()
	if len(m.sourceTracks) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRefresh = cancel
	generation, dir, options := m.refreshGeneration, m.targetDir(), m.downloadOptions
	// Snapshot rows on the UI thread. Track metadata stays immutable.
	rows := make([]*TrackProgress, 0, len(m.sourceTracks))
	for _, row := range m.sourceTracks {
		if row.status != TrackStatusDuplicate && row.status != TrackStatusNotAvailable {
			snapshot := *row
			rows = append(rows, &snapshot)
		}
	}
	return func() tea.Msg {
		defer cancel()
		suffixes := queueFilenameSuffixes(rows)
		results := make(map[string]fileCheckResult, len(rows))
		for _, row := range rows {
			if ctx.Err() != nil {
				return nil
			}
			opts := options
			opts.FilenameSuffix = suffixes[row.uid]
			targets := ya.TrackDestinations(*row.track, dir, opts)
			// Prefer the actual saved container if both lossless files exist.
			if row.hasResultFile() && len(targets) == 2 && targets[1] == row.filename {
				targets[0], targets[1] = targets[1], targets[0]
			}
			results[row.uid] = checkDestinations(targets)
		}
		return filesCheckedMsg{generation, results}
	}
}

func checkDestinations(targets []string) fileCheckResult {
	var failure error
	for _, path := range targets {
		exists, err := utils.FileExists(path)
		if exists {
			return fileCheckResult{path: path}
		}
		if err != nil {
			failure = err
		}
	}
	return fileCheckResult{err: failure}
}

func (m *DownloadModel) applyFileCheck(result filesCheckedMsg) tea.Cmd {
	if result.generation != m.refreshGeneration || m.cancelRefresh == nil {
		return nil
	}
	start, selected := m.pendingDownload, len(m.marked) > 0
	m.stopRefresh()
	changed := false
	for _, row := range m.tracksProgress {
		check, checked := result.results[row.uid]
		if !checked {
			continue
		}
		// A resolved conflict is still part of the retry unless a file appeared.
		if check.path != "" {
			delete(start.retry, row.uid)
		}
		if check.err == nil {
			if check.path == "" && !row.hasResultFile() && !row.checkFailed {
				continue
			}
			if check.path != "" && row.hasResultFile() && row.filename == check.path {
				continue
			}
		}
		delete(m.marked, row.uid)
		row.setFileCheckResult(check)
		changed = true
	}
	if changed {
		m.recountQueue()
	}
	// A check can finish between Space and D. Do not silently widen the selection.
	selectionGone := selected && len(m.marked) == 0
	enabled := m.controlEnabled(viewDownloadButton)
	if !enabled {
		m.selectionCleared = false
	} else if selectionGone && start.scope != downloadQueue {
		m.selectionCleared = true
	}
	if m.focusedView == viewDownloadButton && (!enabled || selectionGone) {
		m.focusedView = viewList
		changed = true
	}
	if changed {
		m.resizeToWindow()
	}
	// Never broaden a marked download to the full queue when all marks matched.
	if len(start.retry) > 0 || (start.scope == downloadQueue && !selectionGone) {
		return m.runDownloadRequest(start)
	}
	if changed {
		return m.syncCover()
	}
	return nil
}

func (row *TrackProgress) setFileCheckResult(check fileCheckResult) {
	*row = TrackProgress{uid: row.uid, track: row.track, status: TrackStatusReady}
	if check.err != nil {
		row.status = TrackStatusError
		row.checkFailed = true
		row.errMsg = "File check failed: " + check.err.Error()
	} else if check.path != "" {
		row.status = TrackStatusAlreadyExists
		row.filename = check.path
		row.format = downloadFormatFromFilename(check.path)
	}
}
