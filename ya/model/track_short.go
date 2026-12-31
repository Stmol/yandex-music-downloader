package model

type TrackShort struct {
	ID    FlexibleID `json:"id"`
	Track Track      `json:"track"`
}

// CollectionMetadata keeps missing availability distinct from an explicit false.
type CollectionMetadata struct {
	Track
	RealID      FlexibleID `json:"realId"`
	Substituted *Track     `json:"substituted"`
	Available   *bool      `json:"available"`
}

type CollectionTrack struct {
	ID       FlexibleID         `json:"id"`
	AlbumID  FlexibleID         `json:"albumId"`
	Embedded CollectionMetadata `json:"track"`
}
