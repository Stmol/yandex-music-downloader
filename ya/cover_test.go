package ya

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"ya-music/utils"
	"ya-music/ya/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildCoverURLUsesTrackCover(t *testing.T) {
	track := model.Track{
		CoverURI: "avatars.yandex.net/get-music-content/123/%%",
	}

	assert.Equal(t, "https://avatars.yandex.net/get-music-content/123/400x400", buildCoverURL(track))
}

func TestBuildCoverURLFallsBackToAlbumCover(t *testing.T) {
	track := model.Track{
		Albums: []model.Album{
			{CoverURI: "avatars.yandex.net/get-music-content/album/%%"},
		},
	}

	assert.Equal(t, "https://avatars.yandex.net/get-music-content/album/400x400", buildCoverURL(track))
}

func TestBuildCoverURLPreservesAbsoluteURL(t *testing.T) {
	track := model.Track{
		CoverURI: "https://example.test/cover/%%",
	}

	assert.Equal(t, "https://example.test/cover/400x400", buildCoverURL(track))
}

func TestBuildCoverURLReturnsEmptyWithoutCover(t *testing.T) {
	assert.Empty(t, buildCoverURL(model.Track{}))
}

// downloadCover runs startCoverDownload for a track with the given cover
// download handler and options, and returns the cover download result. A nil
// handler leaves the track pointing at example.test without a local server.
func downloadCover(t *testing.T, title string, handler http.HandlerFunc, options DownloadOptions, prepare func(audioPath string)) coverDownloadResult {
	t.Helper()

	audioPath := filepath.Join(t.TempDir(), "track.mp3")
	if prepare != nil {
		prepare(audioPath)
	}

	track := model.Track{ID: model.FlexibleID("1"), Title: title, CoverURI: "https://example.test/%%"}
	if handler != nil {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		track.CoverURI = server.URL + "/%%"
	}

	return <-NewClient(utils.NewHttpClient()).startCoverDownload(track, audioPath, options)
}

func TestDownloadCoverFailureIsReturnedForCallerToIgnore(t *testing.T) {
	result := downloadCover(t, "No Cover", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}, DownloadOptions{}, nil)

	assert.Empty(t, result.filename)
	assert.Error(t, result.err)
}

func TestDownloadCoverReplacesStaleCoverFile(t *testing.T) {
	var coverPath string
	result := downloadCover(t, "Fresh Cover", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("fresh cover"))
	}, DownloadOptions{}, func(audioPath string) {
		coverPath = buildCoverFilename(audioPath)
		require.NoError(t, os.WriteFile(coverPath, []byte("stale cover"), 0644))
	})

	require.NoError(t, result.err)
	assert.Equal(t, coverPath, result.filename)
	data, err := os.ReadFile(coverPath)
	require.NoError(t, err)
	assert.Equal(t, "fresh cover", string(data))
}

func TestDownloadCoverSkipReturnsNoError(t *testing.T) {
	result := downloadCover(t, "Skip Cover", nil, DownloadOptions{SkipCover: true}, nil)

	assert.Empty(t, result.filename)
	require.NoError(t, result.err)
}
