# Architecture

## Runtime flow

`cmd/yamdl` passes arguments and standard streams to `internal/cli.Run` and
exits with its return code. The CLI handles `--version` directly. For
`config`, `download`, and the default terminal UI, `internal/config` validates
settings and resolves each value from flags, environment, config file, or
defaults, in that order. `yamdl config` prints the values and their origins.

The CLI builds a `ya.Client` for both download paths. They share URL
resolution, the track concurrency limit, and the same audio download method.
Each path schedules its own work.

```text
runDownload
    -> source.Resolve per URL
    -> batch.Run -> ya.Client.DownloadTrackWithOptions
    <- batch.Event -> CLI text or JSON Lines

runTUI
    -> ui.SourceModel
        Paste URL -> source.Parse -> source.ResolveRefContext
        My Collection -> source.ResolveCollectionPlaylist or source.ResolveCollectionBatch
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

### Source selection

`ui.SourceModel` starts on **Paste URL**. Opening **My Collection** requests
personal playlists and liked track references independently. The CLI and
URL tab never request those lists. Each read has a cancellation context.
The UI ignores replies from obsolete reads and preserves the URL draft,
selected collection row and playlist title filter across tab switches.
Collection pages reserve space for two lines of shortcuts so the list never
uses the top margin reserved for the source tabs in a standard terminal.

The URL field starts focused. During editing, `Esc` blurs the field, hides
the `>` prompt and closes examples without clearing the URL or moving the cursor.
During a URL request, `Esc` cancels the read and restores editing. The source
model remembers the mode across tab switches.
`Enter` restores focus before a separate keypress can submit the URL.
Terminal paste and `Ctrl+V` also restore focus. The root model binds each
clipboard read to its target field and session, discarding late replies
after a mode or tab change.

The root model routes `q` through the same shutdown path as `Ctrl+C` in
URL navigation mode and while browsing the collection outside its filter editor.
`ui.SourceModel.canQuit` controls both key dispatch and the quit hint.
Shutdown cancels source and collection reads. Pasted text bypasses shortcuts.
The queue handles its own `q` shortcut so cancelling a run keeps the UI open.

`source` resolves collection entries in batches of up to 50. It uses embedded
metadata when possible and restores source order after lookups. If the
saved release is missing, it can use a different album when the original
track ID is confirmed and the new album is unambiguous. Provider substitutions
never become downloads. Entries without usable metadata contribute to a skipped
count. Known unavailable tracks keep their own rows. The UI keeps completed
liked track batches in memory so reopening the list can resume a partial read.

### Download queue

`ui.DownloadModel` owns the queue. Each row has a stable ID so marks and
progress stay attached to the same track across filters, pages, and changes
between title and source order. Changing the sort order selects the first
visible row of the current page after reapplying the track filter. The details
panel and artwork follow the new selection.

Starting a run copies remaining rows, marked rows or failed rows in the
chosen order. A retry captures failed row IDs at keypress.
A pending check can remove files found on disk from that set. Resolved conflicts
remain eligible, new failures stay outside the run and unrelated marks survive.

The TUI compares available tracks in source order. A repeated nonempty ID
identifies a duplicate. Matching full titles and ordered artist names also
identify one when both durations are known and differ by at most two seconds.
The CLI checks only nonempty IDs for duplicates.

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

`ya.TrackFilenameSuffixes` compares sanitized filename bases within a shared
output directory and format. The TUI supplies the full source queue excluding
duplicates and unavailable rows. The CLI supplies the entire input batch.
NFC normalization and Unicode case folding apply only to comparison keys.
Numeric ID suffixes or group positions distinguish colliding names. A counter
avoids conflicts with titles that already contain a generated suffix.

`ya.TrackDestinations` uses the downloader's filename builders. Local checks
look for MP3 or either lossless container (FLAC or M4A). Only regular files
count as present. A blocked destination produces a check error if no candidate
matches. Workers recheck local conflicts before requesting audio.

Audio downloads are streamed to temporary paths. MP3 and FLAC are published
only after required metadata succeeds. M4A publication keeps a verified audio
file even when optional metadata writing fails. Cancellation and errors remove
incomplete temporary artifacts.
