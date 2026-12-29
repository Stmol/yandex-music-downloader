# Yandex Music Downloader

Download tracks, albums, artist discographies, playlists, and charts from Yandex Music. Pick tracks in the terminal UI or run a batch from the command line. YAMDL is a single Go binary for Windows, macOS, and Linux.

[Quick start](#quick-start) · [Keyboard shortcuts](#keyboard-shortcuts) · [Command-line downloads](#command-line-downloads) · [Scripts and agents](#json-lines) · [Settings](#settings)

<div align="center">
  <img src="assets/img_download_in_progress.png" alt="YAMDL v1.17 downloading two FLAC tracks in source order. Four tracks are queued and four have finished." width="100%" />
  <br />
  <em>Ten selected tracks with <code>--concurrency 2</code>. The other tracks stay ready or are skipped as duplicates.</em>
</div>

⚠️ This is an unofficial application and is not affiliated with Yandex or its services.

## Why?

-   Because I just want to run `app.exe` and get my tracks. No `apt`, no `brew`, no `pip`, and none of that other annoying stuff
-   It's fun to code new things 🤗

## Features

-   Mark tracks across pages, filter by title, and switch between title and playlist order.
-   Download only the selection, retry failed tracks, or check for files you moved or deleted.
-   Combine several links in one batch and skip duplicate tracks across sources.
-   Download up to eight tracks at once. The default is three.
-   Save MP3 by default or request lossless audio with MP3 fallback. Include metadata and optional cover art.
-   Stream progress and a final summary as JSON Lines for scripts and agents.

## Installation

Download the ZIP for your operating system and CPU from [GitHub Releases](https://github.com/Stmol/yandex-music-downloader/releases). Extract it and open a terminal in that directory.

On macOS and Linux, run `chmod +x yamdl` once. On Windows, use `.\yamdl.exe` in PowerShell in place of `./yamdl`. The shell examples below use Bash.

## Quick start

```bash
./yamdl
```

1. Enter your [OAuth token](#authentication-token) when prompted.
2. In Yandex Music, choose **Share → Copy link** on an album or playlist. Paste the link into YAMDL and press `Enter`.
3. Move with `↑` and `↓`. Press `Space` to mark a track, then `s` to download your selection. To download the whole list, press uppercase `D`.
4. Look in `./downloads` under the directory where you started YAMDL.

<details>
<summary>First launch in pictures</summary>

Enter your token and choose whether to save it for the next launch.

![YAMDL token prompt with an empty input field](assets/img_insert_token.png)

![YAMDL asking whether to save the validated token to token.txt](assets/img_save_token.png)

Copy a link in Yandex Music and paste it into the source screen.

<img src="assets/img_copy_link.png" alt="Share and Copy link in Yandex Music" width="350" />

![YAMDL source screen showing supported links and a pasted album URL](assets/img_paste_link.png)

</details>

| Task | Command |
| --- | --- |
| Start the UI with two parallel downloads | `./yamdl --concurrency 2` |
| Check settings without signing in | `./yamdl config` |
| Check the installed version | `./yamdl --version` |
| List options for the UI, batch downloads, or settings | `./yamdl --help`, `./yamdl download --help`, `./yamdl config --help` |

This guide covers v1.17. If your binary lacks a flag, check its help or [build from source](#development). See the [changelog](CHANGELOG.md) for changes by version.

## Authentication Token

You can get a Yandex Music OAuth token with [yandex-oauth-token](https://github.com/Stmol/yandex-oauth-token), a local QR sign-in helper. See also the [yandex-music API documentation](https://yandex-music.readthedocs.io/en/main/token.html).

- **Terminal UI** checks `token.txt` in the working directory. If prompted, paste the token into the masked input and press `Enter`. Choose `Y` to save it as plain text in `token.txt` or `N` to use it for this session. You can leave the prompt empty, but access may be limited to previews or fail.
- **Command line** requires `--token` on every `download` invocation, even if `token.txt` exists. The examples use `"$TOKEN"` as a shell variable. YAMDL only receives it through the flag.

In Bash, run this once and paste your token at the prompt. Press `Enter` to continue.

```bash
read -rs -p 'Yandex Music OAuth token: ' TOKEN
printf '\n'
```

Keep the token out of chat, logs, screenshots, and version control. The prompt keeps it out of shell history, but the expanded command argument can still appear in process listings. Run `unset TOKEN` when finished.

## Supported links

Use a full Yandex Music link in either mode. The table shows paths after `https://music.yandex.ru`. Replace the uppercase parts with values from the copied link.

| Source | Path |
| --- | --- |
| Track | `/album/ALBUM_ID/track/TRACK_ID` |
| Album | `/album/ALBUM_ID` |
| Artist's own albums and singles | `/artist/ARTIST_ID` |
| Playlist | `/playlists/UUID` or `/users/USERNAME/playlists/PLAYLIST_ID` |
| Chart | `/chart` or a regional path such as `/chart/world` |

For individual tracks, include the album part of the link. A short `/track/TRACK_ID` path will fail. Quote URLs in the shell to preserve query parameters.

## Usage Guide

The terminal UI opens one source at a time. For several URLs, use [command-line downloads](#command-line-downloads).

### Keyboard shortcuts

Use these keys in the track list. While typing a filter, press `Enter` to apply it before using letter shortcuts.

| Key | Action |
| --- | --- |
| `↑` / `↓` or `k` / `j` | Move between tracks. |
| `←` / `→` or `Page Up` / `Page Down` | Change pages. `f` also advances one page. |
| `/`, `Enter`, `Esc` | Type a title filter, apply it, then clear it. |
| `Space` | Mark or unmark a `Ready` track. A `✓` appears before its number. |
| `a` | Mark all matching `Ready` tracks across all pages. If all matches are marked, clear those marks. |
| `s` | Download all marked tracks, including hidden ones. With no marks, nothing starts. |
| `D` | Download the whole queue, regardless of marks or filters. |
| `o` | Switch between title order (default) and the original source order. |
| `t` | Show or hide duplicates. |
| `1` / `2` | Choose MP3 or lossless audio for the next run. |
| `r` | Retry all failed tracks, including those hidden by a filter. |
| `Shift+R` | Check saved files and return missing ones to `Ready`. |
| `Tab` / `Shift+Tab` | Switch between the list and controls or move to the previous control. |
| Arrow keys or `h`, `j`, `k`, `l` | Move between controls. Press `Enter` or `Space` to activate a control and `Esc` to focus the list. |
| `b` | Go back to the link prompt and clear the current selection. |
| `?` | Show or hide more help. Shortcut hints wrap in narrow terminals. |
| `q` | Cancel an active run or quit when idle. |

### Download a selection

This example uses a playlist of fictional tracks. Start with no marks, press `o` once to switch from title to source order, then `2` for FLAC. To find live versions, press `/`, type `live`, press `Enter`, then `a`. The title filter uses fuzzy matching, so review the matches and press `Space` to unmark unwanted tracks.

![Both matching Live tracks marked with a check before the track number](assets/img_filtered_tracks.png)

Press `Esc` to clear the filter. Both tracks stay marked. We marked eight more tracks with `Space` for a total of ten. Check the selected count in the header, then press `s`.

![Ten tracks marked in the full list, with By source and FLAC selected](assets/img_ready_to_download.png)

Filtering, hiding duplicates, and changing the sort order preserve your marks. The next run uses the displayed order. Changing the order while downloading leaves the active queue intact.

### Read the queue

Starting a download with `s` or `D` clears the marks. In the [opening screenshot](#yandex-music-downloader), four of the ten selected tracks have finished, two are downloading, and four show `Queued`. The progress bar covers just those ten tracks.

| Status | Meaning |
| --- | --- |
| `Ready` | Available to select. |
| `Queued` | Waiting for a download slot in this run. |
| `● Downloading...` | Download in progress. |
| `✓ MP3`, `✓ FLAC`, `✓ M4A` | Saved in the indicated format. |
| `Already Exists` | The target file was already present. |
| `Duplicate`, `Not Available` | Skipped because the track repeats or is unavailable. |
| `Error` | Download failed. Select the row to see the error. |

For an artist, a red warning above the list identifies albums that failed to load. Those albums never enter the queue, so `r` cannot retry them.

After the run stops, choose the action that matches the problem.

- **Failed download** — press `r` when `retry failed (N)` appears. YAMDL uses the current format and directory, keeping other marks and results.
- **Moved or deleted file** — press `Shift+R`. YAMDL checks the paths of completed and `Already Exists` tracks, even under a filter. This local check starts no downloads. Mark the missing tracks with `Space` and press `s`.
- **Cancelled run** — unfinished tracks return to `Ready`. Select them again to restart.

<details>
<summary>Retry two failed tracks with <code>r</code></summary>

Eight of the ten selected tracks finished. Move to a failed row to see the error above the list.

![Tracks 10 and 13 show Error and the shortcut bar offers retry failed (2)](assets/img_retry_failed.png)

Press `r` once. When both retries succeed, the header shows `10 done` and `0 errors`.

![All ten selected tracks saved as FLAC after retrying the two failures](assets/img_download_complete.png)

</details>

<details>
<summary>Check for missing files with <code>Shift+R</code></summary>

Here we moved one of the two live recordings out of the download directory and pressed `Shift+R`. Only the missing track returned to `Ready`. Press `Space` on that row and then `s` to download it again.

![The filtered list after refreshing files. The first live recording is Ready and the second still shows a FLAC check mark.](assets/img_refresh_files.png)

</details>

## Command-Line Downloads

Use `download` for unattended runs. Set the [token variable](#authentication-token) first. Put all flags after the subcommand.

```bash
./yamdl download --token "$TOKEN" --link 'https://music.yandex.ru/album/10733135'
```

Repeat `--link` to combine sources in one batch. This example allows two simultaneous track downloads across the batch.

```bash
./yamdl download --token "$TOKEN" \
  --link 'https://music.yandex.ru/album/10733135' \
  --link 'https://music.yandex.ru/artist/170660' \
  --concurrency 2 --format mp3 --download-dir ./downloads
```

For a longer list, save one URL per line in `links.txt`.

```text
https://music.yandex.ru/album/10733135
https://music.yandex.ru/artist/170660
```

```bash
./yamdl download --token "$TOKEN" --file links.txt
```

| Download-only flag | Usage |
| --- | --- |
| `--token TOKEN` | Required OAuth token. |
| `--link URL` | Repeat once per source, in the order you want them processed. |
| `--file PATH` | Use one UTF-8 file instead of `--link`. LF and CRLF work. Blank lines and surrounding whitespace are ignored. |
| `--json` | Write [JSON Lines](#json-lines) to stdout. |

See [Settings](#settings) for shared flags. Choose either one or more `--link` flags or a single `--file`. YAMDL checks file entries locally before any network request. Keep each line under 64 KiB and leave out comments, quotes, and control characters. Errors identify the physical line number without printing its contents.

YAMDL validates the account once, then resolves the sources in input order. It parses nonempty `--link` values during this step, after account validation. If a source fails or contains no tracks, the command stops before downloading anything. The error identifies the source by position (`source N`) for multiple `--link` flags or by line number (`--file line N`) for a file.

For an artist, individual albums can fail after retries while the rest of the discography downloads. Look for a warning on stderr and `Albums not loaded` in the summary.

Tracks from all sources share one queue. YAMDL skips unavailable tracks as `unavailable` before checking IDs. Among available tracks, only repeated nonempty IDs count as duplicates. Parallel downloads may finish out of order. By default, stdout contains a line for each update followed by a summary.

```text
[downloading] Artist — Track title
[done] Artist — Track title
[downloading] Artist — Another track
[already exists] Artist — Another track
[unavailable] Artist — Restricted track

Finished: 1 downloaded, 2 skipped, 0 failed
Output: ./downloads
```

### Exit codes

| `download` exit code | Meaning |
| --- | --- |
| `0` | Batch completed. Check the summary for failed tracks and skipped albums. |
| `1` | Run failed, for example during account validation, source resolution, directory preparation, or JSON output. |
| `2` | Invalid arguments, settings, or input file. An output path pointing to a regular file also returns `2`. |
| `130` | Interrupted before or during a batch. |

During a batch, press `Ctrl+C` once to stop scheduling new work and let active downloads finish. Press it again to cancel active requests. The command prints a partial summary. During source preparation the first interrupt cancels the request before a batch summary exists. On Unix, `SIGTERM` follows the same rules.

### JSON Lines

For scripts and agents, use `download --json`. Read one JSON object per line from stdout. Keep stderr separate for diagnostics and warnings. The command still downloads the files. To inspect settings without downloading, use [`yamdl config`](#settings).

```bash
./yamdl download --token "$TOKEN" --file links.txt --json > events.jsonl
```

| `event` | Fields |
| --- | --- |
| `source` | `source_index` (integer starting at 1) and `tracks` (integer count including skips). |
| `track` | `source_index` and `index` (1-based integers), `id` (string, empty if missing or unsafe), `status` (string), and `reason` (string, only for skips). |
| `done` | `downloaded`, `skipped`, `failed`, and `albums_not_loaded` (integer counts), plus `interrupted` (boolean). |

For example, passing the same single-track URL twice can produce this stream.

```jsonl
{"event":"source","source_index":1,"tracks":1}
{"event":"source","source_index":2,"tracks":1}
{"event":"track","source_index":1,"index":1,"id":"101","status":"downloading"}
{"event":"track","source_index":2,"index":2,"id":"101","status":"skipped","reason":"duplicate"}
{"event":"track","source_index":1,"index":1,"id":"101","status":"done"}
{"event":"done","downloaded":1,"skipped":1,"failed":0,"albums_not_loaded":0,"interrupted":false}
```

1. Read one `source` event per URL in input order. Repeated URLs get separate `source_index` values. Blank lines in a file do not count.
2. Match updates by `index`, the position across the whole batch including skipped tracks. IDs can repeat and events can arrive out of order.
3. A track normally emits `downloading` followed by `done`, `error`, or `skipped` with reason `exists`. A `duplicate` or `unavailable` track emits only `skipped` with that reason.
4. Look for one final `"event":"done"` and check the [exit code](#exit-codes). A track with `"status":"done"` only completes one track. If the batch summary is missing, treat the run as incomplete.

Invalid input, a failed preflight, or an interruption before the batch starts leaves JSON stdout empty. An interrupted batch reports `"interrupted":true` and counts only tracks with a final status.

### Check a batch in a script

The following Bash example uses `jq` to accept skipped tracks and reject failed downloads, skipped albums, and interruptions. The `&&` preserves a nonzero YAMDL exit code. If the command succeeds but the summary is missing or fails the check, `jq -e` returns a nonzero status.

```bash
./yamdl download --token "$TOKEN" --file links.txt --json > events.jsonl &&
  jq -e 'select(.event == "done") |
    (.interrupted == false and .failed == 0 and .albums_not_loaded == 0)' events.jsonl
```

## Settings

The UI, `download`, and `config` accept the same settings. For each value, a **flag** overrides the **environment variable**, which overrides the **YAML file**, which overrides the **default**.

| Flag | Config key | Environment variable | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--format` | `format` | `YAMDL_FORMAT` | `mp3` | `mp3` or `flac` |
| `--download-dir` (alias `--output`) | `download_dir` | `YAMDL_DOWNLOAD_DIR` | `./downloads` | Directory path |
| `--concurrency` | `concurrency` | `YAMDL_CONCURRENCY` | `3` | Integer from 1 to 8. Use `1` for one track at a time. |
| `--timeout` | `timeout` | `YAMDL_TIMEOUT` | `0` | Seconds per audio file. `0` disables the limit. |
| `--skip-cover` | `skip_cover` | `YAMDL_SKIP_COVER` | `false` | `true` or `false` |
| `--proxy` | `proxy` | `YAMDL_PROXY` | none | HTTP, HTTPS, or SOCKS5 URL |

YAMDL reads `./yamdl.yaml` from the working directory if present. Set `YAMDL_CONFIG` or pass `--config PATH` to choose another file. The flag takes priority. An explicit path must exist.

```yaml
format: flac
download_dir: ./music
concurrency: 2
timeout: 180
skip_cover: false
```

Save the example as `yamdl.yaml`. Check the effective settings and their sources without signing in or contacting Yandex Music.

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

Unknown keys and invalid values produce an error. Empty settings in the file or environment count as unset. Use `--skip-cover=false` to override a saved `true` value.

### Proxy

Use `--proxy socks5://127.0.0.1:1080` or set `YAMDL_PROXY`. Default ports are 80 for HTTP, 443 for HTTPS, and 1080 for SOCKS5. For authentication, include both a username and password in the proxy URL. Keep credentials out of command history by using a private config file or environment variable. `yamdl config` masks the proxy password.

HTTPS proxies use the system root certificates. There is no separate custom CA option. Use `--proxy=` to clear a proxy from YAML or `YAMDL_PROXY`. Without an explicit proxy, the standard `HTTP_PROXY` and `HTTPS_PROXY` environment variables still apply.

## Audio files

YAMDL creates the output directory if needed. Relative paths start in the working directory.

- **MP3** is the default. With `--format flac`, YAMDL requests lossless audio. The service may return FLAC or M4A. If lossless download fails, YAMDL tries the best available MP3.
- **Tags** include title, artist, album, and source information. MP3 and FLAC files appear only after successful tagging. A FLAC tagging failure also triggers MP3 fallback. For valid native M4A files, tagging is best effort. A metadata warning can accompany a saved file.
- **Cover art** is embedded when available. Cover failures do not block downloads. Use `--skip-cover` to skip fetching artwork and keep text tags.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The UI refuses to start with `TERM=xterm` | Run `export TERM=xterm-256color` in a compatible terminal and start YAMDL again. |
| `--token is required` despite a saved token | Only the UI reads `token.txt`. Pass `--token "$TOKEN"` to `download`. |
| `s` does nothing | Finish typing the filter with `Enter`, focus the list, and mark at least one `Ready` track. |
| A deleted file still shows `Already Exists` | Wait for the queue to stop, press `Shift+R`, then mark the track and press `s`. |
| A batch exited successfully but files are missing | Check `failed`, `albums_not_loaded`, and each `skipped` reason in the [JSON stream](#json-lines). |

## Development

From the repository root, build a local binary or run the application directly.

```bash
go build -o yamdl ./cmd/yamdl
./yamdl --version
go run ./cmd/yamdl
```

A plain local build reports `dev`. Run `go test ./...` for the Go tests or `bash scripts/verify.sh` for the full verification suite. See [Testing](docs/testing.md), [Architecture](docs/architecture.md), and [Contributing](CONTRIBUTING.md).

## Acknowledgments

-   [MarshalX/yandex-music-api](https://github.com/MarshalX/yandex-music-api) - Yandex Music API implementation
-   [llistochek/yandex-music-downloader](https://github.com/llistochek/yandex-music-downloader) - Yandex Music download utility

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE).
