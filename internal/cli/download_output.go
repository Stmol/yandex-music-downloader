package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"ya-music/internal/batch"
)

const jsonDownloadHelp = `
--json writes one object per line. The event string selects the fields below.
  source: source_index and tracks (integers)
  track: source_index and index (1-based integers), id (string),
         status (downloading, done, skipped or error, string),
         reason (exists, duplicate or unavailable, string, only for skipped)
  done: downloaded, skipped, failed and albums_not_loaded (integers),
        interrupted (boolean)`

type downloadOutput struct {
	human    io.Writer
	encoder  *json.Encoder
	token    string
	writeErr error
}

func newJSONDownloadOutput(stdout, stderr io.Writer, token string) downloadOutput {
	return downloadOutput{human: stderr, encoder: json.NewEncoder(stdout), token: token}
}

func (o *downloadOutput) source(tracks int) error {
	return o.encoder.Encode(map[string]any{
		"event": "source", "source_index": 1, "tracks": tracks,
	})
}

// Provider IDs can be strings, including UUIDs. Exclude URLs and header values.
var safeTrackID = regexp.MustCompile(`^[a-zA-Z0-9_-]+(:[0-9]+)?$`)

func (o *downloadOutput) track(event batch.Event) {
	if o.encoder == nil {
		fmt.Fprintln(o.human, formatBatchEvent(event))
		return
	}
	if o.writeErr != nil {
		return
	}
	id := event.Track.ID.String()
	if !safeTrackID.MatchString(id) || (o.token != "" && strings.Contains(id, o.token)) {
		id = ""
	}
	line := map[string]any{
		"event": "track", "source_index": 1, "index": event.Index,
		"id": id, "status": event.Status,
	}
	if event.Status == batch.StatusSkipped {
		switch event.Reason {
		case batch.SkipAlreadyExists:
			line["reason"] = "exists"
		case batch.SkipDuplicate, batch.SkipUnavailable:
			line["reason"] = event.Reason
		}
	}
	o.writeErr = o.encoder.Encode(line)
}

func (o *downloadOutput) done(summary batchSummary, skippedAlbums int, interrupted bool, dir string) error {
	if o.encoder != nil {
		if o.writeErr != nil {
			return o.writeErr
		}
		return o.encoder.Encode(map[string]any{
			"event": "done", "downloaded": summary.downloaded, "skipped": summary.skipped,
			"failed": summary.failed, "albums_not_loaded": skippedAlbums, "interrupted": interrupted,
		})
	}
	fmt.Fprintf(o.human, "\nFinished: %d downloaded, %d skipped, %d failed\n",
		summary.downloaded, summary.skipped, summary.failed)
	if skippedAlbums > 0 {
		fmt.Fprintf(o.human, "Albums not loaded: %d\n", skippedAlbums)
	}
	fmt.Fprintf(o.human, "Output: %s\n", dir)
	return nil
}
