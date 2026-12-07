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
		{"track with query", "https://music.yandex.com/album/1231231/track/12312345?utm_source=web", &Ref{Kind: KindTrack, TrackID: "12312345"}},
		{"album with query", "https://music.yandex.ru/album/5942930?utm_source=web&utm_medium=copy_link", &Ref{Kind: KindAlbum, AlbumID: "5942930"}},
		{"album without query", "https://music.yandex.com/album/5942930", &Ref{Kind: KindAlbum, AlbumID: "5942930"}},
		{"legacy playlist", "https://music.yandex.ru/users/username/playlists/12312311?utm_source=web", &Ref{Kind: KindLegacyPlaylist, PlaylistID: "12312311", Username: "username"}},
		{"playlist UUID", "https://music.yandex.ru/playlists/" + plainUUID + "?utm_source=web&utm_medium=copy_link", &Ref{Kind: KindPlaylistUUID, PlaylistUUID: plainUUID}},
		{"playlist UUID with likes prefix", "https://music.yandex.ru/playlists/lk." + likesUUID + "?utm_source=web&utm_medium=copy_link", &Ref{Kind: KindPlaylistUUID, PlaylistUUID: "lk." + likesUUID}},
		{"playlist UUID with generic prefix", "https://music.yandex.ru/playlists/ps." + genericUUID + "?utm_source=web&utm_medium=copy_link", &Ref{Kind: KindPlaylistUUID, PlaylistUUID: "ps." + genericUUID}},
		{"chart", "https://music.yandex.ru/chart?utm_source=web", &Ref{Kind: KindChart}},
		{"chart with region", "https://music.yandex.com/chart/world", &Ref{Kind: KindChart, Region: "world"}},
		{"artist", "https://music.yandex.ru/artist/170660", &Ref{Kind: KindArtist, ArtistID: "170660"}},
		{"artist with path and query", "https://music.yandex.com/artist/170660/albums?utm_source=web", &Ref{Kind: KindArtist, ArtistID: "170660"}},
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
