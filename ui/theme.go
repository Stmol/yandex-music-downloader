package ui

import (
	"image/color"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// Models select an immutable palette. Terminals that never reply keep the dark one.
var (
	darkTheme  = newTheme(true)
	lightTheme = newTheme(false)
)

type theme struct {
	logo                                                                        string
	primary, muted, accent, active, key, divider, success, failure, unavailable lipgloss.Style
	selected, selectedNumber, selectedArtist, focusedControl                    lipgloss.Style
	surface                                                                     color.Color
	input                                                                       textinput.Styles
}

func newTheme(dark bool) *theme {
	pick := lipgloss.LightDark(dark)
	fg := func(light, night string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(pick(lipgloss.Color(light), lipgloss.Color(night)))
	}
	t := &theme{
		logo: renderLogo(
			pick(lipgloss.Color("#C12778"), lipgloss.Color("#FF91CE")),
			pick(lipgloss.Color("#7842CB"), lipgloss.Color("#BB9AFF")),
		),
		primary:     fg("#202434", "#E8EDF5"),
		muted:       fg("#51596B", "#8E98AA"),
		accent:      fg("#861566", "#E46AC4"),
		active:      fg("#94145F", "#F29AD6").Bold(true),
		key:         fg("#68305B", "#D5B7D0").Bold(true),
		divider:     fg("#808595", "#5F6573"),
		success:     fg("#116437", "#A8DFB0"),
		failure:     fg("#AE1436", "#FF7D93"),
		unavailable: fg("#765900", "#D5AA23"),
		surface:     pick(lipgloss.Color("#F6DDF0"), lipgloss.Color("#3B2C40")),
		input:       textinput.DefaultStyles(dark),
	}
	t.selected = t.primary.Background(t.surface)
	t.selectedNumber = t.accent.Background(t.surface).Bold(true)
	t.selectedArtist = fg("#43495C", "#B7C1D1").Background(t.surface)
	t.focusedControl = fg("#202434", "#FFF7FF").Background(t.surface).Bold(true)
	t.input.Focused.Prompt = t.accent.Bold(true)
	t.input.Focused.Placeholder = t.muted
	t.input.Focused.Text = t.primary
	t.input.Blurred = t.input.Focused
	t.input.Blurred.Prompt = t.muted
	t.input.Cursor.Color = t.accent.GetForeground()
	return t
}

func renderLogo(pink, violet color.Color) string {
	const top = "█▄█ █▀█ █▄ ▄█ █▀▄ █"
	const bottom = " █  █▀█ █ ▀ █ █▄▀ █▄▄"
	gradient := lipgloss.Blend1D(lipgloss.Width(bottom), pink, violet)
	style := lipgloss.NewStyle().Bold(true)
	var logo strings.Builder
	for row, line := range []string{top, bottom} {
		if row > 0 {
			logo.WriteByte('\n')
		}
		for x, ch := range []rune(line) {
			if ch == ' ' {
				logo.WriteByte(' ')
				continue
			}
			shade := gradient[x]
			if row > 0 {
				shade = lipgloss.Darken(shade, 0.18)
			}
			logo.WriteString(style.Foreground(shade).Render(string(ch)))
		}
	}
	return logo.String()
}

func (t *theme) renderScreenHeader(title string) string {
	return t.logo + "\n\n" + t.primary.Bold(true).Render(title)
}
