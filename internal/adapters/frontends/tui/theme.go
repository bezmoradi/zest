package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	glyphDone    = "✓"
	glyphRunning = "•"
	ruleChar     = "─"
	separator    = " · "
	ellipsis     = "…"
)

var ownOfTerminal color.RGBA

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

var highContrastDark = palette{
	accent:    mustHex("#B4FF3C"),
	user:      mustHex("#FFB86B"),
	assistant: mustHex("#FFE873"),
	command:   mustHex("#7DE3FF"),
	muted:     mustHex("#CFCFCF"),
	success:   mustHex("#6CFF9A"),
	warning:   mustHex("#FFD84D"),
	danger:    mustHex("#FFA8A8"),
	rule:      mustHex("#9A9A9A"),
}

var highContrastLight = palette{
	accent:    mustHex("#2C4F00"),
	user:      mustHex("#843800"),
	assistant: mustHex("#5E4A00"),
	command:   mustHex("#004A6E"),
	muted:     mustHex("#3A3A3A"),
	success:   mustHex("#0F5419"),
	warning:   mustHex("#5F4200"),
	danger:    mustHex("#9A1810"),
	rule:      mustHex("#5A5A5A"),
}

var calmDark = palette{
	accent:    mustHex("#AFC38A"),
	user:      mustHex("#D8AE8C"),
	assistant: mustHex("#D3C795"),
	command:   mustHex("#98BCCB"),
	muted:     mustHex("#A0A29C"),
	success:   mustHex("#9CC4A1"),
	warning:   mustHex("#D6BF86"),
	danger:    mustHex("#D99A91"),
	rule:      mustHex("#7A7D76"),
}

var calmLight = palette{
	accent:    mustHex("#536B37"),
	user:      mustHex("#8F5634"),
	assistant: mustHex("#6E6131"),
	command:   mustHex("#3A6475"),
	muted:     mustHex("#62655F"),
	success:   mustHex("#3D6844"),
	warning:   mustHex("#755C2A"),
	danger:    mustHex("#99463E"),
	rule:      mustHex("#7F827B"),
}

type theme struct {
	plain         lipgloss.Style
	strong        lipgloss.Style
	accent        lipgloss.Style
	user          lipgloss.Style
	fromUser      lipgloss.Style
	assistant     lipgloss.Style
	command       lipgloss.Style
	accentRegular lipgloss.Style
	muted         lipgloss.Style
	faint         lipgloss.Style
	success       lipgloss.Style
	warning       lipgloss.Style
	danger        lipgloss.Style
	rule          lipgloss.Style
	code          lipgloss.Style
	removed       lipgloss.Style
	noColor       bool
	plainCode     bool
	keyword       lipgloss.Style
	name          lipgloss.Style
	str           lipgloss.Style
	number        lipgloss.Style
	comment       lipgloss.Style
	builtIn       *theme
	lists         *rowLook
	reports       *rowLook
	row           *rowLook
}

type rowLook struct {
	sign     string
	mark     lipgloss.Style
	selected lipgloss.Style
	name     lipgloss.Style
	value    lipgloss.Style
	note     lipgloss.Style
	inUse    lipgloss.Style
	title    lipgloss.Style
}

func newTheme(t Theme, dark bool, convert func(color.Color) color.Color) theme {
	th := t.palette(dark).styles(convert)
	if t.fromFile {
		builtIn := builtInColors[0].palette(dark).styles(convert)
		th.command, th.warning, th.danger, th.builtIn = builtIn.command, builtIn.warning, builtIn.danger, &builtIn
	}
	return th
}

func (th theme) withRows(l *look) theme {
	words := func(kind screen.Kind, slot screen.Slot) lipgloss.Style { return l.pattern(kind, slot).words }
	picked := l.pattern(screen.ListRow, screen.RowSelected)
	th.lists = &rowLook{
		sign: picked.indent + picked.leads().text, mark: picked.mark, selected: picked.words,
		name: words(screen.ListRow, screen.RowName), value: words(screen.ListRow, screen.RowValue), note: words(screen.ListRow, screen.RowNote),
		inUse: words(screen.ListRow, screen.RowInUse), title: words(screen.ListRow, screen.RowTitle),
	}
	reports := *th.lists
	reports.name, reports.value = words(screen.ReportRow, screen.RowName), words(screen.ReportRow, screen.RowValue)
	reports.note, reports.title = words(screen.ReportRow, screen.RowNote), words(screen.ReportRow, screen.RowTitle)
	th.reports = &reports
	return th
}

func (th theme) inList() theme {
	return th.inRows(th.lists)
}

func (th theme) aboveList() theme {
	th.strong = th.lists.title
	return th
}

func (th theme) inReport() theme {
	return th.inRows(th.reports)
}

func (th theme) ownRows() theme {
	return th.fixed().inList()
}

func (th theme) inRows(l *rowLook) theme {
	th.row = l
	th.plain, th.muted, th.accentRegular, th.strong = l.value, l.note, l.inUse, l.title
	return th
}

func (t Theme) palette(dark bool) palette {
	if dark {
		return t.dark
	}
	return t.light
}

func (th theme) fixed() theme {
	if th.builtIn == nil {
		return th
	}
	return *th.builtIn
}

func (th theme) of(k kind) theme {
	if k&fixedColors != 0 {
		return th.fixed()
	}
	switch k &^ exact {
	case asWarning, asError, asCommand:
		return th.fixed()
	}
	return th
}

func (p palette) styles(convert func(color.Color) color.Color) theme {
	paint := func(rgba color.RGBA) lipgloss.Style {
		s := lipgloss.NewStyle()
		if c := convert(rgba); c != nil && rgba != ownOfTerminal {
			s = s.Foreground(c)
		}
		return s
	}
	th := theme{
		plain:         lipgloss.NewStyle(),
		strong:        lipgloss.NewStyle().Bold(true),
		accent:        paint(p.accent).Bold(true),
		user:          paint(p.user).Bold(true),
		fromUser:      paint(p.user),
		assistant:     paint(p.assistant),
		command:       paint(p.command),
		accentRegular: paint(p.accent),
		muted:         paint(p.muted),
		faint:         paint(p.muted).Faint(true),
		success:       paint(p.success),
		warning:       paint(p.warning),
		danger:        paint(p.danger),
		rule:          paint(p.rule),
		code:          paint(p.command),
		removed:       paint(p.danger),
		noColor:       convert(p.command) == nil,
		keyword:       paint(p.accent),
		name:          paint(p.user),
		str:           paint(p.success),
		number:        paint(p.warning),
		comment:       paint(p.muted).Italic(true),
	}
	own := ownRowLook(th)
	th.lists, th.reports = &own, &own
	return th
}

func sameLook(one, other lipgloss.Style) bool {
	return one.GetForeground() == other.GetForeground() && one.GetBold() == other.GetBold() &&
		one.GetItalic() == other.GetItalic() && one.GetFaint() == other.GetFaint()
}

func drawnPlain(style lipgloss.Style) bool {
	_, uncolored := style.GetForeground().(lipgloss.NoColor)
	return uncolored && !style.GetBold() && !style.GetItalic() && !style.GetFaint()
}
