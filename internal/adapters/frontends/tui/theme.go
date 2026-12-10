package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

const (
	glyphUser      = "›"
	glyphAssistant = "◆"
	glyphCommand   = "$"
	glyphResult    = "↳"
	glyphError     = "✗"
	glyphNotice    = "!"
	ruleChar       = "─"
	approvalRule   = "┃"
	separator      = " · "
	ellipsis       = "…"
)

type palette struct {
	accent    color.Color
	user      color.Color
	assistant color.Color
	command   color.Color
	muted     color.Color
	success   color.Color
	warning   color.Color
	danger    color.Color
	rule      color.Color
}

var darkPalette = palette{
	accent:    lipgloss.Color("#C3E84F"),
	user:      lipgloss.Color("#F4A65D"),
	assistant: lipgloss.Color("#E9D86A"),
	command:   lipgloss.Color("#7FC8E6"),
	muted:     lipgloss.Color("#8E9187"),
	success:   lipgloss.Color("#93D69A"),
	warning:   lipgloss.Color("#F2C14E"),
	danger:    lipgloss.Color("#EF7A6E"),
	rule:      lipgloss.Color("#43473D"),
}

var lightPalette = palette{
	accent:    lipgloss.Color("#4F7A00"),
	user:      lipgloss.Color("#B4500E"),
	assistant: lipgloss.Color("#8A6D00"),
	command:   lipgloss.Color("#1D6A8F"),
	muted:     lipgloss.Color("#6B6F66"),
	success:   lipgloss.Color("#2D7A35"),
	warning:   lipgloss.Color("#946200"),
	danger:    lipgloss.Color("#B83226"),
	rule:      lipgloss.Color("#C8CBC0"),
}

type theme struct {
	plain     lipgloss.Style
	strong    lipgloss.Style
	accent    lipgloss.Style
	user      lipgloss.Style
	assistant lipgloss.Style
	command   lipgloss.Style
	muted     lipgloss.Style
	faint     lipgloss.Style
	success   lipgloss.Style
	warning   lipgloss.Style
	danger    lipgloss.Style
	rule      lipgloss.Style
}

func newTheme(dark bool, convert func(color.Color) color.Color) theme {
	p := lightPalette
	if dark {
		p = darkPalette
	}
	paint := func(c color.Color) lipgloss.Style {
		s := lipgloss.NewStyle()
		if c = convert(c); c != nil {
			s = s.Foreground(c)
		}
		return s
	}
	return theme{
		plain:     lipgloss.NewStyle(),
		strong:    lipgloss.NewStyle().Bold(true),
		accent:    paint(p.accent).Bold(true),
		user:      paint(p.user).Bold(true),
		assistant: paint(p.assistant).Bold(true),
		command:   paint(p.command),
		muted:     paint(p.muted),
		faint:     paint(p.muted).Faint(true),
		success:   paint(p.success),
		warning:   paint(p.warning),
		danger:    paint(p.danger),
		rule:      paint(p.rule),
	}
}
