package ya

import (
	"os"
	"path/filepath"
	"testing"
	"ya-music/ya/model"

	"github.com/bogem/id3v2/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeID3TestFile creates a track.mp3 with the ID3 test audio payload.
func writeID3TestFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "track.mp3")
	require.NoError(t, os.WriteFile(path, []byte("audio payload"), 0644))
	return path
}

func TestWriteID3TagsWritesBasicMetadataAndCover(t *testing.T) {
	mp3Path := writeID3TestFile(t)
	coverPath := filepath.Join(filepath.Dir(mp3Path), "cover.png")
	require.NoError(t, os.WriteFile(coverPath, onePixelPNG(), 0644))

	track := model.Track{
		ID:      model.FlexibleID("123"),
		Title:   "Song",
		Version: "Acoustic",
		Artists: []model.Artist{
			{Name: "Artist A"},
			{Name: "Artist B"},
		},
		Albums: []model.Album{
			{
				Title:       "Album",
				Genre:       "indie",
				Year:        2025,
				ReleaseDate: "2024-01-02",
				TrackPosition: model.TrackPosition{
					Index: 3,
				},
			},
		},
	}

	require.NoError(t, writeID3Tags(mp3Path, track, coverPath))

	tag, err := id3v2.Open(mp3Path, id3v2.Options{Parse: true})
	require.NoError(t, err)
	defer tag.Close()

	assert.Equal(t, "Song Acoustic", tag.Title())
	assert.Equal(t, "Artist A, Artist B", tag.Artist())
	assert.Equal(t, "Album", tag.Album())
	assert.Equal(t, "indie", tag.Genre())
	assert.Equal(t, "2025", tag.Year())
	assert.Equal(t, "3", tag.GetTextFrame(tag.CommonID("Track number/Position in set")).Text)

	pictures := tag.GetFrames(tag.CommonID("Attached picture"))
	require.Len(t, pictures, 1)
	picture, ok := pictures[0].(id3v2.PictureFrame)
	require.True(t, ok)
	assert.Equal(t, "image/png", picture.MimeType)
	assert.Equal(t, byte(id3v2.PTFrontCover), picture.PictureType)

	ufids := tag.GetFrames(tag.CommonID("Unique file identifier"))
	require.Len(t, ufids, 1)
	ufid, ok := ufids[0].(id3v2.UFIDFrame)
	require.True(t, ok)
	assert.Equal(t, yandexTrackOwnerIdentifier, ufid.OwnerIdentifier)
	assert.Equal(t, []byte("123"), ufid.Identifier)
}

func TestWriteID3TagsUsesReleaseDateYearFallback(t *testing.T) {
	mp3Path := writeID3TestFile(t)

	track := model.Track{
		ID:    model.FlexibleID("123"),
		Title: "Song",
		Albums: []model.Album{
			{ReleaseDate: "2022-10-20"},
		},
		MetaData: model.MetaData{Year: 2021},
	}

	require.NoError(t, writeID3Tags(mp3Path, track, ""))

	tag, err := id3v2.Open(mp3Path, id3v2.Options{Parse: true})
	require.NoError(t, err)
	defer tag.Close()

	assert.Equal(t, "2022", tag.Year())
	assert.Empty(t, tag.GetFrames(tag.CommonID("Attached picture")))
}

func TestWriteID3TagsIgnoresMissingCover(t *testing.T) {
	mp3Path := writeID3TestFile(t)

	track := model.Track{
		ID:    model.FlexibleID("123"),
		Title: "Song",
	}

	require.NoError(t, writeID3Tags(mp3Path, track, filepath.Join(t.TempDir(), "missing.jpg")))
}

func TestWriteID3TagsPreservesUnrelatedCommentsAndUpdatesSource(t *testing.T) {
	mp3Path := writeID3TestFile(t)

	tag, err := id3v2.Open(mp3Path, id3v2.Options{Parse: true})
	require.NoError(t, err)
	tag.SetVersion(4)
	tag.SetDefaultEncoding(id3v2.EncodingUTF8)
	tag.AddCommentFrame(id3v2.CommentFrame{
		Encoding:    id3v2.EncodingUTF8,
		Language:    "eng",
		Description: "user-note",
		Text:        "keep me",
	})
	tag.AddCommentFrame(id3v2.CommentFrame{
		Encoding:    id3v2.EncodingUTF8,
		Language:    "eng",
		Description: "podcast",
		Text:        "episode notes",
	})
	tag.AddCommentFrame(id3v2.CommentFrame{
		Encoding:    id3v2.EncodingUTF8,
		Language:    "eng",
		Description: yandexSourceURLCommentDescription,
		Text:        "https://music.yandex.ru/track/old",
	})
	require.NoError(t, tag.Save())
	require.NoError(t, tag.Close())

	track := model.Track{
		ID:    model.FlexibleID("123"),
		Title: "Song",
		Albums: []model.Album{{
			ID: model.FlexibleID("456"),
		}},
	}
	require.NoError(t, writeID3Tags(mp3Path, track, ""))

	comments := readID3Comments(t, mp3Path)
	assert.Equal(t, map[string]string{
		"user-note":                       "keep me",
		"podcast":                         "episode notes",
		yandexSourceURLCommentDescription: "https://music.yandex.ru/album/456/track/123",
	}, comments)
}

func TestWriteID3TagsSourceCommentIsIdempotent(t *testing.T) {
	mp3Path := writeID3TestFile(t)

	track := model.Track{
		ID:    model.FlexibleID("123"),
		Title: "Song",
		Albums: []model.Album{{
			ID: model.FlexibleID("456"),
		}},
	}

	require.NoError(t, writeID3Tags(mp3Path, track, ""))
	require.NoError(t, writeID3Tags(mp3Path, track, ""))

	comments := readID3Comments(t, mp3Path)
	require.Len(t, comments, 1)
	assert.Equal(t, "https://music.yandex.ru/album/456/track/123", comments[yandexSourceURLCommentDescription])
}

func readID3Comments(t *testing.T, mp3Path string) map[string]string {
	t.Helper()

	tag, err := id3v2.Open(mp3Path, id3v2.Options{Parse: true})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, tag.Close())
	})

	comments := make(map[string]string)
	for _, frame := range tag.GetFrames(tag.CommonID("Comments")) {
		comment, ok := frame.(id3v2.CommentFrame)
		require.True(t, ok)
		comments[comment.Description] = comment.Text
	}
	return comments
}

func TestWriteID3TagsReturnsErrorForMissingMP3(t *testing.T) {
	err := writeID3Tags(filepath.Join(t.TempDir(), "missing.mp3"), model.Track{Title: "Song"}, "")

	assert.Error(t, err)
}
