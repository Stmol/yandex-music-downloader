package source

import (
	"strings"

	"ya-music/ya/model"
)

// ResolveLikedBatch restores source order after one unordered metadata lookup.
// Missing entries are omitted, while unavailable tracks with metadata stay in the queue.
func ResolveLikedBatch(likes []model.LikedTrack, load func([]string) ([]model.Track, error)) ([]model.Track, error) {
	var ids []string
	seen := make(map[string]bool)
	embedded := make([]model.Track, len(likes))
	for i, like := range likes {
		if usableTrack(like.Track) && like.Track.ID == likedID(like) {
			if track, ok := likedRelease([]model.Track{like.Track}, like.AlbumID); ok {
				embedded[i] = track
				continue
			}
		}
		id := likedID(like).String()
		if strings.TrimSpace(id) == "" {
			continue
		}
		if like.AlbumID != "" {
			id += ":" + like.AlbumID.String()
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
	for i, like := range likes {
		track := embedded[i]
		if track.ID == "" {
			track, _ = likedRelease(byID[likedID(like)], like.AlbumID)
		}
		if track.ID != "" {
			result = append(result, track)
		}
	}
	return result, nil
}

func likedID(like model.LikedTrack) model.FlexibleID {
	if like.ID != "" {
		return like.ID
	}
	return like.Track.ID
}

func usableTrack(track model.Track) bool {
	return strings.TrimSpace(track.ID.String()) != "" && strings.TrimSpace(track.Title) != ""
}

func likedRelease(tracks []model.Track, albumID model.FlexibleID) (model.Track, bool) {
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
