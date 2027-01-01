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
func ResolveCollectionPlaylist(ctx context.Context, entries []model.CollectionTrack, load func([]string) ([]model.CollectionMetadata, error)) ([]model.Track, error) {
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
func ResolveCollectionBatch(entries []model.CollectionTrack, load func([]string) ([]model.CollectionMetadata, error)) ([]model.Track, error) {
	var ids []string
	seen := make(map[string]bool)
	embedded := make([]model.Track, len(entries))
	for i, entry := range entries {
		if entry.Embedded.ID == entryID(entry) {
			if track, ok := matchingRelease([]model.CollectionMetadata{entry.Embedded}, entry.AlbumID); ok {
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

	byID := make(map[model.FlexibleID][]model.CollectionMetadata)
	if len(ids) > 0 {
		tracks, err := load(ids)
		if err != nil {
			return nil, err
		}
		for _, track := range tracks {
			byID[track.ID] = append(byID[track.ID], track)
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
	if entry.AlbumID == "" && entry.Embedded.ID == entryID(entry) && !isReplacement(entry.Embedded) && len(entry.Embedded.Albums) == 1 {
		return entry.Embedded.Albums[0].ID
	}
	return entry.AlbumID
}

func usableTrack(track model.Track) bool {
	return strings.TrimSpace(track.ID.String()) != "" && strings.TrimSpace(track.Title) != ""
}

func isReplacement(item model.CollectionMetadata) bool {
	return item.Substituted != nil || item.RealID != "" && item.RealID != item.ID
}

func exactRelease(track model.Track, albumID model.FlexibleID) (model.Track, bool) {
	for i, album := range track.Albums {
		if albumID == "" || album.ID != albumID {
			continue
		}
		if album.CoverURI != "" {
			track.CoverURI = album.CoverURI
		}
		if i != 0 {
			track.Albums = putReleaseFirst(track.Albums, album, album.TrackPosition)
		}
		return track, true
	}
	return track, false
}

func matchingRelease(tracks []model.CollectionMetadata, albumID model.FlexibleID) (model.Track, bool) {
	var fallback, alternate, moved, original model.Track
	var movedID model.FlexibleID
	var ambiguous bool
	for _, item := range tracks {
		// In a substitution only the nested object describes the requested recording.
		if isReplacement(item) {
			if t := item.Substituted; t != nil && t.ID == item.ID && usableTrack(*t) {
				if candidate, exact := exactRelease(*t, albumID); exact || original.ID == "" {
					original = candidate
					original.Available = false
				}
			}
			continue
		}
		track := item.Track
		if item.Available == nil || !usableTrack(track) {
			continue
		}
		track.Available = *item.Available
		if albumID == "" {
			return track, true
		}
		if candidate, exact := exactRelease(track, albumID); exact {
			if track.Albums[0].ID == albumID {
				return candidate, true
			}
			alternate = candidate
			continue
		}
		if len(track.Albums) == 0 {
			fallback = track
		} else if item.RealID == track.ID {
			for _, album := range track.Albums {
				if strings.TrimSpace(album.ID.String()) == "" {
					continue
				}
				if movedID != "" && movedID != album.ID {
					ambiguous = true
					break
				}
				moved, movedID = track, album.ID
			}
		}
	}
	if alternate.ID != "" {
		return alternate, true
	}
	if original.ID != "" {
		return original, true
	}
	if !ambiguous && movedID != "" {
		return exactRelease(moved, movedID)
	}
	return fallback, fallback.ID != ""
}
