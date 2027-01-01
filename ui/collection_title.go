package ui

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (p collectionPlaylist) renderTitle(width int, normal, highlight lipgloss.Style) string {
	if len(p.matched) == 0 && lipgloss.Width(p.title) <= width {
		return normal.Render(p.title)
	}

	// Bubbles indexes runes. Never split a grapheme at a style or clipping boundary.
	type cluster struct {
		end, width       int
		matched, visible bool
	}
	var chars []cluster
	offset := 0
	for rest := p.title; rest != ""; {
		text, cells := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		offset += utf8.RuneCountInString(text)
		matched := false
		for len(p.matched) > 0 && p.matched[0] < offset {
			matched = true
			p.matched = p.matched[1:]
		}
		rest = rest[len(text):]
		chars = append(chars, cluster{end: len(p.title) - len(rest), width: cells, matched: matched})
	}

	// Each hidden span costs one ellipsis. Reveal matches first, then both ends.
	left := width - 1
	show := func(i int) {
		if chars[i].visible {
			return
		}
		cost := chars[i].width - 1
		if i > 0 && !chars[i-1].visible {
			cost++
		}
		if i+1 < len(chars) && !chars[i+1].visible {
			cost++
		}
		if cost <= left {
			chars[i].visible = true
			left -= cost
		}
	}
	for i, c := range chars {
		if c.matched {
			show(i)
		}
	}
	for i := 0; i < (len(chars)+1)/2; i++ {
		show(i)
		show(len(chars) - 1 - i)
	}

	var out strings.Builder
	start := 0
	for i, c := range chars {
		if i+1 < len(chars) && c.visible == chars[i+1].visible && (!c.visible || c.matched == chars[i+1].matched) {
			continue // Render contiguous runs together.
		}
		switch {
		case !c.visible:
			out.WriteString(normal.Render("…"))
		case c.matched:
			out.WriteString(highlight.Render(p.title[start:c.end]))
		default:
			out.WriteString(normal.Render(p.title[start:c.end]))
		}
		start = c.end
	}
	return out.String()
}
