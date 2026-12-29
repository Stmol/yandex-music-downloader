package ui

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const maxPreviewBytes = 512 << 10

// Accept only public music artwork paths, without credentials, queries or ports.
var artworkURI = regexp.MustCompile(`^(?:https://|//)?(avatars\.yandex\.net/get-music-content/(?:[A-Za-z0-9_-][A-Za-z0-9_.-]*/)+)(?:%%|[0-9]+x[0-9]+|orig)$`)

func previewURL(uri string) string {
	match := artworkURI.FindStringSubmatch(strings.TrimSpace(uri))
	if match == nil {
		return ""
	}
	return "https://" + match[1] + "100x100"
}

func fetchPreview(ctx context.Context, transport http.RoundTripper, url string) image.Image {
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > maxPreviewBytes {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxPreviewBytes+1))
	if err != nil || len(data) > maxPreviewBytes || ctx.Err() != nil {
		return nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width > 512 || cfg.Height > 512 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || ctx.Err() != nil {
		return nil
	}
	return img
}

type coverPreview struct {
	url        string
	generation uint64
	cancel     context.CancelFunc
	image      image.Image
}

type coverLoadedMsg struct {
	generation uint64
	image      image.Image
}

func (m *DownloadModel) clearCover() {
	if m.cover.cancel != nil {
		m.cover.cancel()
	}
	m.cover = coverPreview{generation: m.cover.generation + 1}
}

func (m DownloadModel) coverHeight() int {
	// Leave eight lines below the pinned title for scrollable metadata.
	height := min(9, m.trackList.Height()-1-8)
	if !m.showDetails || !m.detailsBesideList() || !m.hasColor || m.downloadOptions.SkipCover || height < 4 {
		return 0
	}
	return height
}

func (m DownloadModel) selectedCoverURL() string {
	item, ok := m.trackList.SelectedItem().(TrackListItem)
	if !ok || item.track == nil || m.coverHeight() == 0 || m.shutdownRequested {
		return ""
	}
	url := previewURL(item.track.CoverURI)
	if url == "" && len(item.track.Albums) > 0 {
		url = previewURL(item.track.Albums[0].CoverURI)
	}
	return url
}

func (m *DownloadModel) syncCover() tea.Cmd {
	// Keep both pending and loaded artwork across compatible resizes.
	url := m.selectedCoverURL()
	if url == m.cover.url {
		return nil
	}
	hadImage := m.cover.image != nil
	m.clearCover()
	if hadImage {
		m.resizeDetails()
	}
	if url == "" {
		return nil
	}
	m.cover.url = url
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	m.cover.cancel = cancel
	generation, transport := m.cover.generation, m.coverTransport
	return func() tea.Msg {
		defer cancel()
		return coverLoadedMsg{generation, fetchPreview(ctx, transport, url)}
	}
}

func (m DownloadModel) coverImages() []tea.Image {
	h := m.coverHeight()
	if m.help.ShowAll || m.cover.image == nil || h == 0 {
		return nil
	}
	return []tea.Image{{
		Image: m.cover.image, Width: h * 2, Height: h,
		X: m.windowWidth - (m.detailsPage.Width()+m.trackListStyle().GetHorizontalFrameSize())/2 - h,
		Y: lipgloss.Height(m.headerBlock()) + 2, // Top border and heading.
	}}
}
