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
	glyphSelected  = "▸"
	ruleChar       = "─"
	approvalRule   = "┃"
	separator      = " · "
	ellipsis       = "…"
)

type palette struct {
	accent    color.RGBA
	user      color.RGBA
	assistant color.RGBA
	command   color.RGBA
	muted     color.RGBA
	success   color.RGBA
	warning   color.RGBA
	danger    color.RGBA
	rule      color.RGBA
}

var darkPalette = palette{
	accent:    mustHex("#C3E84F"),
	user:      mustHex("#F4A65D"),
	assistant: mustHex("#E9D86A"),
	command:   mustHex("#7FC8E6"),
	muted:     mustHex("#8E9187"),
	success:   mustHex("#93D69A"),
	warning:   mustHex("#F2C14E"),
	danger:    mustHex("#EF7A6E"),
	rule:      mustHex("#43473D"),
}

var lightPalette = palette{
	accent:    mustHex("#4F7A00"),
	user:      mustHex("#B4500E"),
	assistant: mustHex("#8A6D00"),
	command:   mustHex("#1D6A8F"),
	muted:     mustHex("#6B6F66"),
	success:   mustHex("#2D7A35"),
	warning:   mustHex("#946200"),
	danger:    mustHex("#B83226"),
	rule:      mustHex("#C8CBC0"),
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
	heading   lipgloss.Style
	emphasis  lipgloss.Style
	code      lipgloss.Style
	noColor   bool
	keyword   lipgloss.Style
	name      lipgloss.Style
	str       lipgloss.Style
	number    lipgloss.Style
	comment   lipgloss.Style
}

func newTheme(t Theme, dark bool, convert func(color.Color) color.Color) theme {
	if t.name == "" {
		t = DefaultTheme()
	}
	p := t.light
	if dark {
		p = t.dark
	}
	paint := func(rgba color.RGBA) lipgloss.Style {
		s := lipgloss.NewStyle()
		if c := convert(rgba); c != nil {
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
		heading:   paint(p.accent).Bold(true),
		emphasis:  lipgloss.NewStyle().Italic(true),
		code:      paint(p.command),
		noColor:   convert(p.command) == nil,
		keyword:   paint(p.accent),
		name:      paint(p.user),
		str:       paint(p.success),
		number:    paint(p.warning),
		comment:   paint(p.muted).Italic(true),
	}
}
