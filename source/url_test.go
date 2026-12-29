package source

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseURLs(t *testing.T) {
	plainUUID := uuid.NewString()
	likesUUID := uuid.NewString()
	genericUUID := uuid.NewString()
	tests := []struct {
		name string
		raw  string
		want *Ref
	}{
		{
			name: "track with query",
			raw:  "https://music.yandex.com/album/1231231/track/12312345?utm_source=web",
			want: &Ref{Kind: KindTrack, TrackID: "12312345"},
		},
		{
			name: "album with query",
			raw:  "https://music.yandex.ru/album/5942930?utm_source=web&utm_medium=copy_link",
			want: &Ref{Kind: KindAlbum, AlbumID: "5942930"},
		},
		{
			name: "album without query",
			raw:  "https://music.yandex.com/album/5942930",
			want: &Ref{Kind: KindAlbum, AlbumID: "5942930"},
		},
		{
			name: "legacy playlist",
			raw:  "https://music.yandex.ru/users/username/playlists/12312311?utm_source=web",
			want: &Ref{Kind: KindLegacyPlaylist, PlaylistID: "12312311", Username: "username"},
		},
		{
			name: "playlist UUID",
			raw:  "https://music.yandex.ru/playlists/" + plainUUID + "?utm_source=web&utm_medium=copy_link",
			want: &Ref{Kind: KindPlaylistUUID, PlaylistUUID: plainUUID},
		},
		{
			name: "playlist UUID with likes prefix",
			raw:  "https://music.yandex.ru/playlists/lk." + likesUUID + "?utm_source=web&utm_medium=copy_link",
			want: &Ref{Kind: KindPlaylistUUID, PlaylistUUID: "lk." + likesUUID},
		},
		{
			name: "playlist UUID with generic prefix",
			raw:  "https://music.yandex.ru/playlists/ps." + genericUUID + "?utm_source=web&utm_medium=copy_link",
			want: &Ref{Kind: KindPlaylistUUID, PlaylistUUID: "ps." + genericUUID},
		},
		{
			name: "chart",
			raw:  "https://music.yandex.ru/chart?utm_source=web",
			want: &Ref{Kind: KindChart},
		},
		{
			name: "chart with region",
			raw:  "https://music.yandex.com/chart/world",
			want: &Ref{Kind: KindChart, Region: "world"},
		},
		{
			name: "artist",
			raw:  "https://music.yandex.ru/artist/170660",
			want: &Ref{Kind: KindArtist, ArtistID: "170660"},
		},
		{
			name: "artist with path and query",
			raw:  "https://music.yandex.com/artist/170660/albums?utm_source=web",
			want: &Ref{Kind: KindArtist, ArtistID: "170660"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref, err := Parse(tt.raw)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ref)
		})
	}
}

func TestParseRejectsInvalidURLs(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantContains string
	}{
		{"playlist path is not a UUID", "https://music.yandex.ru/playlists/not-a-uuid", "invalid URL"},
		{"malformed UUID with a generic prefix", "https://music.yandex.ru/playlists/p." + uuid.NewString(), ""},
		{"malformed UUID with a likes prefix", "https://music.yandex.ru/playlists/lk.------------------------------------", ""},
		{"malformed UUID", "https://music.yandex.ru/playlists/------------------------------------", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.raw)
			require.Error(t, err)
			if tt.wantContains != "" {
				assert.Contains(t, err.Error(), tt.wantContains)
			}
		})
	}
}
