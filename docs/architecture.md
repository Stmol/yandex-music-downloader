# Architecture

## Runtime flow

`cmd/yamdl` passes arguments and standard streams to `internal/cli.Run` and
exits with its return code. The CLI handles `--version` directly. For
`config`, `download`, and the default terminal UI, `internal/config` validates
settings and resolves each value from flags, environment, config file, or
defaults, in that order. `yamdl config` prints the values and their origins.

The CLI builds a `ya.Client` for both download paths. They share source
resolution, the track concurrency limit, and the same audio download method.
Each path schedules its own work.

```text
runDownload
    -> source.Resolve per URL
    -> batch.Run -> ya.Client.DownloadTrackWithOptions
    <- batch.Event -> CLI text or JSON Lines

runTUI
    -> ui.SourceModel -> source.Parse -> source.ResolveRef
    -> ui.DownloadModel -> ui.DownloadSession -> ya.Client.DownloadTrackWithOptions
    <- ui.DownloadSessionEvent -> ui.DownloadModel.Update
```

## Batch downloads

`internal/cli` collects repeated `--link` values or reads one `--file`. It
validates file entries locally and keeps their original line numbers for
diagnostics. Preflight checks the account once, then resolves URLs in input
order. A failed or empty source stops the command before any track starts.
An artist source can still return tracks alongside warnings for skipped albums.

The CLI concatenates the tracks and checks the output directory before
starting one batch. `internal/batch` detects duplicate IDs and filename
collisions across sources, limits concurrent workers, and sends events with
a one-based position in the combined list. The CLI handles signals. During a
batch, the first interruption stops scheduling and the second cancels active
requests. During preflight, the first interruption cancels the request.

### JSON Lines

`internal/cli` owns the [JSON Lines contract](../README.md#json-lines).
With `--json`, it writes a `source` event per input URL before starting workers
and records the last track index of each source. It uses those boundaries to
map each `batch.Event.Index` to a `source_index`, even when URLs repeat or
workers finish out of order.

The CLI emits only selected fields from each track event. It clears unsafe
IDs, maps skip reasons to public values, and keeps diagnostics on stderr.
After the event channel closes, it combines final track counts with skipped
album counts from preflight and the interruption flag in one `done` event.

## Terminal UI

`ui.DownloadModel` owns the queue. Each row has a stable ID so marks and
progress stay attached to the same track across filters, pages, and changes
between title and source order. Starting a run copies remaining rows, marked rows,
or failed rows in the chosen order. Retries preserve existing marks.

`ui.DownloadSession` announces starts in queue order and sends worker results
back to the model. Changing the display order leaves the active run intact.
On queue entry, format changes and manual refresh, a background command checks
local destinations using the same full-queue filename suffixes as the downloader.
The model ignores stale results, marks detected files as `On disk` and returns
missing files to `Ready`. Pending downloads wait for the check so existing files
stay out of the run and its progress counts.

### Queue search

`ui.TrackListItem.FilterValue` separates the full title (including the version)
from each artist name. `filterTracks` uses Bubbles' fuzzy matching on each
field independently, keeping queue order and preferring title matches for
highlighting. The model tags asynchronous filter results with a generation
and discards stale matches. Filtered rows share live status with the full list.

### Cover previews

In a color terminal, previews require a side-by-side details panel with
room for at least four lines of artwork above eight lines of metadata.
The model requests a 100×100 preview from an approved HTTPS path on
`avatars.yandex.net`.
It uses the first album's artwork if the track has no usable artwork URL.
The preview client shares the API client's transport and configured proxy.
It sends no OAuth token, refuses redirects and limits JPEG
or PNG input to 512 KiB and 512×512 pixels. The model keeps the preview in
memory, cancels obsolete requests and ignores late responses. Fetch failures
and `--skip-cover` leave the details panel in text mode.

### Background notifications

Alerts default to off. Pressing `n` in queue help toggles focus reporting
for this session. After the terminal reports loss of focus, a completed run
can send one Bubble Tea notification with saved, existing and failed counts.
Regaining focus, cancelling the run or quitting suppresses the alert.
Retries count as separate runs.

## Boundaries

- `internal/cli` owns flags, streams, and exit codes. Keep any future playlist
  export command separate from the download pipeline.
- `source` parses URLs and resolves tracks, albums, artists, playlists, and
  charts through its client interface. It leaves audio files to `ya`.
- `ya` owns provider payloads, audio downloads, metadata, and file publication.
  Provider-neutral refactoring requires a separate design decision.
- `utils` supplies HTTP, filesystem, token, and logging helpers. Keep command
  behavior in `internal/cli`.

## Artifact safety

Audio downloads are streamed to temporary paths. MP3 and FLAC are published
only after required metadata succeeds. M4A publication keeps a verified audio
file even when optional metadata writing fails. Cancellation and errors remove
incomplete temporary artifacts.
