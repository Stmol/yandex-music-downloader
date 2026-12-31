package model

import (
	"fmt"
	"strings"
)

type Track struct {
	Available  bool       `json:"available"`
	Artists    []Artist   `json:"artists"`
	Albums     []Album    `json:"albums"`
	CoverURI   string     `json:"coverUri,omitempty"`
	DurationMS int64      `json:"durationMs,omitempty"`
	ID         FlexibleID `json:"id"`
	MetaData   MetaData   `json:"metaData,omitempty"`
	Title      string     `json:"title"`
	Version    string     `json:"version"`
}

func (t Track) FullTitle() string {
	return strings.TrimSpace(fmt.Sprintf("%s %s", t.Title, t.Version))
}

func (t Track) ArtistsString() string {
	artists := make([]string, len(t.Artists))
	for i, artist := range t.Artists {
		artists[i] = artist.Name
	}
	return strings.Join(artists, ", ")
}

func (t Track) DisplayLabel() string {
	title := strings.TrimSpace(t.FullTitle())
	artists := strings.TrimSpace(t.ArtistsString())
	if artists == "" {
		return title
	}
	if title == "" {
		return artists
	}
	return artists + " — " + title
}
