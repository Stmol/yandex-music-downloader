package model

type TrackShort struct {
	ID    FlexibleID `json:"id"`
	Track Track      `json:"track"`
}

type LikedTrack struct {
	TrackShort
	AlbumID FlexibleID `json:"albumId"`
}
