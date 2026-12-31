package ya

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"ya-music/utils"
	"ya-music/ya/lossless"
	"ya-music/ya/model"
)

// Constants for API endpoints and configuration
const (
	baseURL  = "https://api.music.yandex.net"
	signSalt = "XGRlBW9FXlekgbPrRHuSiA"
)

var ErrTrackAlreadyExists = errors.New("track file already exists")

type losslessTrackDownloader interface {
	GetDownloadInfo(reqCtx utils.RequestLogContext, trackID string, userUID int) (lossless.DownloadInfo, error)
	DownloadAudio(reqCtx utils.RequestLogContext, info lossless.DownloadInfo) ([]byte, error)
}

type m4aTagger interface {
	Write(path string, tags m4aTagInput) error
}

type defaultM4ATagger struct{}

func (defaultM4ATagger) Write(path string, tags m4aTagInput) error {
	return writeM4ATags(path, tags)
}

type trackDownloadFunc func(track model.Track, outputDir string, options DownloadOptions) (string, error)

type Client struct {
	httpClient         *utils.HttpClient
	logger             *utils.DownloadLogger
	losslessDownloader losslessTrackDownloader
	mp3Downloader      trackDownloadFunc
	mp3Tagger          artifactTagger
	m4aTagger          m4aTagger
	userUID            atomic.Int64
}

func NewClient(httpClient *utils.HttpClient) *Client {
	if httpClient == nil {
		httpClient = utils.NewHttpClient()
	}

	return &Client{
		httpClient:         httpClient,
		logger:             httpClient.Logger(),
		losslessDownloader: lossless.NewDownloader(httpClient),
	}
}

// WithContext scopes requests to ctx without canceling other operations.
func (c *Client) WithContext(ctx context.Context) *Client {
	scoped := NewClient(c.httpClient.WithContext(ctx))
	scoped.userUID.Store(c.userUID.Load())
	return scoped
}

func (c *Client) APIUnauthorized() bool {
	return c != nil && c.httpClient != nil && c.httpClient.APIUnauthorized()
}

func (c *Client) SetToken(token string) {
	c.userUID.Store(0)
	c.httpClient.SetToken(token)
}

// Transport lets public artwork requests share proxy settings without API headers.
func (c *Client) Transport() http.RoundTripper {
	if c == nil {
		return nil
	}
	return c.httpClient.Transport()
}

func (c *Client) Logger() *utils.DownloadLogger {
	if c == nil || c.logger == nil {
		return utils.NewDiscardDownloadLogger()
	}

	return c.logger
}

func (c *Client) m4aTags() m4aTagger {
	if c == nil || c.m4aTagger == nil {
		return defaultM4ATagger{}
	}
	return c.m4aTagger
}

func (c *Client) Cancel() {
	if c == nil || c.httpClient == nil {
		return
	}

	c.httpClient.Cancel()
}

func (c *Client) ResetCancel() {
	if c == nil || c.httpClient == nil {
		return
	}

	c.httpClient.ResetCancel()
}

func (c *Client) AccountStatus() (*model.Account, error) {
	endpoint := fmt.Sprintf("%s/account/status", baseURL)

	var data model.AccountStatusResponse
	if err := c.fetchJSON(endpoint, &data, "account status"); err != nil {
		return nil, err
	}

	if uid := data.Result.Account.Uid; uid != 0 {
		c.userUID.Store(int64(uid))
	}

	return &data.Result.Account, nil
}

func (c *Client) TrackInfo(id string) (*model.Track, error) {
	var data model.TracksResponse
	if err := c.fetchJSON(fmt.Sprintf("%s/tracks/%s", baseURL, id), &data, ""); err != nil {
		return nil, err
	}

	if len(data.Result) == 0 {
		return nil, fmt.Errorf("track not found")
	}

	return &data.Result[0], nil
}

func (c *Client) AlbumWithTracks(id string) (*model.Album, error) {
	var data model.AlbumResponse
	if err := c.fetchJSON(fmt.Sprintf("%s/albums/%s/with-tracks", baseURL, id), &data, ""); err != nil {
		return nil, err
	}

	if data.Result.ID.String() == "" && len(data.Result.Volumes) == 0 {
		return nil, fmt.Errorf("album not found")
	}

	return &data.Result, nil
}

const artistAlbumsPageSize = 50

func (c *Client) ArtistDirectAlbums(id string) ([]model.Album, error) {
	var all []model.Album
	for page := 0; page < 1000; page++ {
		endpoint := fmt.Sprintf("%s/artists/%s/direct-albums?page=%d&page-size=%d&sort-by=year",
			baseURL, id, page, artistAlbumsPageSize)

		var data model.ArtistAlbumsResponse
		if err := c.fetchJSON(endpoint, &data, ""); err != nil {
			return nil, err
		}

		pageAlbums := data.Result.Albums
		if len(pageAlbums) == 0 {
			break
		}
		all = append(all, pageAlbums...)

		total := data.Result.Pager.Total
		if total > 0 && len(all) >= total {
			break
		}
		perPage := data.Result.Pager.PerPage
		if perPage == 0 {
			perPage = artistAlbumsPageSize
		}
		if len(pageAlbums) < perPage {
			break
		}
	}
	return all, nil
}

func (c *Client) LikedTracks(uid int) ([]model.CollectionTrack, string, error) {
	var data struct {
		Result struct {
			Library struct {
				PlaylistUUID model.FlexibleID        `json:"playlistUuid"`
				UID          model.FlexibleID        `json:"uid"`
				Tracks       []model.CollectionTrack `json:"tracks"`
				TrackCount   *int                    `json:"trackCount"`
				Total        *int                    `json:"total"`
				HasMore      bool                    `json:"hasMore"`
			} `json:"library"`
			Pager model.Pager `json:"pager"`
		} `json:"result"`
	}
	endpoint := fmt.Sprintf("%s/users/%d/likes/tracks?if-modified-since-revision=0", baseURL, uid)
	if err := c.fetchJSON(endpoint, &data, "liked tracks"); err != nil {
		return nil, "", err
	}
	library := data.Result.Library
	if library.UID != "" && library.UID.String() != strconv.Itoa(uid) {
		return nil, "", errors.New("liked tracks account mismatch")
	}
	n := len(library.Tracks)
	if library.Tracks == nil || library.HasMore || data.Result.Pager.Total > n ||
		(library.TrackCount != nil && *library.TrackCount != n) || (library.Total != nil && *library.Total != n) {
		return nil, "", fmt.Errorf("missing or incomplete liked tracks")
	}
	return library.Tracks, library.PlaylistUUID.String(), nil
}

func (c *Client) Tracks(ids []string) ([]model.CollectionMetadata, error) {
	body, err := c.httpClient.PostAPIForm(baseURL+"/tracks", url.Values{
		"track-ids":      ids,
		"with-positions": {"true"},
	})
	if err != nil {
		return nil, err
	}
	var data struct {
		Result []model.CollectionMetadata `json:"result"`
		Error  *json.RawMessage           `json:"error"`
	}
	if json.Unmarshal(body, &data) != nil || data.Result == nil || data.Error != nil {
		return nil, errors.New("invalid tracks response")
	}
	return data.Result, nil
}

func (c *Client) UserPlaylists(uid int) ([]model.PlaylistSummary, error) {
	var data struct {
		Result []model.PlaylistSummary `json:"result"`
	}
	if err := c.fetchJSON(fmt.Sprintf("%s/users/%d/playlists/list", baseURL, uid), &data, "playlists"); err != nil {
		return nil, err
	}
	if data.Result == nil {
		return nil, fmt.Errorf("missing playlist list")
	}
	return data.Result, nil
}

func userPlaylistURL(username, id string) string {
	return fmt.Sprintf("%s/users/%s/playlists/%s", baseURL, username, id)
}

func playlistUUIDURL(id string) string {
	return fmt.Sprintf("%s/playlist/%s", baseURL, id)
}

var ErrIncompletePlaylist = errors.New("incomplete playlist")

func (c *Client) CollectionPlaylist(uuid, username, kind string) ([]model.CollectionTrack, error) {
	endpoint := userPlaylistURL(username, kind)
	if uuid != "" {
		endpoint = playlistUUIDURL(uuid)
	}
	var data struct {
		Result struct {
			Tracks     []model.CollectionTrack `json:"tracks"`
			TrackCount *int                    `json:"trackCount"`
		} `json:"result"`
	}
	if err := c.fetchJSON(endpoint, &data, "playlist"); err != nil {
		return nil, err
	}
	if n := data.Result.TrackCount; n != nil && *n != len(data.Result.Tracks) {
		return nil, ErrIncompletePlaylist
	}
	return data.Result.Tracks, nil
}

func (c *Client) UsersPlaylist(id string, username string) (*model.Playlist, error) {
	return c.fetchPlaylist(userPlaylistURL(username, id))
}

func (c *Client) PlaylistByUUID(id string) (*model.Playlist, error) {
	return c.fetchPlaylist(playlistUUIDURL(id))
}

func (c *Client) Chart(region string) (*model.Playlist, error) {
	url := fmt.Sprintf("%s/landing3/chart", baseURL)
	if region != "" {
		url = fmt.Sprintf("%s/%s", url, region)
	}

	var data model.ChartResponse
	if err := c.fetchJSON(url, &data, "chart"); err != nil {
		return nil, err
	}

	if data.Result.Chart == nil || len(data.Result.Chart.Tracks) == 0 {
		return nil, fmt.Errorf("chart not found")
	}

	return data.Result.Chart, nil
}

func (c *Client) fetchPlaylist(url string) (*model.Playlist, error) {
	var data model.PlaylistResponse
	if err := c.fetchJSON(url, &data, ""); err != nil {
		return nil, err
	}

	return &data.Result, nil
}

func (c *Client) tracksDownloadInfo(reqCtx utils.RequestLogContext, trackId string) ([]model.DownloadInfo, error) {
	url := fmt.Sprintf("%s/tracks/%s/download-info", baseURL, trackId)

	res, err := c.httpClient.GetWithContext(reqCtx, url)
	if err != nil {
		return nil, err
	}

	var data model.DownloadInfoResponse
	err = parseResponse(res, &data)
	if err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download info parse failed",
			"error", err,
		)
		return nil, err
	}

	c.logRequest(slog.LevelInfo, reqCtx, "download info parsed",
		"options_count", len(data.Result),
	)

	return data.Result, nil
}

func (c *Client) trackDownloadLink(reqCtx utils.RequestLogContext, url string) (string, error) {
	res, err := c.httpClient.GetWithContext(reqCtx, url)
	if err != nil {
		return "", err
	}

	var info model.TrackDownloadInfo
	err = xml.Unmarshal(res, &info)
	if err != nil {
		c.logRequest(slog.LevelError, reqCtx, "download link parse failed",
			"error", err,
		)
		return "", err
	}

	link := buildDirectLink(info)
	c.logRequest(slog.LevelInfo, reqCtx, "download link resolved",
		"download_url", utils.SanitizeURL(link),
	)

	return link, nil
}

func (c *Client) DownloadTrackWithOptions(track model.Track, outputDir string, options DownloadOptions) (string, error) {
	if options.FormatOrDefault() == AudioFormatFLAC {
		filename, err := c.downloadTrackLossless(track, outputDir, options)
		if err == nil || errors.Is(err, ErrTrackAlreadyExists) {
			return filename, err
		}

		c.logTrack(slog.LevelWarn, utils.NewTrackLogContext(track), "lossless fallback started",
			"stage", "lossless_fallback",
			"error", err,
		)
	}

	return c.downloadTrackMP3(track, outputDir, options)
}

func (c *Client) downloadTrackMP3(track model.Track, outputDir string, options DownloadOptions) (string, error) {
	if c.mp3Downloader != nil {
		return c.mp3Downloader(track, outputDir, options)
	}

	trackCtx := utils.NewTrackLogContext(track)
	filename := buildTrackFilename(track, outputDir, options.FilenameSuffix)
	c.logTrack(slog.LevelInfo, trackCtx, "download started",
		"stage", "start",
		"filename", filename,
		"skip_cover", options.SkipCover,
		"format", AudioFormatMP3,
	)

	if result, err := c.precheckDestination(trackCtx, filename); err != nil {
		return result, err
	}

	info, err := c.tracksDownloadInfo(c.requestContext(trackCtx, "download_info", "fetch_download_info"), track.ID.String())
	if err != nil {
		c.logTrackFailure(trackCtx, "download_info", err)
		return "", fmt.Errorf("failed to get download info: %w", err)
	}

	bestBitrate := pickBestBitrate(info)
	if bestBitrate.BitrateInKbps == 0 {
		c.logTrack(slog.LevelError, trackCtx, "failed",
			"stage", "select_bitrate",
			"reason", "no_download_options",
		)
		return "", fmt.Errorf("no download options available")
	}

	c.logTrack(slog.LevelInfo, trackCtx, "download option selected",
		"stage", "select_bitrate",
		"bitrate_kbps", bestBitrate.BitrateInKbps,
		"codec", bestBitrate.Codec,
		"download_info_url", utils.SanitizeURL(bestBitrate.DownloadInfoURL),
	)

	link, err := c.trackDownloadLink(c.requestContext(trackCtx, "download_link", "fetch_direct_link"), bestBitrate.DownloadInfoURL)
	if err != nil {
		c.logTrackFailure(trackCtx, "download_link", err)
		return "", fmt.Errorf("failed to get download link: %w", err)
	}

	result, err := c.publishAudioArtifact(
		track,
		filename,
		options,
		c.mp3ArtifactSpec(),
		func(tempFilename string) (err error) {
			file, err := os.OpenFile(tempFilename, os.O_WRONLY|os.O_TRUNC, 0600)
			if err != nil {
				return fmt.Errorf("open MP3 temp file: %w", err)
			}

			var written int64
			defer func() {
				closeErr := file.Close()
				if closeErr == nil {
					return
				}
				if err == nil {
					err = fmt.Errorf("close MP3 temp file after %d bytes: %w", written, closeErr)
					return
				}
				err = errors.Join(err, closeErr)
			}()

			written, err = c.httpClient.DownloadToWriterWithContext(
				c.requestContext(trackCtx, "download_file", "download_mp3"),
				link,
				file,
			)
			return err
		},
	)
	if err != nil {
		return result.Filename, err
	}
	return result.Filename, nil
}

func (c *Client) downloadTrackLossless(track model.Track, outputDir string, options DownloadOptions) (string, error) {
	trackCtx := utils.NewTrackLogContext(track)
	c.logTrack(slog.LevelInfo, trackCtx, "download started",
		"stage", "start",
		"skip_cover", options.SkipCover,
		"format", AudioFormatFLAC,
	)

	if c.userUID.Load() == 0 {
		if _, err := c.AccountStatus(); err != nil {
			c.logTrackFailure(trackCtx, "account_status", err)
			return "", fmt.Errorf("failed to verify account status: %w", err)
		}
	}

	info, err := c.losslessDownloader.GetDownloadInfo(c.requestContext(trackCtx, "lossless_info", "fetch_lossless_download_info"), track.ID.String(), int(c.userUID.Load()))
	if err != nil {
		c.logTrackFailure(trackCtx, "lossless_info", err)
		return "", fmt.Errorf("failed to get lossless download info: %w", err)
	}

	filename := buildTrackFilenameWithExtension(track, outputDir, losslessExtensionForCodec(info.Codec), options.FilenameSuffix)
	c.logTrack(slog.LevelInfo, trackCtx, "lossless target resolved",
		"stage", "resolve_lossless_target",
		"filename", filename,
		"codec", info.Codec,
	)

	if result, err := c.precheckDestination(trackCtx, filename, "format", AudioFormatFLAC); err != nil {
		return result, err
	}

	c.logTrack(slog.LevelInfo, trackCtx, "download option selected",
		"stage", "select_lossless",
		"bitrate_kbps", info.Bitrate,
		"codec", info.Codec,
		"quality", info.Quality,
	)

	data, err := c.losslessDownloader.DownloadAudio(c.requestContext(trackCtx, "lossless_download", "download_lossless_audio"), info)
	if err != nil {
		c.logTrackFailure(trackCtx, "lossless_download", err,
			"codec", info.Codec,
		)
		return "", fmt.Errorf("failed to download lossless audio: %w", err)
	}

	var spec artifactSpec
	switch strings.ToLower(strings.TrimSpace(info.Codec)) {
	case "flac":
		if !bytes.HasPrefix(data, []byte("fLaC")) {
			err := fmt.Errorf("lossless response is not a flac stream")
			c.logTrackFailure(trackCtx, "lossless_download", err,
				"codec", info.Codec,
			)
			return "", err
		}
		spec = flacArtifactSpec()
	case "flac-mp4":
		spec = c.m4aArtifactSpec()
	default:
		err := fmt.Errorf("%w: codec %q", lossless.ErrNoFLACDownloadInfo, info.Codec)
		c.logTrackFailure(trackCtx, "lossless_download", err,
			"codec", info.Codec,
		)
		return "", err
	}

	result, err := c.publishAudioArtifact(
		track,
		filename,
		options,
		spec,
		func(tempFilename string) error {
			if err := os.WriteFile(tempFilename, data, 0600); err != nil {
				return fmt.Errorf("write lossless temp file: %w", err)
			}
			return nil
		},
	)
	if err != nil {
		return result.Filename, err
	}
	return result.Filename, nil
}

// precheckDestination reports a destination file that already exists. The
// returned error is ErrTrackAlreadyExists with the filename, or a FileExists
// failure; attrs are appended to the skip log entry.
func (c *Client) precheckDestination(trackCtx utils.TrackLogContext, filename string, attrs ...any) (string, error) {
	exists, err := utils.FileExists(filename)
	if err != nil {
		c.logTrackFailure(trackCtx, "precheck", err,
			"filename", filename,
		)
		return "", fmt.Errorf("failed to inspect destination file: %w", err)
	}
	if exists {
		c.logTrack(slog.LevelInfo, trackCtx, "skipped",
			append([]any{"stage", "precheck", "reason", "already_exists", "filename", filename}, attrs...)...)
		return filename, fmt.Errorf("%w: %s", ErrTrackAlreadyExists, filename)
	}
	return "", nil
}

// TrackDestinations lists local targets for the requested quality before any
// network lookup. A fallback MP3 does not satisfy a lossless request.
func TrackDestinations(track model.Track, dir string, options DownloadOptions) []string {
	if options.FormatOrDefault() == AudioFormatFLAC {
		return []string{
			buildTrackFilenameWithExtension(track, dir, ".flac", options.FilenameSuffix),
			buildTrackFilenameWithExtension(track, dir, ".m4a", options.FilenameSuffix),
		}
	}
	return []string{buildTrackFilename(track, dir, options.FilenameSuffix)}
}

func buildTrackFilename(track model.Track, outputDir, filenameSuffix string) string {
	return buildTrackFilenameWithExtension(track, outputDir, ".mp3", filenameSuffix)
}

func buildTrackFilenameWithExtension(track model.Track, outputDir, extension, filenameSuffix string) string {
	if !strings.HasPrefix(extension, ".") {
		extension = "." + extension
	}
	filename := TrackFilenameKey(track)
	if filenameSuffix != "" {
		filename += " " + filenameSuffix
	}
	return filepath.Join(outputDir, filename+extension)
}

// TrackFilenameKey returns the sanitized filename base used for a track's audio files.
func TrackFilenameKey(track model.Track) string {
	return utils.SanitizeFilename(trackFilenameBase(track))
}

func trackFilenameBase(track model.Track) string {
	artist := strings.TrimSpace(track.ArtistsString())
	title := strings.TrimSpace(track.FullTitle())

	switch {
	case artist != "" && title != "":
		return artist + " - " + title
	case title != "":
		return title
	case artist != "":
		return artist
	default:
		return strings.TrimSpace(track.ID.String())
	}
}

// resource labels transport errors only, preserving the existing CLI diagnostics.
func (c *Client) fetchJSON(url string, out any, resource string) error {
	res, err := c.httpClient.Get(url)
	if err != nil {
		if resource != "" {
			return fmt.Errorf("failed to get %s: %w", resource, err)
		}
		return err
	}

	return parseResponse(res, out)
}

func parseResponse(responseBody []byte, response any) error {
	if err := json.Unmarshal(responseBody, response); err != nil {
		return fmt.Errorf("error parsing response: %v", err)
	}

	return nil
}

func buildDirectLink(info model.TrackDownloadInfo) string {
	pathWithoutFirstChar := info.Path[1:]
	signData := signSalt + pathWithoutFirstChar + info.S
	hash := md5.Sum([]byte(signData))
	sign := hex.EncodeToString(hash[:])

	return fmt.Sprintf("https://%s/get-mp3/%s/%s%s",
		info.Host, sign, info.Ts, info.Path)
}

func pickBestBitrate(info []model.DownloadInfo) model.DownloadInfo {
	if len(info) == 0 {
		return model.DownloadInfo{}
	}

	sort.Slice(info, func(i, j int) bool {
		return info[i].BitrateInKbps > info[j].BitrateInKbps
	})

	return info[0]
}

func losslessExtensionForCodec(codec string) string {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "flac-mp4":
		return ".m4a"
	default:
		return ".flac"
	}
}

func (c *Client) requestContext(trackCtx utils.TrackLogContext, stage, operation string) utils.RequestLogContext {
	return utils.RequestLogContext{
		Track:     trackCtx,
		Stage:     stage,
		Operation: operation,
	}
}

func (c *Client) logRequest(level slog.Level, reqCtx utils.RequestLogContext, msg string, args ...any) {
	c.Logger().LogRequest(level, reqCtx, msg, args...)
}

func (c *Client) logTrack(level slog.Level, trackCtx utils.TrackLogContext, msg string, args ...any) {
	c.Logger().LogTrack(level, trackCtx, msg, args...)
}

func (c *Client) logTrackFailure(trackCtx utils.TrackLogContext, stage string, err error, args ...any) {
	attrs := []any{
		"stage", stage,
		"error", err,
	}
	attrs = append(attrs, args...)
	c.logTrack(slog.LevelError, trackCtx, "failed", attrs...)
}
