# Yandex Music Downloader

<p align="center">
  <a href="README.md">English</a> · <a href="README.ru.md">Russian</a>
</p>

Browse your Yandex Music playlists and liked tracks in the terminal, download albums and playlists in one batch, or automate downloads with JSON Lines. YAMDL ships as a single Go binary for Windows, macOS, and Linux.

- [Get started](#get-started)
- [Supported links](#supported-links)
- [Terminal UI](#using-the-terminal-ui)
- [Keyboard shortcuts](#keyboard-shortcuts)
- [Command-line downloads](#command-line-downloads)
- [Scripts and AI agents](#scripts-and-ai-agents)
- [Settings](#settings)
- [Troubleshooting](#troubleshooting)

<div align="center">
  <img src="assets/img_download_in_progress.png" alt="YAMDL downloading two FLAC tracks in source order with four queued and four complete" width="100%" />
</div>

⚠️ YAMDL is an unofficial application with no affiliation with Yandex or its services.

## Get started

Download the ZIP for your operating system and processor from [GitHub Releases](https://github.com/Stmol/yandex-music-downloader/releases). Extract it and open a terminal in that folder.

**Windows (PowerShell)**

```powershell
.\yamdl.exe
```

**macOS and Linux** — grant execute permission once, then start YAMDL.

```bash
chmod +x yamdl
./yamdl
```

The examples below use Bash. In PowerShell, run `.\yamdl.exe` and use PowerShell syntax for variables and multiline commands.

### Authentication token

Get a Yandex Music OAuth token with [yandex-oauth-token](https://github.com/Stmol/yandex-oauth-token), a local QR sign-in helper, or follow the [yandex-music API guide](https://yandex-music.readthedocs.io/en/main/token.html).

1. YAMDL checks `token.txt` in the working directory. If prompted, paste the token into the masked field and press `Enter`. Choose `Y` to save it in plain text or `N` for this session. You can leave the field blank, but downloads may fail or contain only previews.
2. On **Paste URL**, paste a link from **Share → Copy link** in Yandex Music and press `Enter`. To browse [your collection](#choose-a-source) instead, press `Shift+Tab`.
3. Move with `↑` and `↓`, mark tracks with `Space`, then press uppercase `D`. With no marks, `D` downloads the remaining tracks across the queue.
4. Find your files in `./downloads` where you started YAMDL.

If you see `Network or service error`, check your connection and press `Enter` to retry with the same token, even if it came from `token.txt`. If YAMDL reports an invalid token, enter a valid one.

<details>
<summary>First launch in pictures</summary>

![Masked token prompt](assets/img_insert_token.png)

![Y saves the token in plain text to token.txt. N uses it for this session only.](assets/img_save_token.png)

![Album link on the Paste URL tab next to My Collection](assets/img_paste_link.png)

</details>

<details>
<summary>Version and help</summary>

This guide describes the current [source code](#development). For published versions, see the [changelog](CHANGELOG.md) and run `./yamdl --help` to check the flags in your version.

Task | Command
--- | ---
Two parallel downloads in the UI | `./yamdl --concurrency 2`
Check settings offline | `./yamdl config`
Show version | `./yamdl --version`
List options | `./yamdl --help`, `./yamdl download --help`, `./yamdl config --help`

</details>

## What you can download

### Supported links

Use full URLs in either mode. These paths follow `https://music.yandex.ru`. Replace uppercase placeholders with values from your link.

Source | Path
--- | ---
Track | `/album/ALBUM_ID/track/TRACK_ID`
Album | `/album/ALBUM_ID`
Artist’s own albums and singles | `/artist/ARTIST_ID`
Playlist | `/playlists/UUID` or `/users/USERNAME/playlists/PLAYLIST_ID`
Chart | `/chart` or regional variants like `/chart/world`

Short `/track/TRACK_ID` links fail. Quote shell URLs to preserve query parameters.

### Audio files

YAMDL creates missing output directories. Relative paths start in the working directory.

- **Format** defaults to MP3. `--format flac` requests lossless FLAC or M4A. Failed lossless downloads or FLAC tagging trigger a fallback to the best available MP3.
- **Tags** include title, artist, album and source. MP3 and FLAC require successful tagging. YAMDL can save a verified native M4A file with a metadata warning if tagging fails.
- **Cover art** is embedded when available. Downloads continue if artwork fails. `--skip-cover` keeps text tags and skips fetching covers.

## Using the terminal UI

Open one link, a personal playlist or **Liked Tracks** at a time. To combine several links, use [command-line downloads](#command-line-downloads).

YAMDL starts with a dark palette and switches to a light one if the terminal reports a light background. Symbols and text show focus, selection and track status even without color.

### Choose a source

**Paste URL** starts with the cursor in the URL field. YAMDL detects links locally. Try `https://music.yandex.ru/album/1231231`. Press `Tab` to show or hide examples and `Enter` to open the queue. While the link loads, `Esc` cancels the request and returns to editing.

- While editing, press `Esc` to leave the field and hide examples. YAMDL keeps the draft and cursor position. Press `q` to quit or `Enter` to resume editing without opening the link.
- Pasting text in the terminal or pressing `Ctrl+V` resumes editing and inserts text at the cursor. Pasting never triggers shortcuts. In the URL field, token field and filter editors, `q` always enters text, even in an empty field.
- Press `Shift+Tab` to switch tabs. When you return, the URL field keeps its previous mode. Press `Ctrl+C` to quit from any screen.

<details>
<summary>Navigation after pressing Esc</summary>

![The album URL stays in place after Esc. The shortcuts include Enter Edit, Ctrl+V Paste and q Quit.](assets/img_url_navigation.png)

</details>

**My Collection** requires a signed-in account. When you first open this tab, YAMDL requests your playlists and **Liked Tracks** separately. Browsing leaves your account unchanged and downloads no audio. The `download` command skips these requests.

![My Collection shows track counts for Liked Tracks and each playlist under My Playlists](assets/img_collection.png)

- Move with `↑` / `↓`, change pages with `←` / `→` and jump to **Liked Tracks** with `Home`. Press `?` for help.
- Press `/` to filter playlist titles. Matches at the start come first, followed by matches elsewhere in the title, then fuzzy matches. If there are matches, press `Enter` to apply the filter, then `Enter` again to open the selected row. The queue has its own track filter.

<details>
<summary>Find Night Trains by typing Night</summary>

![Night matches one of eight playlists. Night Trains is selected, with 53 tracks.](assets/img_collection_filter.png)

</details>

**Opening a collection item**

- Counts show the original number of tracks. Check the queue for `Ready` tracks. The queue shows how many entries were left out because metadata was missing. Tracks with known metadata but no access appear as `Not available`. If you see `Incomplete playlist`, press `r` to retry the request.
- If the saved album is missing, YAMDL uses the current album when it can confirm the same track and identify a single release. If Yandex Music offers a replacement, YAMDL shows the original as `Not available` when its metadata is known and skips the replacement.
- YAMDL keeps completed batches of **Liked Tracks** metadata in memory for the session. After a cancellation or rate limit, reopen **Liked Tracks** to resume from the unfinished batch.
- Press `Esc` to close help, cancel a read or clear the filter. If one list fails to load and your session is still valid, you can still use the other one. Follow the retry hint (`r` or `Enter`).

When the queue is idle, `b` clears marks and returns to the same collection row and filter or clears the URL you opened. Press `q` to quit while browsing the collection or viewing its help. Quitting cancels pending requests.

### Download a selection

To find live recordings in this fictional playlist, start with no marks. Press `o` for source order and `2` for FLAC. Press `/`, type `live`, then press `Enter` and `a`. Review the results and unmark unwanted tracks with `Space`.

In wide windows, the artist’s name follows the title in each row. Long titles are shortened to leave room for the name.

The local filter looks for fuzzy matches in the title, track version or any artist’s name. Matching characters are underlined. When an artist matches, the details line above the list shows their name first.

![Light theme with both Live matches marked and the matching letters underlined](assets/img_filtered_tracks.png)

Press `Esc` to clear the filter. Both marks remain. Here we added eight more with `Space`. Press `i` to view track details. Check the header count and press `D`.

![Wide queue with ten tracks selected for FLAC download and the cover and details for track 7 on the right](assets/img_ready_to_download.png)

Filtering, hiding duplicates and sorting preserve marks. Downloads follow the displayed order when started. Sorting during a run leaves its queue unchanged.

`7 selected · 3 hidden` means four marked tracks match the filter across all pages. Press `D` to download all seven. Even if nothing matches, press `Enter` to apply the filter, then `D` to download your selection or `Esc` to clear the filter.

### Read the queue

Opening a queue, changing the format or pressing `Shift+R` checks the expected filenames in the download directory in the background. MP3 mode looks for `.mp3`. FLAC mode accepts `.flac` or `.m4a`, so a local MP3 still lets you request lossless audio. Renamed files are not matched.

A track found on disk loses its mark. If the check removes your last mark before you press `D`, the queue asks you to press `D` again before downloading all remaining tracks. If you already pressed `D` for that selection, the queue skips it without starting a full download.

If a directory or another non-regular file blocks the target and no matching audio file exists, the queue shows an error. Press `i` for details. After resolving the conflict, press `Shift+R` to check again or `r` to retry failed tracks.

`Download all` skips saved and detected files. If a check is running, the download waits for it to finish. Repeating `Shift+R` keeps the pending download. Changing marks cancels a pending `D` and leaves a pending `r` active. Going back or changing the format cancels either request.

Starting a download with `D` or the `Download selected` button clears marks. The header counts the entire list, including files already on disk. The progress bar covers only the current run, even under a filter. In the [opening screenshot](#yandex-music-downloader), four of ten jobs have finished, two are active and four are queued.

`processed` counts finished jobs, including errors and files first detected during the run. `saved` counts only newly saved files. Duplicates and unavailable tracks are excluded from the run.

Supported terminals also show the percentage of jobs processed in the current run. Retrying failed tracks starts at 0% for those tracks alone. The terminal indicator clears when the run finishes or you cancel it.

Background alerts are off by default. In the queue, open help with `?` and press `n` to toggle alerts for this TUI session. If your terminal supports notifications and reports that it has lost focus, each finished run sends one summary with counts of newly saved files, existing files and failures. Retries have their own summary. Cancelling or quitting sends no alert.

Status | Meaning
--- | ---
`Ready` | Selectable
`Queued` | Waiting for a slot
`◐ Downloading` | The indicator rotates in sync in the list and details (`i`) through ◐ ◓ ◑ ◒.
`✓ MP3`, `✓ FLAC`, `✓ M4A` | Saved in this format
`On disk` | Target file present. Details show `Already exists`.
`Duplicate` | Repeated track
`Not available` | The track is unavailable. The status stays yellow when selected.
`Error` | Select the row and press `i` to read the error

The queue compares each track with earlier available tracks that passed the duplicate check, in source order. A repeated nonempty track ID always counts as a duplicate. Otherwise, the full title (including the version) and artist names in order must match exactly, and both durations must be known and differ by at most 2 seconds. Unavailable tracks never block an available copy.

The queue compares filenames across all selectable tracks, ignoring case and treating equivalent Unicode spellings alike. For example, an accented letter and the same letter followed by a combining accent match. The original spelling stays intact. If names collide, YAMDL adds the track ID, as in `Artist - Song [123].mp3`, or a position such as `[row-2]` if there is no numeric ID. If another title already uses `[123]` at the same path, YAMDL tries `[123-2]` and so on. Selecting or retrying one version keeps its suffix.

In the list, press `]` to jump to the next error in the current sort order, across all pages. After the last error, the cursor returns to the first. If the filter hides all errors, press `Esc` to clear it.

Press `i` to see the title, artist, status, saved or existing file path, and any download error. When available, the panel also shows the album, year, genre, disc and track number. The number in the heading matches the row in the filtered list.

Details follow the selected track beside the list in wide windows or below it in smaller ones. The queue keeps focus. You can still change pages with `Page Up` / `Page Down`, mark tracks with `Space` and start a download with `D`. Scroll the details with uppercase `K` / `J` and press `i` again to hide them.

In a wide color terminal with enough space, opening details fetches a small track or album cover from the Yandex artwork CDN without sending your OAuth token. The preview stays in memory. If artwork is unavailable, the panel shows text only. `--skip-cover` also disables previews.

For artists, a red warning above the list identifies albums that failed to load. Press `i` for the full list. These albums never enter the queue, so `r` cannot retry them.

### Retry or refresh

Wait for the queue to stop.

- **Failed tracks** — press `r` when you see `retry failed (N)` to retry all failed tracks, including those hidden by the filter. Retries use the current format and directory and preserve marks. If a file check is running, `r` remembers which tracks had errors when you pressed it. The retry includes resolved conflicts, skips files found on disk and leaves new errors for a later retry.
- **Added, moved or deleted files** — press `Shift+R` or select `R Refresh` in Actions to check local files across the queue, including hidden rows. Newly found files show `On disk`. Missing files return to `Ready`. Press `Space` and `D` to download again.
- **Cancelled downloads** — select unfinished tracks again once they return to `Ready`.

<details>
<summary>Retry two failures and refresh a moved file</summary>

![Eight finished tracks and errors on tracks 10 and 13 with retry failed (2)](assets/img_retry_failed.png)

Press `r` once. When both retries succeed, the header shows `10 files` and `0 errors`.

![After pressing r, the header shows 10 files and 0 errors](assets/img_download_complete.png)

After moving one live recording, press `Shift+R`.

![Only the missing recording returns to Ready while the other retains its FLAC check mark](assets/img_refresh_files.png)

</details>

### Keyboard shortcuts

Press `?` for all shortcuts. Scroll with `↑` / `↓` or `Page Up` / `Page Down`. Press `?` or `Esc` to return to the same track or control without clearing your filter or marks. Progress stays visible and `q` still cancels an active download or quits when idle. While typing a filter, `?` and `q` enter text. Apply it with `Enter` to use shortcuts.

<details>
<summary>Queue help during a download</summary>

![Keyboard shortcuts with alerts off and four of ten tracks processed](assets/img_queue_help.png)

</details>

#### Navigation

Key | Action
--- | ---
`↑` / `↓` or `k` / `j` | Move between tracks
`←` / `→` or `Page Up` / `Page Down` | Change pages. `f` also advances
`Home` / `End` | Jump to the first or last track in the filtered list
`]` | In the list, jump to the next error matching the filter. Wrap to the first after the last
`i` | Show or hide track details
`K` / `J` | Scroll details up or down
`/` → `Enter` → `Esc` | Type, apply and clear a title, version or artist filter
`o` | Switch between title order (default) and source order. The cursor moves to the first row of the current page, even under a filter. The bottom hints show the current order
`t` | Show or hide duplicates

#### Selection

To mark tracks (`Space`, `a`), wait until the queue is idle and focus the track list. Press `Esc` to return from the controls.

Key | Action
--- | ---
`Space` | Toggle `✓` on a `Ready` track
`a` | Mark matching `Ready` tracks across pages. Clear those marks if all matches are marked

#### Downloads

Key | Action
--- | ---
`1` / `2` | Choose MP3 / lossless for the next run
`D` | Activate the download button from the list or controls. `Download selected` downloads marked tracks, including hidden ones. With no marks, `Download all` downloads remaining tracks and retries errors regardless of filters
`r` | Retry all failures, including hidden ones
`Shift+R` | Check for new and missing files without downloading

#### Controls

Key | Action
--- | ---
`Tab` / `Shift+Tab` | Switch between list and controls / move to previous control
Arrows or `h`, `j`, `k`, `l` | Navigate controls
`Enter` / `Space` | Activate control
`Esc` | Return focus to list
`b` | Return to the source tab and clear marks when idle
`q` | Cancel active run or quit when idle
`?` | Open or close queue help
`n` | In help only, toggle background alerts for this session
`Ctrl+C` | Cancel any active download and quit the TUI, even while typing a filter

## Command-line downloads

Put flags after `download`. This command requires `--token` on every run, even if the UI saved `token.txt`. In Bash, run the following command, paste your [token](#authentication-token) at the prompt, and press `Enter`.

```bash
read -rs -p 'Yandex Music OAuth token: ' TOKEN
printf '\n'
```

This keeps the token out of shell history. The expanded argument may appear in process listings. Run `unset TOKEN` when finished.

**One album**

```bash
./yamdl download --token "$TOKEN" --link 'https://music.yandex.ru/album/10733135'
```

**Multiple links** — repeat `--link` in order. This batch shares two download slots.

```bash
./yamdl download --token "$TOKEN" \
  --link 'https://music.yandex.ru/album/10733135' \
  --link 'https://music.yandex.ru/artist/170660' \
  --concurrency 2 --format mp3 --download-dir ./downloads
```

**From a file** — use a single `--file PATH` instead of `--link`. Save `links.txt` as UTF-8 with one URL per line.

```text
https://music.yandex.ru/album/10733135
https://music.yandex.ru/artist/170660
```

```bash
./yamdl download --token "$TOKEN" --file links.txt
```

See [Settings](#settings) for shared flags and [JSON Lines](#json-lines) for `--json`.

<details>
<summary>Input checks, duplicates and example output</summary>

- `--file` accepts LF or CRLF and ignores blank lines and surrounding whitespace. Keep lines under 64 KiB without comments, quotes or control characters. Local checks precede network requests. Errors identify physical line numbers without showing contents.
- After one account check, YAMDL parses nonempty `--link` values and resolves sources in order. Failed or empty sources prevent the batch from starting. Errors identify `source N` for multiple links or `--file line N`.
- Artist downloads can continue after individual albums exhaust retries. Check stderr warnings and `Albums not loaded` in the summary.
- All sources share one queue. YAMDL skips unavailable tracks first. Among available tracks, only repeated nonempty IDs count as duplicates. Parallel downloads may finish out of order.
- YAMDL checks for filename collisions across the entire batch using the [same naming rules as the queue](#read-the-queue). A directory at an MP3 destination counts as a failed track in MP3 mode. An existing regular file counts as skipped.

By default, YAMDL writes progress and a summary to stdout.

```text
[downloading] Artist — Track title
[done] Artist — Track title
[downloading] Artist — Another track
[already exists] Artist — Another track
[unavailable] Artist — Restricted track

Finished: 1 downloaded, 2 skipped, 0 failed
Output: ./downloads
```

</details>

## Scripts and AI agents

### JSON Lines

First, [set `TOKEN` and prepare `links.txt`](#command-line-downloads).

`--json` downloads files and writes one object per stdout line. The `event` string identifies each object. Keep stderr separate for warnings and diagnostics.

```bash
./yamdl download --token "$TOKEN" --file links.txt --json > events.jsonl
```

Event | When | Fields
--- | --- | ---
`source` | Once per URL in input order | `source_index`, `tracks` (integers). `tracks` includes skips
`track` | Each status change | `source_index`, `index` (integers), `id`, `status` (strings), `reason` (string for skips only)
`done` | Once at batch end | `downloaded`, `skipped`, `failed`, `albums_not_loaded` (integers), `interrupted` (boolean)

Both indexes start at 1. Repeated URLs get distinct `source_index` values. Blank lines don’t count. Match updates by `index`, the track’s position across the whole batch including skips. Track events can arrive out of order. IDs can repeat, and missing or unsafe IDs become empty strings.

Tracks normally emit `downloading`, then `done`, `error` or `skipped` with reason `exists`. Duplicates and unavailable tracks emit only `skipped` with `duplicate` or `unavailable`.

<details>
<summary>Example stream for the same track URL twice</summary>

```jsonl
{"event":"source","source_index":1,"tracks":1}
{"event":"source","source_index":2,"tracks":1}
{"event":"track","source_index":1,"index":1,"id":"101","status":"downloading"}
{"event":"track","source_index":2,"index":2,"id":"101","status":"skipped","reason":"duplicate"}
{"event":"track","source_index":1,"index":1,"id":"101","status":"done"}
{"event":"done","downloaded":1,"skipped":1,"failed":0,"albums_not_loaded":0,"interrupted":false}
```

</details>

### Exit codes

`download` code | Meaning
--- | ---
`0` | Completed, possibly with failed tracks or skipped albums
`1` | Account, source, directory preparation or JSON output failure
`2` | Invalid arguments, settings, input file or regular file as output directory
`130` | Interrupted before or during a batch

Invalid input, failed preflight or early interruption leaves JSON stdout empty. During preparation, `Ctrl+C` cancels the request. During downloads, press once to stop scheduling and let active downloads finish, twice to cancel active requests. Unix `SIGTERM` behaves likewise. An interrupted batch prints a partial summary. In JSON, partial summaries set `interrupted` to `true` and count only final track statuses.

### Check a batch in a script

Check both the [exit code](#exit-codes) and the final `"event":"done"`. A missing summary means an incomplete run. `"status":"done"` completes one track.

In Bash, `&&` preserves YAMDL failures. `jq -e` accepts skipped tracks and rejects missing summaries, interruptions, failed tracks and unloaded albums.

```bash
./yamdl download --token "$TOKEN" --file links.txt --json > events.jsonl &&
  jq -e 'select(.event == "done") |
    (.interrupted == false and .failed == 0 and .albums_not_loaded == 0)' events.jsonl
```

## Settings

For the UI, `download` and `config`, precedence runs from highest to lowest.

**Flag → environment variable → YAML → default**

Flag | Config key | Environment variable | Default | Accepted values
--- | --- | --- | --- | ---
`--format` | `format` | `YAMDL_FORMAT` | `mp3` | `mp3` or `flac`
`--download-dir` (alias `--output`) | `download_dir` | `YAMDL_DOWNLOAD_DIR` | `./downloads` | Directory path
`--concurrency` | `concurrency` | `YAMDL_CONCURRENCY` | `3` | Integer from 1 to 8. Use `1` for one track at a time.
`--timeout` | `timeout` | `YAMDL_TIMEOUT` | `0` | Seconds per audio file. `0` disables the limit.
`--skip-cover` | `skip_cover` | `YAMDL_SKIP_COVER` | `false` | `true` or `false`
`--proxy` | `proxy` | `YAMDL_PROXY` | none | HTTP, HTTPS, or SOCKS5 URL

YAMDL reads `./yamdl.yaml` if present. Override with `YAMDL_CONFIG` or the higher-priority `--config PATH`. Explicit paths must exist.

```yaml
format: flac
download_dir: ./music
concurrency: 2
timeout: 180
skip_cover: false
```

Save as `yamdl.yaml` and inspect values and sources offline without signing in.

```bash
YAMDL_TIMEOUT=45 ./yamdl config --skip-cover
```

```text
Config file: ./yamdl.yaml (default)

format        flac     config ./yamdl.yaml
download_dir  ./music  config ./yamdl.yaml
concurrency   2        config ./yamdl.yaml
timeout       45       env YAMDL_TIMEOUT
skip_cover    true     flag --skip-cover
proxy         none     default
```

Unknown keys or invalid values cause errors. Empty YAML or environment settings count as unset. Use `--skip-cover=false` to override `true`.

### Proxy

Use `--proxy socks5://127.0.0.1:1080` or `YAMDL_PROXY`. Default ports are HTTP 80, HTTPS 443 and SOCKS5 1080. HTTPS uses system roots without a custom CA option.

Authenticated URLs require both username and password. Prefer private YAML or environment variables to avoid shell history. `yamdl config` masks the password.

`--proxy=` clears YAML and `YAMDL_PROXY` overrides. Standard `HTTP_PROXY` and `HTTPS_PROXY` still apply without an explicit proxy.

## Privacy

The UI and `download` contact Yandex Music to validate your account and fetch metadata, audio and cover art. `yamdl config` works offline.

If you save your token in the UI, YAMDL stores it in plain text in `token.txt`. Keep tokens out of chats, logs, screenshots and version control.

The UI and `download` normally reset `dl_logs.txt` in the working directory. Logs can include track IDs, titles, URLs, paths and request details. With nonempty `DEBUG`, the UI also writes message types to `debug.log`.

Before sharing logs or screenshots, remove personal data and secrets, including proxy credentials. [Report vulnerabilities privately](SECURITY.md) without credentials or private media.

## Troubleshooting

Symptom | What to check
--- | ---
UI rejects `TERM=xterm` | Run `export TERM=xterm-256color` in a compatible terminal and restart YAMDL.
`--token is required` | Only the UI reads `token.txt`. Pass `--token "$TOKEN"` to `download`.
A playlist is missing from My Collection | Check that you signed in to the right account and cleared the title filter. My Playlists excludes system mixes and playlists owned by other users. You can also try the playlist link on Paste URL.
The button says `Download all` | Filtering alone does not limit downloads. Apply the filter with `Enter` and press `a` to mark all matching `Ready` tracks.
Deleted file shows `On disk` | Once idle, press `Shift+R`, mark the track and press `D`.
Exit 0 with missing files | Check `failed`, `albums_not_loaded` and `skipped` reasons in [JSON Lines](#json-lines).

## Development

Build or run from the repository root.

```bash
go build -o yamdl ./cmd/yamdl
./yamdl --version
go run ./cmd/yamdl
```

Local builds report `dev`. Run `go test ./...` for tests or `bash scripts/verify.sh` for full verification. See [Testing](docs/testing.md), [Architecture](docs/architecture.md), and [Contributing](CONTRIBUTING.md).

## Acknowledgments

- [MarshalX/yandex-music-api](https://github.com/MarshalX/yandex-music-api) - Yandex Music API implementation
- [llistochek/yandex-music-downloader](https://github.com/llistochek/yandex-music-downloader) - Yandex Music download utility

## License

[MIT License](LICENSE)
