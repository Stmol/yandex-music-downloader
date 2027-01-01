package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"ya-music/source"
	"ya-music/utils"
	"ya-music/ya"
	"ya-music/ya/model"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type collectionModel struct {
	uid           int
	cursor        int                  // Zero is Liked Tracks. Section headings are never selectable.
	playlists     []collectionPlaylist // Immutable for the session. Nil until the first successful read.
	filter        textinput.Model
	matches       []collectionPlaylist // Nil when unfiltered. Keep the original refs even for identical titles.
	beforeFilter  int
	help          bool
	likes         []model.CollectionTrack
	likesProgress likesProgress
	likesUUID     string
	likesRead     *collectionRead
	likesFailure  collectionFailure
	pendingLikes  bool
	listRead      *collectionRead
	listFailure   collectionFailure
	expired       bool
	notice        collectionFailure
}

func newCollection(uid int) collectionModel {
	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = "Filter playlists"
	return collectionModel{uid: uid, filter: filter}
}

type collectionFailure struct {
	label   string
	compact string
	retry   bool
}

func (m *SourceModel) expireCollectionIfUnauthorized(unauthorized bool) bool {
	if unauthorized {
		m.cancelOpen()
		m.collection.cancelReads()
		m.collection = collectionModel{expired: true}
		return true
	}
	return false
}

// Use fixed labels only. Both response bodies and transport errors can contain credentials.
func collectionError(err error, unavailable string) collectionFailure {
	if status, ok := errors.AsType[*utils.HTTPStatusError](err); ok {
		switch status.StatusCode {
		case http.StatusForbidden:
			return collectionFailure{label: "Access denied"}
		case http.StatusNotFound, http.StatusGone:
			return collectionFailure{label: unavailable}
		case http.StatusTooManyRequests:
			return collectionFailure{label: "Rate limited", retry: true}
		}
		if status.StatusCode >= 500 {
			return collectionFailure{label: "Server error", retry: true}
		}
	}
	if _, ok := errors.AsType[*utils.TransportError](err); ok {
		return collectionFailure{label: "Network error", retry: true}
	}
	return collectionFailure{label: "Invalid response", retry: true}
}

func collectionOpenFailure(msg sourceOpenMsg) collectionFailure {
	if msg.read.likes != nil && msg.err != nil {
		failure := collectionError(msg.err, "Liked tracks unavailable")
		failure.retry = true
		return failure
	}
	if errors.Is(msg.err, ya.ErrIncompletePlaylist) {
		return collectionFailure{label: "Incomplete playlist", retry: true}
	}
	if msg.err != nil || (msg.read.likes == nil && msg.result.Tracks == nil) {
		return collectionError(msg.err, "Playlist unavailable")
	}
	if len(msg.result.Tracks) == 0 {
		if msg.skipped > 0 {
			return collectionFailure{
				label:   trackCountLabel(msg.skipped) + " missing metadata",
				compact: fmt.Sprintf("%d missing", msg.skipped),
				retry:   true,
			}
		}
		return collectionFailure{label: "Empty playlist"}
	}
	return collectionFailure{}
}

type collectionPlaylist struct {
	ref     *source.Ref
	title   string
	count   *int
	matched []int // Rune indexes from Bubbles, only on the filtered copy.
}

type collectionRead struct {
	uid    int
	cancel context.CancelFunc
}

type likesMsg struct {
	unauthorized bool
	read         *collectionRead
	tracks       []model.CollectionTrack
	playlistUUID string
	err          error
}

func (m *SourceModel) resumeCollection() tea.Cmd {
	c := &m.collection
	var playlists, likes, focus tea.Cmd
	if c.listFailure.label == "" {
		playlists = m.loadPlaylists()
	}
	if c.likesFailure.label == "" {
		likes = m.loadLikes()
	}
	if c.filter.Focused() {
		focus = c.filter.Focus()
	}
	return tea.Batch(playlists, likes, focus)
}

func (m *SourceModel) loadLikes() tea.Cmd {
	c := &m.collection
	if c.uid <= 0 || c.likes != nil || c.likesRead != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	read := &collectionRead{uid: c.uid, cancel: cancel}
	client := m.client
	c.likesRead, c.likesFailure = read, collectionFailure{}
	return func() tea.Msg {
		defer cancel()
		scoped := client.WithContext(ctx)
		tracks, uuid, err := scoped.LikedTracks(read.uid)
		return likesMsg{read: read, tracks: tracks, playlistUUID: uuid, err: err, unauthorized: scoped.APIUnauthorized()}
	}
}

func (c *collectionModel) cancelLikes() {
	c.pendingLikes = false
	if c.likesRead != nil {
		c.likesRead.cancel()
		c.likesRead = nil
	}
}

func (c *collectionModel) cancelReads() {
	c.cancelLikes()
	c.cancelList()
}

type playlistListMsg struct {
	unauthorized bool
	read         *collectionRead
	rows         []collectionPlaylist
	err          error
}

func (c collectionModel) canReloadPlaylists() bool {
	return c.playlists == nil && c.listRead == nil && (c.listFailure.label == "" || c.listFailure.retry)
}

func (m *SourceModel) loadPlaylists() tea.Cmd {
	c := &m.collection
	if c.uid <= 0 || c.playlists != nil || c.listRead != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	read := &collectionRead{uid: c.uid, cancel: cancel}
	client := m.client
	c.listRead, c.listFailure = read, collectionFailure{}
	return func() tea.Msg {
		defer cancel()
		scoped := client.WithContext(ctx)
		list, err := scoped.UserPlaylists(read.uid)
		if err != nil {
			return playlistListMsg{read: read, err: err, unauthorized: scoped.APIUnauthorized()}
		}
		return playlistListMsg{read: read, rows: playlistRows(read.uid, list)}
	}
}

func (c *collectionModel) cancelList() {
	if c.listRead != nil {
		c.listRead.cancel()
		c.listRead = nil
	}
}

func playlistRows(uid int, list []model.PlaylistSummary) []collectionPlaylist {
	account := strconv.Itoa(uid)
	rows := make([]collectionPlaylist, 0, len(list))
	for _, p := range list {
		if p.IsSystem || p.IsFavorites || p.GeneratedPlaylistType != "" ||
			p.Type == "missedLikes" || p.Type == "recentTracks" ||
			(p.UID != "" && p.UID.String() != account) || (p.Owner.UID != "" && p.Owner.UID.String() != account) {
			continue
		}
		title := strings.Join(strings.Fields(utils.SanitizeTerminalText(ansi.Strip(p.Title))), " ")
		if title == "" {
			title = "Untitled"
		}
		row := collectionPlaylist{title: title, count: p.TrackCount}
		// Never infer a missing owner from the signed-in user or a title.
		if p.UUID != "" {
			row.ref, _ = source.PlaylistUUIDRef(p.UUID.String())
		} else if p.Owner.UID != "" || p.UID != "" {
			kind := p.Kind.String()
			if id, err := strconv.ParseUint(kind, 10, 64); err == nil && id > 0 && strconv.FormatUint(id, 10) == kind {
				row.ref = &source.Ref{Kind: source.KindLegacyPlaylist, Username: account, PlaylistID: kind}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Either read can finish first. Remove only the confirmed duplicate, preserving
// each cursor by counting removals before its row in the corresponding list.
func (m *SourceModel) excludeLikedPlaylist() {
	c := &m.collection
	if c.likesUUID == "" || c.playlists == nil {
		return
	}
	duplicate := func(row collectionPlaylist) bool {
		return row.ref != nil && strings.EqualFold(row.ref.PlaylistUUID, c.likesUUID)
	}
	if !slices.ContainsFunc(c.playlists, duplicate) {
		return
	}
	rows := c.rows()
	if c.cursor > 0 && c.cursor <= len(rows) && duplicate(rows[c.cursor-1]) {
		m.cancelOpen()
		c.notice = collectionFailure{}
	}
	remap := func(old []collectionPlaylist, cursor, size int) int {
		next := cursor
		for i, row := range old {
			if i+1 >= cursor {
				break
			}
			if duplicate(row) {
				next--
			}
		}
		return min(next, size)
	}
	original := c.playlists
	c.playlists = slices.DeleteFunc(slices.Clone(original), duplicate)
	c.matches = slices.DeleteFunc(slices.Clone(c.matches), duplicate)
	c.beforeFilter = remap(original, c.beforeFilter, len(c.playlists))
	c.cursor = remap(rows, c.cursor, len(c.rows()))
	if c.filter.Focused() && len(c.rows()) == 0 {
		c.cursor = 1 // No row is selected while editing an empty result.
	}
}

func (c collectionModel) rows() []collectionPlaylist {
	if c.matches != nil {
		return c.matches
	}
	return c.playlists
}

func (c *collectionModel) clearFilter() {
	c.filter.Blur()
	c.filter.Reset()
	c.matches = nil
	c.cursor = c.beforeFilter
}

func (c *collectionModel) updateFilter(msg tea.Msg, key string) tea.Cmd {
	switch key {
	case "esc":
		c.clearFilter()
		return nil
	case "enter":
		if c.matches == nil {
			c.clearFilter()
		} else if len(c.matches) > 0 {
			c.filter.Blur()
		}
		return nil
	}
	before := c.filter.Value()
	var cmd tea.Cmd
	c.filter, cmd = c.filter.Update(msg)
	if c.filter.Value() != before {
		c.matches = nil
		if query := strings.TrimSpace(c.filter.Value()); query != "" {
			c.matches = filterPlaylists(c.playlists, query)
		}
		c.cursor = 1 // No row is selected if there are no matches.
	}
	return cmd
}

func filterPlaylists(rows []collectionPlaylist, query string) []collectionPlaylist {
	titles := make([]string, len(rows))
	for i, row := range rows {
		titles[i] = row.title
	}
	ranks := list.UnsortedFilter(query, titles)
	prefix := make([]collectionPlaylist, 0, len(ranks)) // Non-nil even when nothing matched.
	var contains, fuzzy []collectionPlaylist
	for _, rank := range ranks {
		row := rows[rank.Index]
		row.matched = rank.MatchedIndexes
		start := playlistMatchStart(row.title, query)
		if start < 0 {
			fuzzy = append(fuzzy, row)
			continue
		}
		// Prefer a contiguous match even if Bubbles scored scattered letters higher.
		for i := range row.matched {
			row.matched[i] = start + i
		}
		if start == 0 {
			prefix = append(prefix, row)
		} else {
			contains = append(contains, row)
		}
	}
	return append(append(prefix, contains...), fuzzy...)
}

// Slide a query-sized rune window. EqualFold can match runes of different byte lengths.
func playlistMatchStart(title, query string) int {
	end := 0
	for range query {
		_, size := utf8.DecodeRuneInString(title[end:])
		end += size
	}
	offset := 0
	for start := range title {
		if strings.EqualFold(title[start:end], query) {
			return offset
		}
		if end == len(title) {
			break
		}
		_, size := utf8.DecodeRuneInString(title[end:])
		end += size
		offset++
	}
	return -1
}

func (m SourceModel) collectionPage() (start, size int) {
	// Keep the root padding free. Reserve the masthead, section rows,
	// divider and two hint lines even while shorter loading hints are shown.
	const sections, footer = 3, 3
	size = m.height - sourceMastheadRows - sections - footer
	if m.height >= 12 {
		size-- // Blank row between Favorites and My Playlists.
	}
	size = max(1, size)
	return max(0, m.collection.cursor-1) / size * size, size
}

func (m SourceModel) updateCollection(msg tea.Msg) (SourceModel, tea.Cmd) {
	press, _ := msg.(tea.KeyPressMsg)
	key := press.String()
	c := &m.collection
	if c.uid <= 0 {
		if key == "enter" {
			return m.switchTab()
		}
		return m, nil
	}
	if c.help {
		if key == "?" || key == "esc" {
			c.help = false
		}
		return m, nil
	}
	if c.filter.Focused() {
		cmd := c.updateFilter(msg, key)
		return m, cmd
	}
	rows := c.rows()
	previous := c.cursor
	switch key {
	case "?":
		c.help = true
		c.pendingLikes = false
		return m, nil
	case "/":
		if len(c.playlists) > 0 {
			c.pendingLikes = false
			c.notice = collectionFailure{}
			if c.matches == nil {
				c.beforeFilter = c.cursor
			}
			c.cursor = 1
			c.filter.CursorEnd()
			cmd := c.filter.Focus()
			return m, cmd
		}
	case "esc":
		switch {
		case c.notice.label != "":
			c.notice = collectionFailure{}
		case c.likesRead != nil:
			c.cancelLikes()
		case c.listRead != nil:
			c.cancelList()
		case c.matches != nil:
			c.clearFilter()
		}
	case "r":
		if c.notice.retry {
			if c.cursor == 0 {
				cmd := m.openLikes()
				return m, cmd
			}
			c.notice = collectionFailure{}
			cmd := m.openRef(rows[c.cursor-1].ref)
			return m, cmd
		}
		var cmd tea.Cmd
		if c.canReloadPlaylists() {
			cmd = m.loadPlaylists()
		} else if c.likesFailure.retry {
			cmd = m.loadLikes()
		}
		return m, cmd
	case "down", "j":
		c.cursor = min(len(rows), c.cursor+1)
	case "up", "k":
		c.cursor = max(0, c.cursor-1)
	case "home":
		c.cursor = 0
	case "end":
		c.cursor = len(rows)
	case "left", "h", "pgup", "right", "l", "f", "pgdown":
		start, size := m.collectionPage()
		if key == "left" || key == "h" || key == "pgup" {
			size = -size
		}
		if next := start + size; next >= 0 && next < len(rows) {
			c.cursor = next + 1
		}
	case "enter":
		if c.cursor == 0 {
			if c.likesFailure.label != "" && !c.likesFailure.retry {
				return m, nil
			}
			if c.likes == nil {
				c.pendingLikes = true
				cmd := m.loadLikes()
				return m, cmd
			}
			cmd := m.openLikes()
			return m, cmd
		} else {
			ref := rows[c.cursor-1].ref
			if ref == nil {
				c.notice = collectionFailure{label: "Playlist unavailable"}
				return m, nil
			}
			c.notice = collectionFailure{}
			cmd := m.openRef(ref)
			return m, cmd
		}
	default:
		return m, nil
	}
	if c.cursor != previous {
		c.pendingLikes = false
		c.notice = collectionFailure{}
	}
	return m, nil
}

func (m SourceModel) renderCollection() string {
	// Keep the previous frame until the cached result reaches the update loop.
	if m.opening != nil && m.opening.cached {
		m.opening = nil
	}
	c := m.collection
	if c.uid <= 0 {
		prompt := "Sign in to browse your collection."
		style := m.theme.primary
		if c.expired {
			prompt = "Session expired. Sign in again."
			style = m.theme.failure
		}
		return style.Render(ansi.Wrap(prompt, m.width, "")) + "\n" +
			m.theme.muted.Render(ansi.Wrap("You can still paste a link.", m.width, "")) + "\n\n" +
			m.tabHints(m.theme.key.Render("Enter")+"  "+m.theme.active.Render("[ Paste URL ]"))
	}
	heading := func(title string) string {
		label := m.theme.divider.Render("── ") + m.theme.key.Render(title) + " "
		width := m.width - lipgloss.Width(label)
		return label + m.theme.divider.Render(strings.Repeat("─", width))
	}
	if c.help {
		title := heading("COLLECTION KEYS")
		quit := " " + m.quitHint()
		lines := []string{ansi.Truncate(title, m.width-lipgloss.Width(quit), "") + quit}
		filter := "Filter names"
		if m.width >= 34 {
			filter = "Filter playlist titles"
		}
		for _, row := range [][2]string{
			{"↑ ↓  k j", "Move"},
			{"← h PgUp", "Prev page"},
			{"→ l f PgDn", "Next page"},
			{"Home / End", "Likes / last"},
			{"/", filter},
			{"Enter", "Apply / open"},
			{"Esc", "Cancel / clear"},
			{"r", "Retry"},
			{"? / Esc", "Close help"},
			{"Shift+Tab", "Back to URL"},
		} {
			lines = append(lines, m.theme.key.Render(row[0])+strings.Repeat(" ", 12-lipgloss.Width(row[0]))+m.theme.primary.Render(row[1]))
		}
		if m.width >= 48 && len(lines)+3+sourceMastheadRows <= m.height {
			lines = append(lines, "",
				m.theme.muted.Render("Counts show source totals, not queue size."),
				m.theme.muted.Render("Press D in the queue to start downloading."))
		}
		return strings.Join(lines, "\n")
	}
	rows := c.rows()
	start, size := m.collectionPage()
	end := min(start+size, len(rows))
	section := m.playlistHeading(heading("MY PLAYLISTS"), start, end, len(rows))
	lines := []string{heading("FAVORITES"), m.collectionRow(0, likedIcon, collectionPlaylist{title: likedTitle})}
	if m.height >= 12 {
		lines = append(lines, "")
	}
	lines = append(lines, section)
	pageEnd := len(lines) + size
	for i, p := range rows[start:end] {
		lines = append(lines, m.collectionRow(start+i+1, "♪", p))
	}
	canRetryList := m.opening == nil && !c.notice.retry
	switch {
	case c.listRead != nil:
		lines = append(lines, m.theme.muted.Render("    Loading..."))
	case c.listFailure.label != "":
		retry := ""
		if c.listFailure.retry && canRetryList {
			retry = "  " + m.theme.key.Render("r") + " Retry"
		}
		lines = append(lines, m.theme.failure.Render(ansi.Truncate(c.listFailure.label, m.width-lipgloss.Width(retry), "…"))+retry)
	case c.playlists == nil && !canRetryList:
		lines = append(lines, m.theme.muted.Render("    Not loaded"))
	case c.playlists == nil:
		lines = append(lines, m.theme.muted.Render("r  Load playlists"))
	case len(c.playlists) == 0:
		lines = append(lines, m.theme.muted.Render("    No playlists yet"))
	case len(rows) == 0:
		lines = append(lines, m.theme.muted.Render("    No matches"))
	}
	for len(lines) < pageEnd {
		lines = append(lines, "")
	}
	return strings.Join(append(lines, m.theme.divider.Render(strings.Repeat("─", m.width)), m.collectionHints()), "\n")
}

func (m SourceModel) playlistHeading(rule string, start, end, total int) string {
	c := m.collection
	filtered := c.filter.Focused() || c.matches != nil
	pager := ""
	if total > 0 {
		pager = fmt.Sprintf(" %d–%d of %d", start+1, end, total)
	}
	if filtered {
		pager = fmt.Sprintf(" %d / %d", total, len(c.playlists))
	}
	if !c.filter.Focused() {
		if start > 0 {
			pager = " ‹" + pager
		}
		if end < total {
			pager += " ›"
		}
	}
	width := m.width - lipgloss.Width(pager)
	if !filtered {
		if width < lipgloss.Width("── MY PLAYLISTS ") {
			return rule
		}
		return ansi.Truncate(rule, width, "") + m.theme.muted.Render(pager)
	}
	label := m.theme.key.Render("── MY PLAYLISTS ")
	if width-lipgloss.Width(label) < 10 {
		label = ""
	}
	width -= lipgloss.Width(label)
	var field string
	if c.filter.Focused() {
		c.filter.SetWidth(max(1, width-3))
		refreshInputViewport(&c.filter)
		field = c.filter.View()
	} else {
		field = m.theme.primary.Render(ansi.Truncate("/ "+c.filter.Value(), width, "…"))
	}
	return label + field + strings.Repeat(" ", max(0, width-lipgloss.Width(field))) + m.theme.muted.Render(pager)
}

func (m SourceModel) collectionHints() string {
	c := m.collection
	rows := c.rows()
	key := m.theme.key.Render
	var keys string
	switch {
	case m.opening != nil || c.pendingLikes:
		keys = key("Esc") + " Cancel"
	case c.notice.label != "":
		keys = key("Esc") + " Dismiss"
		if c.notice.retry && !m.inlineRetry() {
			keys = key("r") + " Retry  " + keys
		}
	case c.filter.Focused():
		keys = key("Esc") + " Clear"
		if len(rows) > 0 {
			keys = key("Enter") + " Apply  " + keys
		}
	default:
		var hints []string
		if m.width >= 60 && len(rows) > 0 {
			hints = append(hints, key("↑↓←→"))
		}
		if c.cursor != 0 || c.likes != nil || c.likesRead != nil {
			hints = append(hints, key("Enter")+" Open")
		}
		switch {
		case c.listRead != nil || c.likesRead != nil:
			hints = append(hints, key("Esc")+" Cancel")
		case c.matches != nil:
			hints = append(hints, key("Esc")+" Clear")
		case len(rows) > 0:
			hints = append(hints, key("/")+" Filter")
		}
		room := m.width - lipgloss.Width(strings.Join(hints, "  "))
		if room >= len("  ? Help") {
			hints = append(hints, key("?")+" Help")
		} else if room >= len("  ?") {
			hints = append(hints, key("?"))
		}
		keys = strings.Join(hints, "  ")
	}
	if lipgloss.Width(keys) > m.width {
		keys = strings.TrimSuffix(strings.TrimSuffix(keys, " Cancel"), " Clear")
	}
	return m.tabHints(keys)
}

func trackCountLabel(count int) string {
	if count == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", count)
}

const likedIcon = "❤\ufe0e"
const likedTitle = "Liked Tracks"

// Leave space for the source name. Narrow screens put the action in the footer.
func (m SourceModel) inlineRetry() bool {
	return m.width >= lipgloss.Width("> "+likedIcon+"  ")+len(likedTitle)+1+lipgloss.Width(m.collection.notice.label+"  r Retry")
}

func (m SourceModel) collectionRow(index int, icon string, p collectionPlaylist) string {
	c := m.collection
	selected := index == c.cursor && !c.filter.Focused()
	pointer, style := "  ", m.theme.primary
	muted, failure, match := m.theme.muted, m.theme.failure, m.theme.active.Underline(true)
	if selected {
		pointer, style = "> ", m.theme.focusedControl
		muted = muted.Background(m.theme.surface)
		failure = failure.Background(m.theme.surface)
		match = match.Background(m.theme.surface)
	}
	prefix := pointer + icon + "  "
	available := m.width - lipgloss.Width(prefix)
	// Reserve a readable source name and one space before secondary text.
	detailWidth := available - len(likedTitle) - 1
	maxDetail := available - len("Likes") - 1
	if index == 0 && c.likes != nil {
		p.count = new(len(c.likes))
	}
	var count, suffix string
	if p.count != nil {
		label := trackCountLabel(*p.count)
		if len(label) > maxDetail || index == 0 && len(label) > detailWidth {
			label = strconv.Itoa(*p.count)
		}
		count = muted.Render(ansi.Truncate(label, maxDetail, "…"))
	}
	switch {
	case selected && m.opening != nil:
		label := "Loading..."
		if m.opening.likes != nil {
			count = ""
			progress := fmt.Sprintf("%d/%d", c.likesProgress.done, len(c.likes))
			label = "Metadata " + progress
			if len(label) > detailWidth {
				label = progress
			}
		} else if len(label) > maxDetail {
			label = "Loading"
		}
		if len(label)+2 <= detailWidth {
			m.spinner.Style = muted
			suffix = m.spinner.View() + muted.Render(" ")
		}
		suffix += muted.Render(ansi.Truncate(label, maxDetail, "…"))
	case selected && c.notice.label != "":
		if c.notice.label == "Empty playlist" || c.notice.label == "No liked tracks" {
			failure = muted
			count = ""
		}
		label := c.notice.label
		if c.notice.compact != "" {
			count = ""
			if len(label) > maxDetail {
				label = c.notice.compact
			}
		}
		suffix = failure.Render(ansi.Truncate(label, maxDetail, "…"))
		if c.notice.retry && m.inlineRetry() {
			suffix += muted.Render("  r Retry")
		}
	case index == 0 && count == "":
		suffix = m.likesStatus(detailWidth, muted, failure)
	case count == "":
		suffix = muted.Render("—")
	}
	if suffix == "" {
		suffix = count
	} else if count != "" && lipgloss.Width(suffix)+2+lipgloss.Width(count) <= detailWidth {
		suffix += muted.Render("  ") + count
	}
	width := available - lipgloss.Width(suffix)
	if index == 0 && width <= len(p.title) {
		p.title = "Likes"
	}
	title := p.renderTitle(width-1, style, match)
	return style.Render(prefix) + title + style.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(title)))) + suffix
}

func (m SourceModel) likesStatus(width int, muted, failure lipgloss.Style) string {
	c := m.collection
	switch {
	case c.likesRead != nil:
		label := "Loading..."
		if len(label) > width {
			label = "Loading"
		}
		return muted.Render(label)
	case c.likesFailure.label != "":
		action := ""
		if c.likesFailure.retry && m.opening == nil && !c.filter.Focused() {
			if !c.canReloadPlaylists() && !c.notice.retry {
				action = " r Retry"
			} else if c.cursor == 0 {
				action = " Enter Retry"
			}
		}
		label := c.likesFailure.label
		if len(label)+len(action) > width {
			if action != "" {
				label = "!"
				if len(action)+1 > width {
					action = strings.TrimSuffix(action, " Retry")
				}
			} else {
				label = "Failed"
			}
		}
		suffix := failure.Render(label)
		if action != "" {
			suffix += muted.Render(action)
		}
		return suffix
	case m.opening != nil || c.filter.Focused() || c.cursor != 0:
		if len("Not loaded") > width {
			return muted.Render("Unloaded")
		}
		return muted.Render("Not loaded")
	default:
		if len("Enter Load") > width {
			return muted.Render("Enter")
		}
		return muted.Render("Enter Load")
	}
}
