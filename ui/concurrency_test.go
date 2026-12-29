package ui

import (
	"strconv"
	"testing"
	"testing/synctest"
	"ya-music/ya"
	"ya-music/ya/model"

	"github.com/stretchr/testify/assert"
)

type gatedClient struct {
	*ya.Client
	started chan string
	release chan struct{}
}

func (c gatedClient) DownloadTrackWithOptions(track model.Track, _ string, _ ya.DownloadOptions) (string, error) {
	c.started <- track.ID.String()
	<-c.release
	return track.Title + ".mp3", nil
}

func TestCancelStopsWaitingTracks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewDownloadModel(nil)
		m.downloadDir = t.TempDir()
		client := gatedClient{started: make(chan string, 4), release: make(chan struct{})}
		m.client = client
		m.AddTracks([]model.Track{
			{ID: "1", Title: "A", Available: true},
			{ID: "2", Title: "B", Available: true},
			{ID: "3", Title: "C", Available: true},
			{ID: "4", Title: "D", Available: true},
		})
		m, cmd := m.Update(keyText("D"))
		m, cmd = m.Update(cmd())
		for range 3 {
			m, cmd = m.Update(cmd())
		}
		synctest.Wait()
		assert.Len(t, client.started, 3)
		m, _ = m.Update(keyText("q"))
		close(client.release)
		for cmd != nil {
			m, cmd = m.Update(cmd())
		}
		assert.Len(t, client.started, 3)
		assert.False(t, m.isDownloading)
	})
}

func TestDownloadConcurrency(t *testing.T) {
	for _, scope := range []string{"all", "selected"} {
		for _, limit := range []int{1, 2} {
			t.Run(scope+strconv.Itoa(limit), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					root := StartUiWithDownloadDir(nil, ya.DownloadOptions{}, t.TempDir())
					root.SetConcurrency(limit)
					m := root.downloadModel
					client := gatedClient{started: make(chan string, 3), release: make(chan struct{})}
					m.client = client
					m.AddTracks([]model.Track{
						{ID: "3", Title: "A", Available: true},
						{ID: "1", Title: "B", Available: true},
						{ID: "2", Title: "C", Available: true},
					})
					if scope == "selected" {
						m, _ = m.Update(keyText("a"))
					}
					_, cmd := m.Update(keyText("D"))
					events := cmd().(downloadSessionStartedMsg).events
					done := make(chan []DownloadSessionEvent, 1)
					go func() { done <- collectEvents(events) }()
					for released := 0; released < 3; released++ {
						synctest.Wait()
						if !assert.Equal(t, min(3-released, limit), len(client.started)-released) {
							break
						}
						client.release <- struct{}{}
					}
					close(client.release)
					var order []string
					for _, event := range <-done {
						if !event.Completed {
							order = append(order, event.Progress.track.ID.String())
						}
					}
					assert.Equal(t, []string{"3", "1", "2"}, order)
				})
			})
		}
	}
}
