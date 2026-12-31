package ui

import (
	"context"

	"ya-music/source"
	"ya-music/ya/model"

	tea "charm.land/bubbletea/v2"
)

type likesProgress struct {
	done   int
	tracks []model.Track
}

func (m *SourceModel) openLikes() tea.Cmd {
	c := &m.collection
	if len(c.likes) == 0 {
		c.notice = collectionFailure{label: "No liked tracks"}
		return nil
	}
	c.notice = collectionFailure{}
	read := &sourceRead{collection: true, cancel: func() {}}
	m.opening = read
	progress := c.likesProgress
	if progress.done == len(c.likes) {
		read.cached = true
		return func() tea.Msg {
			return sourceOpenMsg{read: read, result: source.Result{Tracks: progress.tracks}, skipped: progress.done - len(progress.tracks)}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	read.cancel = cancel
	read.likes = m.client.WithContext(ctx)
	return tea.Batch(m.nextLikesBatch(), m.spinner.Tick)
}

func (m *SourceModel) nextLikesBatch() tea.Cmd {
	read := m.opening
	start := m.collection.likesProgress.done
	end := min(start+source.CollectionBatchSize, len(m.collection.likes))
	batch := m.collection.likes[start:end]
	load := read.likes.Tracks
	return func() tea.Msg {
		tracks, err := source.ResolveCollectionBatch(batch, load)
		return sourceOpenMsg{read: read, result: source.Result{Tracks: tracks}, err: err, likesEnd: end, unauthorized: read.likes.APIUnauthorized()}
	}
}
