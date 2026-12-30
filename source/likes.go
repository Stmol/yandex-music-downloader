package source

import (
	"context"
	"slices"
	"strings"

	"ya-music/ya/model"
)

// CollectionBatchSize is a local request budget.
const CollectionBatchSize = 50

// ResolveCollectionPlaylist discards partial results if an entire batch fails.
func ResolveCollectionPlaylist(ctx context.Context, entries []model.CollectionTrack, load func([]string) ([]model.Track, error)) ([]model.Track, error) {
	if entries == nil || len(entries) > 0 && !slices.ContainsFunc(entries, func(entry model.CollectionTrack) bool {
		return strings.TrimSpace(entryID(entry).String()) != ""
	}) {
		return nil, nil
	}
	tracks := make([]model.Track, 0, len(entries))
	for batch := range slices.Chunk(entries, CollectionBatchSize) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resolved, err := ResolveCollectionBatch(batch, load)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, resolved...)
	}
	return tracks, nil
}

// ResolveCollectionBatch restores source order after one unordered metadata lookup.
// Missing entries are omitted, while unavailable tracks with metadata stay in the queue.
func ResolveCollectionBatch(entries []model.CollectionTrack, load func([]string) ([]model.Track, error)) ([]model.Track, error) {
	var ids []string
	seen := make(map[string]bool)
	embedded := make([]model.Track, len(entries))
	for i, entry := range entries {
		nested := entry.Embedded.Track
		if entry.Embedded.Available != nil && usableTrack(nested) && nested.ID == entryID(entry) {
			nested.Available = *entry.Embedded.Available
			if track, ok := matchingRelease([]model.Track{nested}, entry.AlbumID); ok {
				embedded[i] = track
				continue
			}
		}
		id := entryID(entry).String()
		if strings.TrimSpace(id) == "" {
			continue
		}
		if albumID := entryAlbumID(entry); albumID != "" {
			id += ":" + albumID.String()
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	byID := make(map[model.FlexibleID][]model.Track)
	if len(ids) > 0 {
		tracks, err := load(ids)
		if err != nil {
			return nil, err
		}
		for _, track := range tracks {
			if usableTrack(track) {
				byID[track.ID] = append(byID[track.ID], track)
			}
		}
	}

	result := embedded[:0]
	for i, entry := range entries {
		track := embedded[i]
		if track.ID == "" {
			track, _ = matchingRelease(byID[entryID(entry)], entryAlbumID(entry))
		}
		if track.ID != "" {
			result = append(result, track)
		}
	}
	return result, nil
}

func entryID(entry model.CollectionTrack) model.FlexibleID {
	if entry.ID != "" {
		return entry.ID
	}
	return entry.Embedded.ID
}

func entryAlbumID(entry model.CollectionTrack) model.FlexibleID {
	if entry.AlbumID == "" && entry.Embedded.ID == entryID(entry) && len(entry.Embedded.Albums) == 1 {
		return entry.Embedded.Albums[0].ID
	}
	return entry.AlbumID
}

func usableTrack(track model.Track) bool {
	return strings.TrimSpace(track.ID.String()) != "" && strings.TrimSpace(track.Title) != ""
}

func matchingRelease(tracks []model.Track, albumID model.FlexibleID) (model.Track, bool) {
	var fallback model.Track
	var alternate model.Track
	for _, track := range tracks {
		if albumID == "" {
			return track, true
		}
		if len(track.Albums) == 0 {
			fallback = track
		}
		for i, album := range track.Albums {
			if album.ID == albumID {
				if album.CoverURI != "" {
					track.CoverURI = album.CoverURI
				}
				if i == 0 {
					return track, true
				}
				track.Albums = putReleaseFirst(track.Albums, album, album.TrackPosition)
				alternate = track
				break
			}
		}
	}
	if alternate.ID != "" {
		return alternate, true
	}
	return fallback, fallback.ID != ""
}
