package ui

import (
	"image/color"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// Models select an immutable palette. Terminals that never reply keep the dark one.
var (
	darkTheme  = newTheme(true)
	lightTheme = newTheme(false)
)

type theme struct {
	primary, muted, accent, active, key, divider, success, failure lipgloss.Style
	selected, selectedNumber, selectedArtist, focusedControl       lipgloss.Style
	surface                                                        color.Color
	input                                                          textinput.Styles
}

func newTheme(dark bool) *theme {
	pick := lipgloss.LightDark(dark)
	fg := func(light, night string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(pick(lipgloss.Color(light), lipgloss.Color(night)))
	}
	t := &theme{
		primary: fg("#202434", "#E8EDF5"),
		muted:   fg("#51596B", "#8E98AA"),
		accent:  fg("#861566", "#E46AC4"),
		active:  fg("#94145F", "#F29AD6").Bold(true),
		key:     fg("#68305B", "#D5B7D0").Bold(true),
		divider: fg("#808595", "#5F6573"),
		success: fg("#116437", "#A8DFB0"),
		failure: fg("#AE1436", "#FF7D93"),
		surface: pick(lipgloss.Color("#F6DDF0"), lipgloss.Color("#3B2C40")),
		input:   textinput.DefaultStyles(dark),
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

func (t *theme) renderScreenHeader(section, title string) string {
	return lipgloss.JoinHorizontal(
		lipgloss.Center,
		t.accent.Bold(true).Render("yamdl"),
		t.divider.Render("  //  "),
		t.muted.Bold(true).Render(section),
	) + "\n" + t.primary.Bold(true).Render(title)
}
