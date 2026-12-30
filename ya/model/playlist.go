package model

type PlaylistSummary struct {
	UUID  FlexibleID `json:"playlistUuid"`
	UID   FlexibleID `json:"uid"`
	Owner struct {
		UID FlexibleID `json:"uid"`
	} `json:"owner"`
	Kind                  FlexibleID `json:"kind"`
	Title                 string     `json:"title"`
	TrackCount            *int       `json:"trackCount"`
	Type                  string     `json:"type"`
	GeneratedPlaylistType string     `json:"generatedPlaylistType"`
	IsSystem              bool       `json:"isSystem"`
	IsFavorites           bool       `json:"isFavorites"`
}

type Playlist struct {
	Tracks []TrackShort `json:"tracks"`
}

func (p Playlist) TracksList() []Track {
	if p.Tracks == nil {
		return nil
	}
	tracks := make([]Track, 0, len(p.Tracks))
	for _, short := range p.Tracks {
		tracks = append(tracks, short.Track)
	}
	return tracks
}
