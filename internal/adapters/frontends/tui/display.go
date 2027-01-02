package tui

import (
	"io"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	ContextUsageAlways = "always"
	ContextUsageOff    = "off"
)

type Display struct {
	ContextUsage    string
	Suggestions     bool
	HighlightCode   bool
	PasteChipLines  int
	PasteChipChars  int
	ResumedMessages int
	ResumedLines    int
	MostUsed        int
	CommandsKey     string
	Keys            screen.Shortcuts
	ModesPlace      string
}

func (m *model) paint() theme {
	th := newTheme(m.theme, m.dark, m.convert)
	th = th.withRows(newLook(th, m.conversation, m.wideSymbols))
	th.plainCode = !m.cfg.Display.HighlightCode
	return th
}

func (m *model) repaint() {
	m.th, m.layout = m.paint(), m.arranged()
	m.look, m.fixedLook = newLook(m.th, m.conversation, m.wideSymbols), newLook(m.th.fixed(), m.cfg.Conversation, m.wideSymbols)
}

func (m *model) takeLook() {
	drawing, err := screen.RestyleOver(m.cfg.Conversation, m.answers.now, m.theme.changed)
	if err != nil {
		m.commitError("couldn't use the look of answers of an extension with theme " + m.reveal(m.theme.Name()) + ": " + m.errorText(err))
		drawing = m.theme.conversation
	}
	m.conversation = drawing
}

func (m *model) onLight() bool {
	if m.theme.fromFile {
		return m.theme.appearance == appearanceLight
	}
	return !m.dark
}

func (m *model) useColorsOfOutput() {
	m.convert = lipgloss.Writer.Profile.Convert
	m.restyle()
}

func (m *model) printWithInput(out io.Writer, status screen.Status) error {
	texts := make(map[string]screen.ShortText, len(m.cfg.Items))
	for _, item := range m.cfg.Items {
		texts[item.Name] = item.Draw(status)
	}
	var rows []string
	for _, message := range m.queue {
		rows = append(rows, message.draw())
	}
	rows = slices.Concat(rows, []string{""}, m.linesOf(m.layout.Rows.Above, texts), []string{typedLine(m.th, "")}, m.linesOf(m.layout.Rows.Below, texts))
	_, err := lipgloss.Fprintln(out, m.plain(strings.Join(rows, "\n")))
	return err
}

func (m *model) arranged() screen.Layout {
	return m.theme.layout.With(m.others.names).WithModes(screen.Side(m.cfg.Display.ModesPlace))
}

func (m *model) inFixedColors(draw func() []string) []string {
	own := m.th
	m.th = own.fixed()
	defer func() { m.th = own }()
	return draw()
}

func (m *model) displayChanges(to Display) []string {
	was := m.cfg.Display
	var changed []string
	for _, v := range []struct{ key, before, now string }{
		{"ui.context_usage", was.ContextUsage, to.ContextUsage},
		{"ui.suggestions", strconv.FormatBool(was.Suggestions), strconv.FormatBool(to.Suggestions)},
		{"ui.highlight_code", strconv.FormatBool(was.HighlightCode), strconv.FormatBool(to.HighlightCode)},
		{"ui.paste_chip_lines", strconv.Itoa(was.PasteChipLines), strconv.Itoa(to.PasteChipLines)},
		{"ui.paste_chip_chars", strconv.Itoa(was.PasteChipChars), strconv.Itoa(to.PasteChipChars)},
		{"ui.resumed_messages", strconv.Itoa(was.ResumedMessages), strconv.Itoa(to.ResumedMessages)},
		{"ui.resumed_lines", strconv.Itoa(was.ResumedLines), strconv.Itoa(to.ResumedLines)},
		{"ui.most_used", strconv.Itoa(was.MostUsed), strconv.Itoa(to.MostUsed)},
		{screen.KeyOfCommands, was.CommandsKey, to.CommandsKey},
		{"ui.modes_place", was.ModesPlace, to.ModesPlace},
	} {
		if v.before != v.now {
			changed = append(changed, m.changedTo(v.key, v.now))
		}
	}
	for _, own := range screen.OwnKeys() {
		if was.Keys.Of(own.Action) != to.Keys.Of(own.Action) {
			changed = append(changed, own.InSentence()+" "+to.Keys.Shown(own.Action))
		}
	}
	return changed
}
