package ui

import (
	"context"

	"ya-music/source"
	"ya-music/ya"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
)

// A local request budget, not a provider limit.
const likesBatchSize = 50

type likesOpen struct {
	client *ya.Client
	done   int
	tracks []model.Track
}

func (m *SourceModel) openLikes() tea.Cmd {
	c := &m.collection
	if len(c.likes) == 0 {
		c.notice = collectionFailure{label: "No liked tracks"}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	likes := &likesOpen{client: m.client.WithContext(ctx)}
	if previous := c.notice.resume; previous != nil {
		likes.done, likes.tracks = previous.done, previous.tracks
	}
	c.notice = collectionFailure{}
	m.opening = &sourceRead{
		cancel: cancel, collection: true,
		likes: likes,
	}
	return tea.Batch(m.nextLikesBatch(), m.spinner.Tick)
}

func (m *SourceModel) nextLikesBatch() tea.Cmd {
	read := m.opening
	start := read.likes.done
	end := min(start+likesBatchSize, len(m.collection.likes))
	batch := m.collection.likes[start:end]
	load := read.likes.client.Tracks
	return func() tea.Msg {
		tracks, err := source.ResolveLikedBatch(batch, load)
		return sourceOpenMsg{read: read, result: source.Result{Tracks: tracks}, err: err, likesEnd: end, unauthorized: read.likes.client.APIUnauthorized()}
	}
}
