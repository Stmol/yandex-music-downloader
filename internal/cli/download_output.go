package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"ya-music/internal/batch"
	"ya-music/source"
)

const jsonDownloadHelp = `
--json writes one object per line. The event string selects the fields below.
Each URL gets a source_index in input order, including repeated URLs.
Track index counts across all sources. One done event ends the batch.
  source: source_index and tracks (integers)
  track: source_index and index (1-based integers), id (string),
         status (downloading, done, skipped or error, string),
         reason (exists, duplicate or unavailable, string, only for skipped)
  done: downloaded, skipped, failed and albums_not_loaded (integers),
        interrupted (boolean)`

type downloadOutput struct {
	human      io.Writer
	encoder    *json.Encoder
	token      string
	writeErr   error
	sourceEnds []int // Last 1-based track index of each source in input order.
}

func newJSONDownloadOutput(stdout, stderr io.Writer, token string) downloadOutput {
	return downloadOutput{human: stderr, encoder: json.NewEncoder(stdout), token: token}
}

func (o *downloadOutput) sources(results []source.Result) error {
	o.sourceEnds = make([]int, len(results))
	total := 0
	for i, result := range results {
		total += len(result.Tracks)
		o.sourceEnds[i] = total
		if err := o.encoder.Encode(map[string]any{
			"event": "source", "source_index": i + 1, "tracks": len(result.Tracks),
		}); err != nil {
			return err
		}
	}
	return nil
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
		"event": "track", "source_index": sort.SearchInts(o.sourceEnds, event.Index) + 1, "index": event.Index,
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
