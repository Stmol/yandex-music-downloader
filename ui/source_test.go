package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSourceHandleEnterKey(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		errMsg     string
		processing bool
		hasCmd     bool
	}{
		{"rejects invalid url", "not-a-url", "Invalid URL", false, false},
		{"accepts valid album url", "https://music.yandex.ru/album/5942930", "", true, true},
		{"accepts valid artist url", "https://music.yandex.ru/artist/170660", "", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewSourceModel(nil)
			m.urlInput.SetValue(tt.url)

			updated, cmd := m.handleEnterKey()

			assert.Equal(t, tt.errMsg, updated.errorMsg)
			assert.Equal(t, tt.processing, updated.isProcessing)
			assert.Equal(t, tt.hasCmd, cmd != nil)
		})
	}
}

func TestSourceRenderIncludesURLExamples(t *testing.T) {
	m := NewSourceModel(nil)

	rendered := m.render()

	for _, example := range []string{
		"· Track: https://music.yandex.ru/album/1231231/track/12312345",
		"· Album: https://music.yandex.ru/album/1231231",
		"· Playlist: https://music.yandex.ru/playlists/4dc94b2f-e96b-2daf-a53c-ce71846901b3",
		"· Legacy playlist: https://music.yandex.ru/users/username/playlists/12312311",
		"· Chart: https://music.yandex.ru/chart (or /chart/world)",
	} {
		assert.Contains(t, rendered, example)
	}
}
