package model

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCollectionTrackIDs(t *testing.T) {
	var tracks []CollectionTrack
	require.NoError(t, json.Unmarshal([]byte(`[{"id":"7","albumId":9},{"id":7,"albumId":"10","track":{"id":7,"title":"Mix"}}]`), &tracks))
	require.Len(t, tracks, 2)
	require.Equal(t, FlexibleID("7"), tracks[0].ID)
	require.Equal(t, FlexibleID("9"), tracks[0].AlbumID)
	require.Equal(t, FlexibleID("10"), tracks[1].AlbumID)
	require.Equal(t, "Mix", tracks[1].Embedded.Title)
}
