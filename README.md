# Yandex Music Downloader

A TUI application for downloading tracks from the Yandex Music streaming service.

<div align="center">
  <img src="assets/img_download_in_progress.png" title="tracks downloading" alt="tracks downloading" width="100%" />
</div>

⚠️  This is an unofficial application and is not affiliated with Yandex or its services.

## Why?

-   Because I just want to run `app.exe` and get my tracks. No `apt`, no `brew`, no `pip`, and none of that other annoying stuff
-   It's fun to code new things 🤗

## Features

-   Modern graphical user interface
-   _Blazingly fast, powered by the Go programming language_
-   Download individual tracks, albums, artist discographies, and playlists in MP3 format by default
-   Download Yandex Music chart playlists, including region-specific charts
-   Optional lossless downloads with automatic fallback to the best available MP3
-   Add metadata tags and embedded cover art to downloaded MP3, FLAC, and M4A files
-   Duplicate detection in playlists
-   Concurrent file downloads

## Installation

-   Download the latest release from [GitHub](https://github.com/Stmol/yandex-music-downloader/releases)
-   Select the appropriate binary for your operating system
-   Extract the archive to any directory you prefer
-   For Linux and macOS, make the binary executable: `chmod +x yamdl`
-   Launch the application from the terminal: `./yamdl`
-   Check the installed binary version: `./yamdl --version`
-   Optional: set a download timeout in seconds: `./yamdl --timeout 180`
-   Optional: skip cover download and embedding to save time and traffic: `./yamdl --skip-cover=true`
-   Optional: keep settings such as the download directory or the audio format in `yamdl.yaml` or in `YAMDL_*` environment variables, for example `export YAMDL_DOWNLOAD_DIR="/path/to/music"`; see [Settings](#settings)

## Development

Run the application from the command package:

```bash
go run ./cmd/yamdl
go build ./cmd/yamdl
bash scripts/verify.sh
```

Run the complete test suite with:

```bash
go test ./...
```

## Command-Line Downloads

Use the `download` subcommand to fetch a track, album, artist discography, playlist, or chart without opening the terminal UI:

```bash
./yamdl download \
  --token TOKEN \
  --link https://music.yandex.ru/album/10733135 \
  --format mp3 \
  --download-dir ./downloads
```

Repeat `--link` to download several sources in one batch:

```bash
./yamdl download --token TOKEN \
  --link https://music.yandex.ru/album/10733135 \
  --link https://music.yandex.ru/artist/170660
```

For a longer list, save one URL per line in a local UTF-8 file and pass it with `--file`:

```bash
./yamdl download --token TOKEN --file links.txt
```

Choose either one or more `--link` flags or a single `--file`. Missing or mixed inputs, an empty `--link`, or an unreadable, empty, or invalid list file cause exit code 2 before any network request.

YAMDL checks the account once and loads the sources in order before downloading any tracks. If a source fails or contains no tracks, the command exits with code 1 and identifies the source by its position in a list of flags or its original line number in the file. Repeated track IDs across sources count as duplicates in the same summary.

Available options:

- `--token <token>` is required. Provide your Yandex Music OAuth token.
- `--link <url>` provides a Yandex Music track, album, artist, playlist, or chart URL. For an artist, an album that cannot be loaded after several retries is skipped with a warning on stderr, and the summary shows `Albums not loaded: N`.
- `--json` streams [JSON Lines](#json-lines) for all input sources.
- `--file <path>` reads the same URLs from a UTF-8 file with LF or CRLF line endings. YAMDL trims surrounding whitespace and ignores blank lines.
- `--proxy <url>` optionally routes all connections through an HTTP, HTTPS, or SOCKS5 proxy, for example `--proxy socks5://127.0.0.1:1080`. Supported forms are `http://[user:password@]host[:port]`, `https://[user:password@]host[:port]`, and `socks5://[user:password@]host[:port]`; an omitted port defaults to 80, 443, and 1080 respectively. An invalid value makes the command exit with code 2 before any request is sent. Note that credentials passed as a command-line argument are visible in `ps` output and your shell history. HTTPS proxies are verified against the system root CAs; proxies using a custom CA are not supported. To keep credentials out of the command line, set the proxy with `YAMDL_PROXY` or in the config file instead. When no proxy is set by any of these sources, the standard `HTTP_PROXY`/`HTTPS_PROXY` environment variables are honored.
- `--format <mp3|flac>` selects MP3 or lossless download; MP3 is the default.
- `--download-dir <directory>` selects the destination directory; `./downloads` is the default. `--output` is an alias kept for compatibility.
- `--concurrency <number>` limits simultaneous track downloads to an integer from 1 to 8. The default is 3. Use `1` to download one track at a time.
- `--timeout <seconds>` limits the download time for each audio file. Use `0`, the default, to disable the limit.
- `--skip-cover` skips downloading and embedding cover art. Text metadata is still written. Use `--skip-cover=false` to turn it off when it is enabled elsewhere.
- `--config <file>` reads settings from another config file.

`--proxy`, `--format`, `--download-dir`, `--concurrency`, `--timeout`, and `--skip-cover` are settings: they also work in the terminal UI and can come from the config file or environment variables, see [Settings](#settings). `--token`, `--link`, `--file`, and `--json` are given on the command line only.

By default, each track event is appended to stdout as it happens. A track first prints `[downloading] Artist — Track title`, then a final line such as `[done] Artist — Track title` or `[already exists] Artist — Track title`. Previous lines are never cleared or overwritten. Press `Ctrl+C` to stop scheduling remaining tracks: in-flight downloads can still finish. Press `Ctrl+C` again to force-cancel their active HTTP requests. The command then prints `Interrupted: remaining tracks stayed queued` followed by the partial summary and exits with code 130.

```text
[downloading] Artist — Track title
[done] Artist — Track title
[already exists] Artist — Another track
[unavailable] Artist — Restricted track

Finished: 1 downloaded, 2 skipped, 0 failed
Output: ./downloads
```

### JSON Lines

Use `yamdl download --json --token TOKEN --link URL` to read one JSON object per line from stdout as events arrive. Diagnostics and warnings go to stderr. The string field `event` identifies the object.

| Event | Fields |
| --- | --- |
| `source` | `source_index` (integer, starting at 1) and `tracks` (integer count including skips) |
| `track` | `source_index` and `index` (1-based integers), `id` (string, empty if missing or unsafe), `status` (string) and, for skips only, `reason` (string) |
| `done` | `downloaded`, `skipped`, `failed` and `albums_not_loaded` (integer counts), `interrupted` (boolean) |

Repeat `--link` or use `--file links.txt` to process multiple URLs. The stream starts with one `source` event per URL in input order. Repeated URLs get distinct `source_index` values. Blank lines in a file do not count.

Match track events by `index` because downloads can finish out of order. The index counts across the whole batch, including skipped tracks. For example, if two sources contain [A, B] and [B, C], the second B has `source_index` 2, `index` 3 and reason `duplicate`.

A track normally emits `downloading` followed by `done`, `skipped` (reason `exists`) or `error`. A `duplicate` or `unavailable` track emits only `skipped` with that reason.

```jsonl
{"event":"source","source_index":1,"tracks":1}
{"event":"track","source_index":1,"index":1,"id":"101","status":"downloading"}
{"event":"track","source_index":1,"index":1,"id":"101","status":"done"}
{"event":"done","downloaded":1,"skipped":0,"failed":0,"albums_not_loaded":0,"interrupted":false}
```

Invalid arguments (exit 2), source preparation failures (exit 1) and interruptions before the batch starts (exit 130) leave stdout empty. Once the batch starts, a single `done` event counts only tracks with a final status. A completed batch exits with 0 even if individual tracks failed. An interrupted batch reports `"interrupted":true` and exits with 130.

## Settings

Every setting can be set in four places. When a setting is set in several of them, the one higher in this list wins:

1. a command-line flag, such as `--format flac`;
2. an environment variable, such as `YAMDL_FORMAT=flac`;
3. the config file, such as `format: flac`;
4. the built-in default.

The rule is the same for every setting and for both the terminal UI and `yamdl download`, and the same flags work in both. The names follow from the config key: `snake_case` in the file, `YAMDL_` plus upper case in the environment, and `--kebab-case` on the command line.

| Setting | Config key | Environment variable | Flag | Default |
|---|---|---|---|---|
| Audio format, `mp3` or `flac` | `format` | `YAMDL_FORMAT` | `--format` | `mp3` |
| Download directory | `download_dir` | `YAMDL_DOWNLOAD_DIR` | `--download-dir` (alias `--output`) | `./downloads` |
| Simultaneous track downloads (1 to 8) | `concurrency` | `YAMDL_CONCURRENCY` | `--concurrency` | `3` |
| Download timeout for each audio file, in seconds; `0` disables it | `timeout` | `YAMDL_TIMEOUT` | `--timeout` | `0` |
| Skip downloading and embedding cover art | `skip_cover` | `YAMDL_SKIP_COVER` | `--skip-cover` | `false` |
| Proxy URL | `proxy` | `YAMDL_PROXY` | `--proxy` | none |

The config file is `yamdl.yaml` in the working directory when it exists. Pass `--config <file>` or set `YAMDL_CONFIG` to read another file; a missing file at such an explicit path is an error. The file is YAML with one key per setting:

```yaml
format: flac
download_dir: /path/to/music
concurrency: 2
timeout: 180
skip_cover: false
proxy: socks5://user:password@127.0.0.1:1080
```

- An unknown key is an error, so a misspelled setting is not silently ignored.
- Boolean settings accept `true` and `false` and can be turned off by a higher source, for example `--skip-cover=false` or `YAMDL_SKIP_COVER=false` over `skip_cover: true` in the file.
- An empty value in the file or the environment counts as not set. An empty `--proxy=` turns off a proxy set in the file or the environment.
- An invalid value stops the command with exit code 2 and names where it came from, for example ``invalid YAMDL_FORMAT value: must be mp3 or flac`` or ``invalid timeout value in ./yamdl.yaml: must be a whole number of seconds``.

`yamdl config` prints the effective settings and where each value comes from, without contacting Yandex Music. It accepts the same flags, so you can check what a command would use. The proxy password is masked:

```text
$ YAMDL_TIMEOUT=45 ./yamdl config --skip-cover
Config file: ./yamdl.yaml (default)

format        flac                              config ./yamdl.yaml
download_dir  /path/to/music                    config ./yamdl.yaml
concurrency   2                                 config ./yamdl.yaml
timeout       45                                env YAMDL_TIMEOUT
skip_cover    true                              flag --skip-cover
proxy         socks5://user:***@127.0.0.1:1080  config ./yamdl.yaml
```

## Authentication Token

An OAuth token is required for accessing certain tracks and playlists.

🔐 Without a token, you will be able to download only 30 seconds of each track.

You can obtain a Yandex Music OAuth token using **[yandex-oauth-token](https://github.com/Stmol/yandex-oauth-token)**, a local helper that signs you in via QR and exchanges the session into a Music token. Run it on your machine, then paste the token into this app.

For alternative ways to get a token, see the [yandex-music API documentation](https://yandex-music.readthedocs.io/en/main/token.html).

## Usage Guide

### 1. Token Authentication

-   On the first launch, you'll be prompted to enter your [authentication token](#authentication-token)
-   You may proceed without a token by pressing `Enter`, but this may result in errors while downloading

![token input](assets/img_insert_token.png)

### 2. Token Persistence

-   After entering the token, you'll have the option to save it to `token.txt` in the application directory
-   This eliminates the need to re-enter the token on subsequent launches

![save token](assets/img_save_token.png)

### 3. Copy Track Link

-   Navigate to the Yandex Music web interface and select `Share` -> `Copy link` for any track, album, artist, or playlist
-   Artist pages such as `https://music.yandex.ru/artist/170660` download the artist's own albums and singles (not compilation appearances). An album that cannot be loaded after several retries is skipped, and the download screen lists it in red above the track list
-   Chart pages such as `https://music.yandex.ru/chart` and `https://music.yandex.ru/chart/world` can also be pasted directly
-   This will copy the URL to your clipboard

<div align="center">
 <img src="assets/img_copy_link.png" title="copy link" alt="copy link" width="350" />
</div>

### 4. Paste Link

-   Press `<Ctrl+V>`/`<Cmd+V>` to paste the link into the application

![paste link](assets/img_paste_link.png)

### 5. Download Preparation

-   Upon valid URL input, the next screen displays a track listing with status indicators
-   In the track list, press `<Space>` to mark or unmark a `Ready` track. A check mark (`✓`) appears before each marked track number. The header counts all marked tracks, including those on other pages or hidden by a filter.
-   Press `<o>` outside filter input to switch between title order (default) and the order returned by the source. The cursor and marks stay on the same tracks. The next download starts tracks in the chosen order. A running download keeps its queue, and parallel downloads may finish in a different order.
-   Press `</>` to type a filter, `<Enter>` to apply it, and `<Esc>` to clear it. Press `<t>` to hide or show duplicates. Filtering and hiding duplicates keep your marks.
-   Press `<a>` in the list to mark every matching `Ready` track across all pages. If all matching `Ready` tracks are already marked, it unmarks them. Marks outside the filter stay intact. With no filter, this applies to all `Ready` tracks.
-   Use the action bar to choose a format for all tracks and run actions from one place
-   Press `<Tab>` to move between the track list and controls; use arrow keys or `<H>`/`<J>`/`<K>`/`<L>` to move inside controls, `<Esc>` or `<Tab>` to return to the track list, and `<Enter>`/`<Space>` to select the focused control; press uppercase `<D>` to start `Download all` directly
-   Press `<1>` or `<2>` to select MP3 or FLAC, `<b>` to go back, `<q>` to quit or cancel an active download, and `<?>` to toggle expanded command help
-   Shortcut hints wrap to fit the terminal. Each key stays with its description.
-   Format selection applies to the whole current queue; individual tracks still fall back to MP3 when lossless is unavailable
-   Depending on the source returned by Yandex Music, a lossless track may be saved as either `FLAC` or `M4A`
-   Supported source URLs include tracks, albums, artists, playlists, and Yandex Music charts
-   If FLAC is unavailable or cannot be downloaded, the app automatically falls back to the best available MP3
-   Downloads are saved to `./downloads` in the application's working directory, or to the download directory from the [settings](#settings)
-   Track status indicators:

```
    Ready - Track is available to select
    Queued - Track is waiting for a download slot in the current run
    ● Downloading... - Download in progress
    Error - Download failed
    Already Exists - File exists in target directory
    Duplicate - Duplicate track in current playlist
    Not Available - Track unavailable (likely due to licensing restrictions)
    ✓ MP3 - Download completed as MP3, including MP3 fallback from FLAC mode
    ✓ FLAC - Download completed as lossless FLAC
    ✓ M4A - Download completed as lossless M4A
```

![tracks list](assets/img_ready_to_download.png)

### 6. Download Process

-   In the list, press `<s>` to download only marked tracks. An empty selection does nothing. The progress bar covers only the tracks in this run.
-   Press uppercase `<D>` to download the whole queue regardless of marks or filters, or focus `Download all` in the action bar and press `<Enter>` or `<Space>`
-   Starting a download with `<s>` or `Download all` clears the marks. Tracks waiting to start show `Queued` until a slot opens. Going back to choose another source also clears the marks.
-   When a run ends with errors, `r retry failed (N)` shows how many tracks you can retry. Press `<r>` outside the filter input to retry all failed tracks, including those hidden by the filter. Retries use the current format and output directory and preserve marks and other results.
-   If you move or delete files, press `<Shift+R>` while the queue is idle and the filter input is closed. YAMDL checks the saved paths of downloaded and `Already Exists` tracks, including rows hidden by a filter. Missing files return to `Ready`. Mark them with `<Space>` and press `<s>` to download them again. Refreshing alone makes no network requests and starts no downloads.
-   Track statuses update in real-time
-   Completed tracks show the actual saved format in the status column, for example `✓ FLAC`, `✓ M4A`, or `✓ MP3`
-   If you stop an active queue, interrupted tracks are returned to `Ready` so you can restart the download cleanly
-   If needed, you can relaunch the app with `--timeout <seconds>` to limit how long a single file download may take
-   By default, each MP3, FLAC, or M4A file is tagged with title, artist, album metadata, and Yandex track URL/source metadata. Cover art is optional: when available it is embedded during tagging and the temporary cover file is removed after download
-   MP3 and FLAC of that format are published only after tags are written successfully. If tagging fails, that format is not left in the download folder; in lossless mode a FLAC tagging failure still falls back to MP3
-   M4A tagging covers native MP4/M4A containers only. The downloader creates the required M4A metadata structure even when Yandex Music returns a valid file without initial tags; damaged M4A files are not repaired. M4A is published even when optional metadata writing fails—the CLI logs a warning and the audio file is still saved
-   If cover downloads are slow or expensive, relaunch with `--skip-cover=true`; text tags will still be written

![downloading](assets/img_download_in_progress.png)

### 7. Completion

-   The progress bar fills completely upon download completion
-   Downloaded tracks are available in the `./downloads` directory, or in the download directory from the [settings](#settings)
-   A track is marked as completed after the audio file is saved. For MP3 and FLAC of that format, tagging must succeed before the file appears in the destination directory; in lossless mode a FLAC tagging failure still falls back to MP3. For M4A, metadata is best-effort and tagging failures do not block delivery. Cover download failures are ignored so they do not block the track

![download complete](assets/img_download_complete.png)

## Troubleshooting

-   If the app reports `TERM=xterm`, run `export TERM=xterm-256color` and start it again; plain `xterm` cannot reliably render the colors, selected row, and focused controls
-   If downloads fail, press `<r>` after the run ends to retry only the failures. Press `<q>` during a retry to cancel it. Interrupted tracks return to `Ready`.
-   For persistent errors, try using your personal [authentication token](#authentication-token)
-   In lossless mode, a completed `✓ MP3` status means the app successfully used the MP3 fallback for that track
-   A completed `✓ M4A` status means Yandex Music returned the lossless track in an M4A container
-   You are welcome to open an issue or send a PR

## Acknowledgments

-   [MarshalX/yandex-music-api](https://github.com/MarshalX/yandex-music-api) - Yandex Music API implementation
-   [llistochek/yandex-music-downloader](https://github.com/llistochek/yandex-music-downloader) - Yandex Music download utility

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE).
