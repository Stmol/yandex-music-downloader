package source

import (
	"context"
	"encoding/json"
	"testing"

	"ya-music/ya/model"

	"github.com/stretchr/testify/require"
)

func TestResolveCollectionBatchChecksEmbeddedReleaseAndID(t *testing.T) {
	var likes []model.CollectionTrack
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":7,"albumId":9,"track":{"id":7,"available":true,"title":"Wrong release","albums":[{"id":10}]}},
		{"id":7,"albumId":9},
		{"id":8,"albumId":9,"track":{"id":7,"available":true,"title":"Wrong track","albums":[{"id":9}]}},
		{"albumId":9,"track":{"id":11,"available":true,"title":"Embedded","albums":[{"id":10},{"id":9}]}},
		{"id":12,"albumId":9,"track":{"id":12,"available":false,"title":"No album"}},
		{"id":13,"albumId":9,"track":{"id":13,"available":true,"title":"Missing release","albums":[{"id":10}]}},
		{"track":{"id":14,"title":"Missing availability","albums":[{"id":9}]}},
		{"track":{"id":15,"title":"Unknown availability","available":null,"albums":[{"id":9},{"id":10}]}},
		{"id":16,"track":{"id":17,"albums":[{"id":9}]}}
	]`), &likes))

	tracks, err := ResolveCollectionBatch(likes, func(ids []string) ([]model.Track, error) {
		require.Equal(t, []string{"7:9", "8:9", "13:9", "14:9", "15", "16"}, ids)
		return []model.Track{
			{ID: "14", Title: "Wrong release", Albums: []model.Album{{ID: "10"}}},
			{ID: "14", Title: "Fourteen", Albums: []model.Album{{ID: "9"}}},
			{ID: "13", Title: "Wrong release", Albums: []model.Album{{ID: "10"}}},
			{ID: "8", Title: "Eight", Albums: []model.Album{{ID: "9"}}},
			{ID: "7", Title: "Seven", Albums: []model.Album{{ID: "9"}}},
		}, nil
	})
	require.NoError(t, err)
	require.Len(t, tracks, 6)
	require.True(t, tracks[3].Available)
	require.False(t, tracks[4].Available)
	for i, title := range []string{"Seven", "Seven", "Eight", "Embedded", "No album", "Fourteen"} {
		require.Equal(t, title, tracks[i].Title)
	}
	require.Equal(t, "9", tracks[3].Albums[0].ID.String())
	require.Equal(t, "10", likes[3].Embedded.Albums[0].ID.String())
}

func TestCollectionPlaylistStopsBetweenBatches(t *testing.T) {
	entries := make([]model.CollectionTrack, CollectionBatchSize+1)
	for i := range entries {
		entries[i].ID = "7"
	}
	entries[CollectionBatchSize].ID = "8"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	tracks, err := ResolveCollectionPlaylist(ctx, entries, func(ids []string) ([]model.Track, error) {
		calls++
		require.Equal(t, []string{"7"}, ids)
		cancel()
		return []model.Track{{ID: "7", Title: "Test", Available: true}}, nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, tracks)
	require.Equal(t, 1, calls)
}
