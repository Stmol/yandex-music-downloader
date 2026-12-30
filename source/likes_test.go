package source

import (
	"encoding/json"
	"testing"

	"ya-music/ya/model"

	"github.com/stretchr/testify/require"
)

func TestResolveLikedBatchChecksEmbeddedReleaseAndID(t *testing.T) {
	var likes []model.LikedTrack
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":7,"albumId":9,"track":{"id":7,"title":"Wrong release","albums":[{"id":10}]}},
		{"id":7,"albumId":9},
		{"id":8,"albumId":9,"track":{"id":7,"title":"Wrong track","albums":[{"id":9}]}},
		{"albumId":9,"track":{"id":11,"title":"Embedded","albums":[{"id":10},{"id":9}]}},
		{"id":12,"albumId":9,"track":{"id":12,"title":"No album"}},
		{"id":13,"albumId":9,"track":{"id":13,"title":"Missing release","albums":[{"id":10}]}}
	]`), &likes))

	tracks, err := ResolveLikedBatch(likes, func(ids []string) ([]model.Track, error) {
		require.Equal(t, []string{"7:9", "8:9", "13:9"}, ids)
		return []model.Track{
			{ID: "13", Title: "Wrong release", Albums: []model.Album{{ID: "10"}}},
			{ID: "8", Title: "Eight", Albums: []model.Album{{ID: "9"}}},
			{ID: "7", Title: "Seven", Albums: []model.Album{{ID: "9"}}},
		}, nil
	})
	require.NoError(t, err)
	require.Len(t, tracks, 5)
	for i, title := range []string{"Seven", "Seven", "Eight", "Embedded", "No album"} {
		require.Equal(t, title, tracks[i].Title)
	}
	require.Equal(t, "9", tracks[3].Albums[0].ID.String())
	require.Equal(t, "10", likes[3].Track.Albums[0].ID.String())
}
