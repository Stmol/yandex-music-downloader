package ya

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"ya-music/utils"
	"ya-music/ya/model"

	"github.com/bogem/id3v2/v2"
	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testAudioPayload = "audio-data"

type recordingArtifactTagger struct {
	paths   []string
	err     error
	onWrite func(path string, metadata artifactMetadata)
}

func (t *recordingArtifactTagger) Write(path string, metadata artifactMetadata) error {
	t.paths = append(t.paths, path)
	if t.onWrite != nil {
		t.onWrite(path, metadata)
	}
	return t.err
}

func assertNoArtifactTempFiles(t *testing.T, dir string) {
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		assert.NotContains(t, entry.Name(), ".artifact-", "leftover temp file: %s", entry.Name())
	}
}

func newCoverTestServer(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("cover-bytes"))
	}))
	t.Cleanup(server.Close)
	return server
}

func testArtifactSpec(tagger artifactTagger, policy metadataFailurePolicy) artifactSpec {
	return artifactSpec{
		Format:             "mp3",
		DownloadStage:      "download_file",
		MetadataStage:      "id3_tags",
		CompletionStage:    "mp3_complete",
		Tagger:             tagger,
		FailurePolicy:      policy,
		MetadataSuccessMsg: "ID3 metadata written",
		MetadataSkipMsg:    "ID3 metadata skipped; keeping audio",
	}
}

func writeAudioBytes(payload string) artifactWriteFunc {
	return func(path string) error {
		return os.WriteFile(path, []byte(payload), 0644)
	}
}

// requireNoCoverFile asserts that no cover file remains next to the published
// audio file: the downloaded cover is cleaned up after publish.
func requireNoCoverFile(t *testing.T, destination string) {
	t.Helper()
	_, err := os.Stat(buildCoverFilename(destination))
	require.True(t, os.IsNotExist(err))
}

// publishArtifactCase describes one publishAudioArtifact call against a
// track.mp3 destination inside a fresh temp directory.
type publishArtifactCase struct {
	// coverServer, when set, serves the track cover download.
	coverServer *httptest.Server
	// policy defaults to metadataRequired, the zero value.
	policy     metadataFailurePolicy
	options    DownloadOptions
	tagger     artifactTagger
	writeAudio artifactWriteFunc
	prepare    func(t *testing.T, dir, destination string)
}

// publishArtifact runs publishAudioArtifact with the case inputs and returns
// the publish result, error, destination, and destination directory.
func publishArtifact(t *testing.T, tc publishArtifactCase) (artifactPublishResult, error, string, string) {
	t.Helper()

	dir := t.TempDir()
	destination := filepath.Join(dir, "track.mp3")
	if tc.prepare != nil {
		tc.prepare(t, dir, destination)
	}

	track := model.Track{ID: model.FlexibleID("1"), Title: "Song"}
	if tc.coverServer != nil {
		track.CoverURI = tc.coverServer.URL + "/%%"
	}

	result, err := NewClient(utils.NewHttpClient()).publishAudioArtifact(
		track,
		destination,
		tc.options,
		testArtifactSpec(tc.tagger, tc.policy),
		tc.writeAudio,
	)
	return result, err, destination, dir
}

func TestPublishAudioArtifactPublishesAfterRequiredTags(t *testing.T) {
	var writerPath, taggedCoverPath string
	tagger := &recordingArtifactTagger{
		onWrite: func(_ string, metadata artifactMetadata) { taggedCoverPath = metadata.CoverPath },
	}

	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		coverServer: newCoverTestServer(t),
		tagger:      tagger,
		writeAudio: func(path string) error {
			writerPath = path
			return writeAudioBytes(testAudioPayload)(path)
		},
	})

	require.NoError(t, err)
	assert.Equal(t, destination, result.Filename)
	assert.Equal(t, buildCoverFilename(destination), taggedCoverPath)

	assert.Contains(t, writerPath, ".artifact-")
	assert.NotEqual(t, destination, writerPath)
	require.Len(t, tagger.paths, 1)
	assert.Equal(t, writerPath, tagger.paths[0])

	data, err := os.ReadFile(destination)
	require.NoError(t, err)
	assert.Equal(t, testAudioPayload, string(data))

	requireNoCoverFile(t, destination)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactRemovesTempWhenRequiredTagsFail(t *testing.T) {
	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		coverServer: newCoverTestServer(t),
		tagger:      &recordingArtifactTagger{err: errors.New("tag failure")},
		writeAudio:  writeAudioBytes(testAudioPayload),
	})

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to write mp3 tags")
	assert.Equal(t, destination, result.Filename)

	_, err = os.Stat(destination)
	assert.True(t, os.IsNotExist(err))

	requireNoCoverFile(t, destination)

	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactPublishesRawAudioWhenBestEffortTagsFail(t *testing.T) {
	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		options:    DownloadOptions{SkipCover: true},
		policy:     metadataBestEffort,
		tagger:     &recordingArtifactTagger{err: errors.New("tag failure")},
		writeAudio: writeAudioBytes(testAudioPayload),
	})

	require.NoError(t, err)
	assert.Equal(t, destination, result.Filename)

	data, err := os.ReadFile(destination)
	require.NoError(t, err)
	assert.Equal(t, testAudioPayload, string(data))

	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactCleansCoverWhenAudioWriteFails(t *testing.T) {
	var coverRequests int
	coverServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		coverRequests++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("cover-bytes"))
	}))
	t.Cleanup(coverServer.Close)

	writeErr := errors.New("write failed")
	tagger := &recordingArtifactTagger{}

	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		coverServer: coverServer,
		tagger:      tagger,
		writeAudio:  func(string) error { return writeErr },
	})

	assert.ErrorIs(t, err, writeErr)
	assert.Empty(t, result.Filename)
	assert.Empty(t, tagger.paths)
	assert.Zero(t, coverRequests, "cover download must not start when audio write fails")

	_, err = os.Stat(destination)
	assert.True(t, os.IsNotExist(err))

	requireNoCoverFile(t, destination)

	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactTagsTempFileBeforeRename(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "track.mp3")

	tagger := &recordingArtifactTagger{
		onWrite: func(path string, metadata artifactMetadata) {
			_, statErr := os.Stat(destination)
			assert.True(t, os.IsNotExist(statErr), "destination must not exist before rename")
			assert.Contains(t, path, ".artifact-")
		},
	}

	_, err := NewClient(utils.NewHttpClient()).publishAudioArtifact(
		model.Track{ID: model.FlexibleID("1"), Title: "Song"},
		destination,
		DownloadOptions{SkipCover: true},
		testArtifactSpec(tagger, metadataRequired),
		writeAudioBytes(testAudioPayload),
	)
	require.NoError(t, err)

	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactRejectsInvalidDestination(t *testing.T) {
	client := NewClient(utils.NewHttpClient())
	track := model.Track{ID: model.FlexibleID("1"), Title: "Song"}
	tagger := &recordingArtifactTagger{}

	t.Run("empty destination", func(t *testing.T) {
		result, err := client.publishAudioArtifact(
			track,
			"",
			DownloadOptions{SkipCover: true},
			testArtifactSpec(tagger, metadataRequired),
			writeAudioBytes(testAudioPayload),
		)
		assert.Error(t, err)
		assert.Empty(t, result.Filename)
	})

	t.Run("missing directory", func(t *testing.T) {
		dir := t.TempDir()
		destination := filepath.Join(dir, "missing", "track.mp3")
		result, err := client.publishAudioArtifact(
			track,
			destination,
			DownloadOptions{SkipCover: true},
			testArtifactSpec(tagger, metadataRequired),
			writeAudioBytes(testAudioPayload),
		)
		assert.Error(t, err)
		assert.Empty(t, result.Filename)
		assertNoArtifactTempFiles(t, dir)
	})
}

func TestPublishAudioArtifactRejectsNilDependencies(t *testing.T) {
	t.Run("nil tagger", func(t *testing.T) {
		result, err, _, dir := publishArtifact(t, publishArtifactCase{
			options:    DownloadOptions{SkipCover: true},
			tagger:     nil,
			writeAudio: writeAudioBytes(testAudioPayload),
		})

		assert.Error(t, err)
		assert.Empty(t, result.Filename)
		assertNoArtifactTempFiles(t, dir)
	})

	t.Run("nil writer", func(t *testing.T) {
		tagger := &recordingArtifactTagger{}
		result, err, _, dir := publishArtifact(t, publishArtifactCase{
			options:    DownloadOptions{SkipCover: true},
			tagger:     tagger,
			writeAudio: nil,
		})

		assert.Error(t, err)
		assert.Empty(t, result.Filename)
		assert.Empty(t, tagger.paths)
		assertNoArtifactTempFiles(t, dir)
	})
}

func TestPublishAudioArtifactCleansTempOnRenameFailure(t *testing.T) {
	result, err, _, dir := publishArtifact(t, publishArtifactCase{
		options:    DownloadOptions{SkipCover: true},
		tagger:     &recordingArtifactTagger{},
		writeAudio: writeAudioBytes(testAudioPayload),
		prepare:    func(t *testing.T, _, destination string) { require.NoError(t, os.Mkdir(destination, 0755)) },
	})

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to publish mp3 file")
	assert.Empty(t, result.Filename)
	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactFailsWhenCreateTempFails(t *testing.T) {
	tagger := &recordingArtifactTagger{}

	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		options:    DownloadOptions{SkipCover: true},
		tagger:     tagger,
		writeAudio: writeAudioBytes(testAudioPayload),
		prepare: func(t *testing.T, dir, _ string) {
			require.NoError(t, os.Chmod(dir, 0555))
			t.Cleanup(func() { _ = os.Chmod(dir, 0755) })
		},
	})

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "error creating artifact temp file")
	assert.Empty(t, result.Filename)
	assert.Empty(t, tagger.paths)

	_, statErr := os.Stat(destination)
	assert.True(t, os.IsNotExist(statErr))

	assertNoArtifactTempFiles(t, dir)
}

func TestPublishAudioArtifactContinuesWhenCoverDownloadFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	var taggedCoverPath string
	result, err, destination, dir := publishArtifact(t, publishArtifactCase{
		coverServer: server,
		tagger: &recordingArtifactTagger{
			onWrite: func(_ string, metadata artifactMetadata) { taggedCoverPath = metadata.CoverPath },
		},
		writeAudio: writeAudioBytes(testAudioPayload),
	})

	require.NoError(t, err)
	assert.Equal(t, destination, result.Filename)
	assert.Empty(t, taggedCoverPath)

	data, err := os.ReadFile(destination)
	require.NoError(t, err)
	assert.Equal(t, testAudioPayload, string(data))

	requireNoCoverFile(t, destination)

	assertNoArtifactTempFiles(t, dir)
}

func testArtifactTrack() model.Track {
	return model.Track{
		ID:      model.FlexibleID("123"),
		Title:   "Song",
		Version: "Live",
		Artists: []model.Artist{{Name: "Artist A"}, {Name: "Artist B"}},
		Albums: []model.Album{{
			ID:    model.FlexibleID("456"),
			Title: "Album",
			Genre: "indie",
			Year:  2025,
			TrackPosition: model.TrackPosition{
				Index: 3,
			},
		}},
	}
}

func TestAudioArtifactMp3TaggerWritesID3Tags(t *testing.T) {
	mp3Path := writeID3TestFile(t)
	coverPath := filepath.Join(filepath.Dir(mp3Path), "cover.png")
	require.NoError(t, os.WriteFile(coverPath, onePixelPNG(), 0644))

	track := testArtifactTrack()
	tagger := mp3ArtifactTagger{}
	require.NoError(t, tagger.Write(mp3Path, artifactMetadata{Track: track, CoverPath: coverPath}))

	tag, err := id3v2.Open(mp3Path, id3v2.Options{Parse: true})
	require.NoError(t, err)
	defer tag.Close()

	assert.Equal(t, "Song Live", tag.Title())
	assert.Equal(t, "Artist A, Artist B", tag.Artist())
	assert.Equal(t, "Album", tag.Album())
	assert.Len(t, tag.GetFrames(tag.CommonID("Attached picture")), 1)
}

func TestAudioArtifactMp3TaggerReturnsWriteID3TagsError(t *testing.T) {
	tagger := mp3ArtifactTagger{}
	missing := filepath.Join(t.TempDir(), "missing.mp3")

	err := tagger.Write(missing, artifactMetadata{Track: model.Track{Title: "Song"}})
	want := writeID3Tags(missing, model.Track{Title: "Song"}, "")
	require.Error(t, err)
	assert.Equal(t, want.Error(), err.Error())
}

func TestAudioArtifactFlacTaggerWritesFLACTags(t *testing.T) {
	dir := t.TempDir()
	flacPath := filepath.Join(dir, "track.flac")
	coverPath := filepath.Join(dir, "cover.png")
	require.NoError(t, os.WriteFile(flacPath, minimalFLACBytes(), 0644))
	require.NoError(t, os.WriteFile(coverPath, onePixelPNG(), 0644))

	track := testArtifactTrack()
	tagger := flacArtifactTagger{}
	require.NoError(t, tagger.Write(flacPath, artifactMetadata{Track: track, CoverPath: coverPath}))

	file, err := flac.ParseFile(flacPath)
	require.NoError(t, err)

	var comments *flacvorbis.MetaDataBlockVorbisComment
	var hasPicture bool
	for _, block := range file.Meta {
		switch block.Type {
		case flac.VorbisComment:
			comments, err = flacvorbis.ParseFromMetaDataBlock(*block)
			require.NoError(t, err)
		case flac.Picture:
			hasPicture = true
		}
	}

	require.NotNil(t, comments)
	assertFLACComment(t, comments, "TITLE", "Song Live")
	assertFLACComment(t, comments, "ALBUM", "Album")
	assert.True(t, hasPicture)
}

func TestAudioArtifactFlacTaggerReturnsWriteFLACTagsError(t *testing.T) {
	tagger := flacArtifactTagger{}
	missing := filepath.Join(t.TempDir(), "missing.flac")

	err := tagger.Write(missing, artifactMetadata{Track: model.Track{Title: "Song"}})
	want := writeFLACTags(missing, model.Track{Title: "Song"}, "")
	require.Error(t, err)
	assert.Equal(t, want.Error(), err.Error())
}

func TestAudioArtifactM4aTaggerDelegatesToClientM4ATagger(t *testing.T) {
	client := NewClient(utils.NewHttpClient())
	recorder := &recordingM4ATagger{}
	client.m4aTagger = recorder

	track := testArtifactTrack()
	album := *firstAlbum(track)
	coverPath := filepath.Join(t.TempDir(), "cover.png")
	require.NoError(t, os.WriteFile(coverPath, onePixelPNG(), 0644))

	tagger := m4aArtifactTagger{client: client}
	path := "/tmp/track.m4a"
	require.NoError(t, tagger.Write(path, artifactMetadata{Track: track, CoverPath: coverPath}))

	require.Equal(t, 1, recorder.calls)
	assert.Equal(t, []string{path}, recorder.paths)
	assert.Equal(t, m4aTagInputForTrack(track, album, "image/png", onePixelPNG()), recorder.lastTags)
}

func TestAudioArtifactM4aTaggerCoverHandling(t *testing.T) {
	track := testArtifactTrack()
	album := *firstAlbum(track)
	client := NewClient(utils.NewHttpClient())
	path := "/tmp/track.m4a"

	t.Run("png cover", func(t *testing.T) {
		recorder := &recordingM4ATagger{}
		client.m4aTagger = recorder
		coverPath := filepath.Join(t.TempDir(), "cover.png")
		require.NoError(t, os.WriteFile(coverPath, onePixelPNG(), 0644))

		tagger := m4aArtifactTagger{client: client}
		require.NoError(t, tagger.Write(path, artifactMetadata{Track: track, CoverPath: coverPath}))

		assert.Equal(t, "image/png", recorder.lastTags.CoverMIME)
		assert.Equal(t, onePixelPNG(), recorder.lastTags.CoverData)
	})

	t.Run("jpeg cover", func(t *testing.T) {
		recorder := &recordingM4ATagger{}
		client.m4aTagger = recorder
		coverPath := filepath.Join(t.TempDir(), "cover.jpg")
		require.NoError(t, os.WriteFile(coverPath, onePixelJPEG(), 0644))

		tagger := m4aArtifactTagger{client: client}
		require.NoError(t, tagger.Write(path, artifactMetadata{Track: track, CoverPath: coverPath}))

		assert.Equal(t, "image/jpeg", recorder.lastTags.CoverMIME)
		assert.Equal(t, onePixelJPEG(), recorder.lastTags.CoverData)
	})

	t.Run("missing cover", func(t *testing.T) {
		recorder := &recordingM4ATagger{}
		client.m4aTagger = recorder

		tagger := m4aArtifactTagger{client: client}
		require.NoError(t, tagger.Write(path, artifactMetadata{Track: track, CoverPath: ""}))

		want := m4aTagInputForTrack(track, album, "", nil)
		assert.Equal(t, want, recorder.lastTags)
		assert.Empty(t, recorder.lastTags.CoverMIME)
		assert.Empty(t, recorder.lastTags.CoverData)
	})
}

func TestAudioArtifactSpecs(t *testing.T) {
	mp3Client := NewClient(nil)
	m4aClient := NewClient(utils.NewHttpClient())

	tests := []struct {
		name string
		spec artifactSpec
		want artifactSpec
	}{
		{
			name: "mp3",
			spec: mp3Client.mp3ArtifactSpec(),
			want: artifactSpec{
				Format: "mp3", DownloadStage: "download_file",
				MetadataStage: "id3_tags", CompletionStage: "id3_tags",
				FailurePolicy:      metadataRequired,
				MetadataSuccessMsg: "ID3 metadata written",
				Tagger:             mp3ArtifactTagger{},
			},
		},
		{
			name: "flac",
			spec: flacArtifactSpec(),
			want: artifactSpec{
				Format: "flac", DownloadStage: "download_file",
				MetadataStage: "flac_tags", CompletionStage: "lossless_complete",
				FailurePolicy:      metadataRequired,
				MetadataSuccessMsg: "FLAC metadata written",
				Tagger:             flacArtifactTagger{},
			},
		},
		{
			name: "m4a",
			spec: m4aClient.m4aArtifactSpec(),
			want: artifactSpec{
				Format: "m4a", DownloadStage: "download_file",
				MetadataStage: "m4a_tags", CompletionStage: "lossless_complete",
				FailurePolicy:      metadataBestEffort,
				MetadataSuccessMsg: "M4A metadata written",
				MetadataSkipMsg:    "M4A metadata skipped; keeping audio",
				Tagger:             m4aArtifactTagger{client: m4aClient},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NotNil(t, tt.spec.Tagger)
			assert.Equal(t, tt.want, tt.spec)
			if tagger, ok := tt.spec.Tagger.(m4aArtifactTagger); ok {
				assert.Same(t, m4aClient, tagger.client)
			}
		})
	}
}
