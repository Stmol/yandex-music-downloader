package source

import (
	"context"
	"encoding/json"
	"slices"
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
		{"id":16,"track":{"id":17,"albums":[{"id":9}]}},
		{"id":18,"albumId":9,"track":{"id":18,"realId":"18","available":true,"title":"Moved","albums":[{"id":10}]}},
		{"id":19,"track":{"id":19,"realId":20,"title":"Replacement","available":true,
			"substituted":{"id":19,"title":"Original","available":false,"albums":[{"id":12}]}}},
		{"id":21,"track":{"id":21,"realId":22,"available":true,"title":"Wrong","albums":[{"id":10}],"substituted":{"id":23,"title":"Unrelated"}}}
	]`), &likes))

	tracks, err := ResolveCollectionBatch(likes, func(ids []string) ([]model.CollectionMetadata, error) {
		require.Equal(t, []string{"7:9", "8:9", "13:9", "14:9", "15", "16", "21"}, ids)
		var result []model.CollectionMetadata
		require.NoError(t, json.Unmarshal([]byte(`[
			{"id":14,"realId":14,"title":"Wrong release","available":true,"albums":[{"id":10}]},
			{"id":14,"title":"Fourteen","available":true,"albums":[{"id":9}]},
			{"id":13,"title":"Wrong release","available":true,"albums":[{"id":10}]},
			{"id":8,"title":"Eight","available":true,"albums":[{"id":9}]},
			{"id":7,"title":"Seven","available":true,"albums":[{"id":9}]}
		]`), &result))
		return result, nil
	})
	require.NoError(t, err)
	require.Len(t, tracks, 8)
	require.True(t, tracks[6].Available)
	require.False(t, tracks[7].Available)
	require.Equal(t, "12", tracks[7].Albums[0].ID.String())
	require.True(t, tracks[3].Available)
	require.False(t, tracks[4].Available)
	for i, title := range []string{"Seven", "Seven", "Eight", "Embedded", "No album", "Fourteen", "Moved", "Original"} {
		require.Equal(t, title, tracks[i].Title)
	}
	require.Equal(t, "9", tracks[3].Albums[0].ID.String())
	require.Equal(t, "10", likes[3].Embedded.Albums[0].ID.String())
}

func TestCollectionReleaseAcrossRepeatedResponses(t *testing.T) {
	var rows []model.CollectionMetadata
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":7,"realId":8,"substituted":{"id":7,"title":"A","albums":[{"id":11},{"id":9,"coverUri":"nine"}]}},
		{"id":7,"realId":8,"substituted":{"id":7,"title":"B","albums":[{"id":10,"coverUri":"ten"}]}},
		{"id":9,"realId":9,"title":"Unknown","available":true,"albums":[]},
		{"id":9,"realId":9,"title":"Missing ID","available":true,"albums":[{}]},
		{"id":9,"realId":9,"title":"Moved","available":true,"albums":[{"id":12}]}
	]`), &rows))
	entries := []model.CollectionTrack{{ID: "7", AlbumID: "9"}, {ID: "7", AlbumID: "10"}, {ID: "9", AlbumID: "9"}}
	first := rows[0].Substituted
	for range 2 {
		tracks, err := ResolveCollectionBatch(entries, func([]string) ([]model.CollectionMetadata, error) {
			return rows, nil
		})
		require.NoError(t, err)
		require.Len(t, tracks, 3)
		for i, id := range []string{"9", "10", "12"} {
			require.NotEmpty(t, tracks[i].Albums)
			require.Equal(t, id, tracks[i].Albums[0].ID.String())
			require.Equal(t, i == 2, tracks[i].Available)
		}
		require.Equal(t, "nine", tracks[0].CoverURI)
		require.Equal(t, "ten", tracks[1].CoverURI)
		require.Equal(t, "11", first.Albums[0].ID.String())
		slices.Reverse(rows)
	}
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
	tracks, err := ResolveCollectionPlaylist(ctx, entries, func(ids []string) ([]model.CollectionMetadata, error) {
		calls++
		require.Equal(t, []string{"7"}, ids)
		cancel()
		return []model.CollectionMetadata{{Track: model.Track{ID: "7", Title: "Test"}, Available: new(true)}}, nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, tracks)
	require.Equal(t, 1, calls)
}
