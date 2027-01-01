# Changelog

## v1.19.0

### Paste URL and My Collection

- Press `Shift+Tab` on **Paste URL** to browse your playlists and **Liked Tracks**. Your URL draft stays in place. Press `b` in an idle queue to return to the selected collection row and filter.
- Press `Esc` while editing a URL to leave the field and hide examples without losing your draft or cursor position. The `>` prompt disappears. Press `q` to quit. To resume editing, press `Enter` or paste text. During a URL request, `Esc` cancels the read. You can also quit with `q` while browsing My Collection.
- The source tabs stay in place when you switch between the URL field and a full collection or when the shortcuts wrap.
- Press `/` to filter playlist titles. YAMDL highlights matches and ranks prefixes first. Playlist and liked track lists load independently, so you can keep browsing when one request fails.
- Opening **Liked Tracks** shows metadata progress. Reopen it after cancellation or a rate limit to resume from the last completed batch in this session.
- The queue reports collection entries omitted for missing metadata. YAMDL can recover an unambiguous release of the original track and skips provider substitutions.

### Queue and files

- Press `o` to change the sort order and select the first row of the current page. Filters, marks and the order of an active download stay intact.
- The queue checks local files in the background on entry, on format changes and with `Shift+R`. `Download all` skips detected files. A pending selection never expands to the full queue when its last marked file turns up on disk.
- Pressing `r` during a check retries the tracks that had errors at keypress, including resolved conflicts. Files found on disk and newly detected failures stay out of that run.
- For different track IDs, matching titles and artists now count as duplicates in the TUI only when both durations are known and within two seconds of each other.
- The TUI and CLI distinguish colliding filenames even when they differ only in case or Unicode representation. The queue keeps the same suffix when you select or retry a single version.
- A directory at an expected file path no longer counts as a saved file. In CLI MP3 mode it counts as a failed track.

### Reliability

- Fixed a race when concurrent lossless downloads read or update the account ID.
- A delayed clipboard read is discarded if you leave the field where you requested the paste.

## v1.18.0

**Upgrading from v1.17 — use uppercase `D` instead of `s` in the terminal UI.**
The separate `s` shortcut is gone. With marks, `D` downloads every marked track, including those hidden by a filter. **With no marks, `D` downloads the whole queue, even when filtered.**

To download only the matches, start with no marks, apply the filter with `Enter` and press `a` to mark matching `Ready` tracks across all pages. Press `D` only if the selected count is greater than zero.

### Queue and search

- The queue adapts to window size and light or dark backgrounds. Wide layouts keep artists next to titles. Focus and selection remain visible without color.
- Press `/` to search by title, track version or individual artist. Matching characters are underlined. Wrapping and shortening long names preserve accented characters and joined emoji.
- The header shows how many marks the filter hides. The download button switches between `Download selected` and `Download all`. Contextual hints show the current sort order and available shortcuts.
- Press `?` for scrollable keyboard help. Close it with `?` or `Esc` to return to the same track or control. The Actions menu now includes `R Refresh` for checking saved files locally.
- Unavailable tracks keep their status and no longer block available copies. Missing IDs alone no longer make tracks duplicates. The queue still checks for a shared nonempty ID or matching full title (including version) and artists.
- Search results no longer overwrite newer edits. Marking tracks and receiving progress updates reuse existing matches. The filter cursor stays visible when the window resizes.

### Track details and artwork

- Press `i` to show details beside or below the queue. The panel follows the cursor while you navigate, filter, mark tracks and start downloads. Scroll with uppercase `K` and `J`. Press `i` again to hide the panel.
- Inspect album, year, genre, disc and track number when available, along with file paths, full download errors and skipped albums. Press `]` in the list to cycle through errors across all pages in the current filter and sort order.
- Wide color terminals can show a cover thumbnail, including when a file check frees up space. Artwork requests use the configured proxy and send no OAuth token. Previews stay in memory. Details remain available as text if artwork fails or you use `--skip-cover`.

### Progress and notifications

- The header counts the whole queue. The progress bar spans the queue and reports processed, newly saved, active and queued tracks for the current run. Retries start their own progress count.
- A rotating indicator marks active downloads in the list and details. Compact rows show `On disk` for existing files and keep `Not available` yellow on the selected row. Details show full status labels.
- Supported terminals can display the current run's progress outside the queue. The indicator clears on completion or cancellation.
- Press `?` then `n` to enable background alerts for this session. Alerts default to off. In terminals that support notifications and report lost focus, each completed background run sends one summary with counts of newly saved files, existing files and failures. Cancelling or quitting sends no alert.

### Sign-in, links and shutdown

- The sign-in and link screens have a new YAMDL logo. The masked token field fits the window. The prompt explains that `Y` saves plain text in `token.txt` and `N` uses the token for this session only. Repeated keypresses cannot change a choice while YAMDL processes it.
- Token checks now distinguish network and service failures from invalid credentials. Press `Enter` to retry with the same token, including one read from `token.txt`. If `token.txt` is empty, YAMDL shows the token input without sending a network request.
- YAMDL identifies pasted links locally. Press `Tab` to see examples while editing and `Tab` again or `Esc` to hide them. DNS failures when loading a link now have a distinct message. Source and download errors redact credentials and signed URLs.
- During downloads, `b` no longer changes pages and delayed Back actions cannot leave the queue. The terminal UI waits for active downloads to cancel before exiting on `Ctrl+C`, SIGINT or SIGTERM, even if cancellation has already started.

### Help and compatibility

- `yamdl --help` now lists the interactive UI, `download`, `config` and `--version`. The non-interactive download command, configuration options and JSON Lines format are unchanged.
- Updated the English and Russian guides, keyboard tables and architecture notes. New screenshots show the light queue, wide cover preview and keyboard help.
- Updated Bubble Tea to v2.4.2, Bubbles to v2.2.2 and Lip Gloss to v2.1.2.

## v1.17.0 - 2026-12-29
- download several sources in one batch with repeated `--link` flags or a `--file` list, skipping duplicate tracks across sources
- stream source counts, track events, and a final summary as JSON Lines with `yamdl download --json`
- set the number of simultaneous track downloads in the CLI and terminal UI with `--concurrency` (1 to 8, default 3)
- mark tracks across pages and filters in the terminal UI, download just the selection, and switch between title and source order
- retry failed tracks with `r` or press `Shift+R` to return tracks with missing files to `Ready` in the terminal UI

## v1.16.0 - 2026-12-29
- read every setting (`format`, `download_dir`, `timeout`, `skip_cover`, `proxy`) from a command-line flag, a `YAMDL_*` environment variable, or a `yamdl.yaml` config file, with one precedence rule for all of them: flag over environment variable over config file over default
- add `--format` and `--download-dir` to the terminal UI and `--download-dir` to `yamdl download`; `--output` stays as an alias
- add `yamdl config`, which prints the effective settings and where each value comes from, with the proxy password masked
- add `--config` and `YAMDL_CONFIG` to read another config file
- name the source of an invalid setting in the error, for example `invalid YAMDL_FORMAT value: must be mp3 or flac`
- send OAuth credentials only to the Yandex Music API and redact signed URLs in diagnostics
- mask token input in the terminal UI and let users retry if saving the token fails
- reduce memory allocations when decoding playlist track IDs

## v1.15.0 - 2026-10-28
- add `--proxy` to the TUI and `yamdl download` to route all connections through an HTTP, HTTPS, or SOCKS5 proxy, with optional `user:password@` authentication; an invalid proxy URL exits with code 2 before any request is sent
- tag tracks with the album or artist release they are downloaded from, even when Yandex Music lists another release of the same track first, so the album title, year, track number, disc number, and cover match that release

## v1.14.0 - 2026-10-16
- add artist page URLs to the TUI and `yamdl download`: an artist link downloads the artist's own albums and singles, retrying album requests on HTTP 429 and 5xx responses; an album that keeps failing is skipped and reported as a warning in the CLI and the TUI

## v1.13.3 - 2026-09-16

This release makes custom download locations reliable across both the CLI and the terminal UI.

### Highlights

- Added `YAMDL_DOWNLOAD_DIR` as a default download-directory setting, with the `--output` flag taking precedence.
- Added output-directory preflight checks that create missing directories, reject file paths, and verify write access before downloading.
- Improved CLI error handling and terminal UI feedback when the configured directory cannot be used.

### Validation

- Added regression coverage for environment defaults, flag overrides, invalid paths, and unwritable directories.
- Updated the README with the new output-directory behavior.

## v1.13.2 - 2026-08-21
- make batch interruption two-stage: the first Ctrl+C or SIGTERM stops scheduling new tracks and lets active downloads finish, while the second signal force-cancels active HTTP requests
- keep distinct tracks with colliding sanitized names by adding deterministic `[track-id]` filename suffixes instead of skipping them as duplicates
- move the CLI entry point to `cmd/yamdl` and share flag parsing, client setup, and source URL resolution between the TUI and `yamdl download`
- improve batch event typing, display labels, validation, and regression coverage, and build all release archives from the new command package

## v1.13.1 - 2026-08-20
- append each batch-download status as an immutable `[status] Artist — Track` line so previous events stay visible and are never overwritten
- stop scheduling remaining batch tracks on Ctrl+C or SIGTERM so cancelled tracks stay queued, print `Interrupted: remaining tracks stayed queued`, then still emit the partial summary and exit 130

## v1.13 - 2026-08-19
- added a non-interactive `yamdl download` command for downloading a track, album, playlist, or chart without opening the terminal UI
- added required `--token` and `--link` options plus `--format`, `--output`, `--timeout`, and `--skip-cover` controls for batch downloads; MP3 and `./downloads` remain the defaults
- report each batch track's position and outcome, skip unavailable or duplicate entries, and print a downloaded/skipped/failed summary with the output directory
- validate batch arguments, authentication, source resolution, and output paths before starting downloads; Ctrl+C and SIGTERM cancel the client, print the partial summary, and return exit code 130

## v1.12 - 2026-08-13
- refactored the download queue around explicit per-session events, so progress counters stay scoped to the current run, unknown track IDs cannot corrupt state, and restarting `Download all` requeues eligible tracks consistently
- unified MP3, FLAC, and M4A publication through a temporary artifact pipeline that streams MP3 responses into staging files, writes metadata before the final rename, publishes complete files atomically, and removes incomplete artifacts after failures
- kept format-specific metadata rules in one publication path: MP3 and FLAC tags remain required before delivery, while M4A tagging remains best-effort without blocking a verified audio file
- improved download diagnostics with streamed byte counts, sanitized response previews for text errors, injectable transports for HTTP tests, and clearer file-write failure stages
- redesigned the terminal download screen with a unified action bar, clearer focus styling, responsive list sizing, width-safe status/title rendering, and expanded inline command help
- added direct download-screen shortcuts for MP3/FLAC selection (`1`/`2`), `Download all` (`D`), back (`b`), quit or cancel (`q`), and expanded help (`?`), while preventing list `Enter` from activating an action
- expanded regression coverage for session lifecycle, artifact publication and cleanup, streamed HTTP downloads, layout constraints, keyboard navigation, and concurrent state updates

## v1.11 - 2026-07-28
- added M4A metadata writing for lossless `flac-mp4` downloads: title, artists, album, album artist, genre, year, track/disc numbers, Yandex Music source URL, and embedded JPEG/PNG cover art when available
- create the required M4A metadata atom tree when a valid MP4/M4A has no initial `ilst`, so lossless Yandex Music files receive tags and cover art
- made M4A tagging non-fatal: if metadata writing fails, the verified audio file is still delivered and a warning is logged instead of deleting or blocking the download
- covered both `stco` and `co64` sample-offset atoms in the M4A tagging path without requiring ffmpeg or AtomicParsley at runtime
- preserved unrelated MP3 comment frames while writing an application-owned Yandex Music source URL comment

## v1.10 - 2026-07-28
- migrated the terminal UI to Charm v2 (`Bubble Tea`, `Bubbles`, and `Lip Gloss`) and updated the application to the new declarative view and keyboard-event APIs
- made token input, URL input, the track list, progress bar, and action controls adapt to the current terminal width and height; wide Unicode track titles now keep the status column aligned
- improved download-screen navigation: arrow keys and `H`/`J`/`K`/`L` move between the format and action controls, while `Esc` returns focus to the track list
- added a startup preflight check for `TERM=xterm`, which explains how to switch to `xterm-256color` before starting the app so colors, focus, and selected rows render correctly

## v1.9 - 2026-05-24
- added support for Yandex Music chart URLs, including the default regional chart at `/chart` and region-specific charts such as `/chart/world`

## v1.8 - 2026-05-09
- improved compatibility with newer Yandex Music lossless responses so lossless downloads work again with the current API and can be saved in the returned container format
- improved download cancellation in the TUI: stopping an active queue now resets interrupted tracks back to a ready state instead of leaving them as failed downloads

## v1.7 - 2026-05-01
- added a lossless FLAC download mode alongside the existing MP3 flow; MP3 remains the default format
- added fallback-friendly download behavior: when FLAC is unavailable, invalid, fails to download, or cannot be tagged, the app automatically retries the same track as the best available MP3
- added FLAC metadata writing with Vorbis comments and embedded cover artwork, including title, artists, album, album artist, genre, date, track/disc numbers, Yandex track ID, and a Yandex Music track URL comment
- added a download format selector in the TUI action group so users can choose MP3 or FLAC for the whole current queue before starting downloads
- redesigned the download screen controls into a focused action group with consistent keyboard behavior: `Tab` switches between the track list and controls, arrow keys move inside the controls, and `Enter`/`Space` activates the selected control
- made the download screen layout responsive to terminal height by resizing the track list from `tea.WindowSizeMsg`, keeping the header, progress bar, controls, and hotkey help visible
- updated downloaded-track status rendering to show the actual saved format: `✅ FLAC` for FLAC downloads and `✅ MP3` for MP3 downloads or MP3 fallbacks

## v1.6 - 2026-04-24
- added support for Yandex Music album page URLs: paste an `/album/<id>` link to fetch the album and download all tracks in order

## v1.5 - 2026-04-13
- added support for new Yandex Music playlist links with prefixed UUIDs such as `lk.` and `ps.`

## v1.4 - 2026-04-09
- added ID3 metadata writing for downloaded MP3 files, including title, artists, album, year, genre, track number, and Yandex track ID where available
- added cover downloading and embedding as MP3 front-cover artwork, with non-fatal cover failures and best-effort temporary cover cleanup
- added `--skip-cover=true` so users can avoid cover traffic while still writing text ID3 tags
- changed downloaded filenames to the canonical `Artist - Track Name.mp3` pattern

## v1.3 - 2026-04-06
- added optional `--timeout <seconds>` support so a single file download can be limited without affecting regular API requests
- expanded source URL parsing to accept Yandex Music domains beyond `.ru` and added support for playlist links by UUID
- made model ID decoding tolerant to both numeric and string values, improving compatibility with newer playlist and track payloads
- kept track status columns aligned for long playlists and added tests covering URL parsing, timeout handling, flexible IDs, and list rendering

## v1.2 - 2026-04-06
- introduced structured download logging written to `dl_logs.txt`, including session/track/request metadata with sanitized URLs
- made log cancellation-aware by cancelling downloads, atomically writing temp files, and guarding quit buttons while a session is stopping
- centralized logger access, skip reasons, and cleanup helpers plus added tests for shutdown flow and temp-file cleanup

## v1.1 - 2026-04-06
- added a “Back to URL” button and navigation guard so downloads can return to the source screen even while a download is running
- reset the download UI state (progress, focus, filters, etc.) when jumping back so the screen always starts fresh
- added source-screen reset helpers plus tests that cover focus cycling and reset behavior
