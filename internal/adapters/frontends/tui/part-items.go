package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type askedItems struct {
	about screen.Status
	texts map[string]screen.ShortText
}

func (m *model) itemTexts() map[string]screen.ShortText {
	status := m.status()
	if m.asked.texts != nil && m.asked.about == status {
		return m.asked.texts
	}
	texts := make(map[string]screen.ShortText, len(m.cfg.Items))
	for _, item := range m.cfg.Items {
		texts[item.Name] = item.Draw(status)
	}
	if len(m.others.names) > 0 {
		for name, text := range m.cfg.Others.Texts() {
			texts[name] = m.otherText(text)
		}
	}
	m.asked = askedItems{about: status, texts: texts}
	return texts
}

func (m *model) otherText(given screen.ShortText) screen.ShortText {
	var text screen.ShortText
	for _, form := range given.Forms {
		shown := strings.TrimSpace(strings.ReplaceAll(m.revealLine(form.Text), strings.TrimSpace(separator), "-"))
		if shown == "" {
			continue
		}
		form.Text = extensionMarked(shown)
		text.Forms = append(text.Forms, form)
	}
	return text
}

func extensionMarked(text string) string {
	return glyphHook + " " + text
}

type placedItem struct {
	forms  []screen.Form
	at     int
	text   string
	width  int
	shared bool
	label  *lipgloss.Style
}

const gone = -1

func placed(forms []screen.Form) placedItem {
	if len(forms) == 0 {
		return placedItem{at: gone}
	}
	return placedItem{forms: forms, text: forms[0].Text, width: cellWidth(forms[0].Text)}
}

func (i *placedItem) show(at int, text string) {
	i.at, i.text, i.width = at, text, cellWidth(text)
}

func (i *placedItem) within(room int, mayCut bool) {
	for at, form := range i.forms {
		switch {
		case !form.MayCut && cellWidth(form.Text) <= room:
			i.show(at, form.Text)
			return
		case form.MayCut && mayCut:
			i.show(at, fit(form.Text, room))
			return
		}
	}
	i.show(gone, "")
}

func (i *placedItem) shows(form string) bool {
	return i.at != gone && i.forms[i.at].Name == form
}

func (i *placedItem) giveUpForm() {
	if next := i.at + 1; next < len(i.forms) {
		i.show(next, i.forms[next].Text)
		return
	}
	i.show(gone, "")
}

func (i *placedItem) role() screen.Role {
	if i.at == gone {
		return screen.Plain
	}
	return i.forms[i.at].Role
}

type placedLine struct {
	names []string
	items []placedItem
}

func (m *model) place(l screen.Line, texts map[string]screen.ShortText) placedLine {
	line := placedLine{names: l.Names()}
	line.items = make([]placedItem, 0, len(line.names))
	for _, name := range line.names {
		item := placed(texts[name].Forms)
		switch name {
		case screen.ReadOnly:
			item = m.readOnlyLabel()
		case screen.Autopilot:
			item = m.autopilotLabel()
		}
		line.items = append(line.items, item)
	}
	return line
}

func (p placedLine) giveWay(order []screen.Step, free func() int, room int) {
	for _, step := range order {
		item := &p.items[slices.Index(p.names, step.Item)]
		fits := free() >= 0
		switch {
		case step.Share > 0:
			if item.shared = !fits; item.shared {
				item.within(room/step.Share, true)
			}
		case step.Form != "":
			for free() < 0 && item.shows(step.Form) {
				item.giveUpForm()
			}
		case !fits || item.shared:
			item.within(item.width+free(), fits)
		}
	}
}

func (p placedLine) width(from, count int) int {
	width := 0
	for _, item := range p.items[from : from+count] {
		if item.text == "" {
			continue
		}
		if width > 0 {
			width += cellWidth(separator)
		}
		width += item.width
	}
	return width
}

func (p placedLine) spans(from, count int, style func(placedItem) lipgloss.Style) []span {
	out := make([]span, 0, count)
	for _, item := range p.items[from : from+count] {
		out = append(out, span{item.text, style(item)})
	}
	return out
}

func (th theme) role(r screen.Role) lipgloss.Style {
	switch r {
	case screen.Muted:
		return th.muted
	case screen.Active:
		return th.accentRegular
	case screen.Warning:
		return th.warning
	case screen.Good:
		return th.success
	case screen.FromUser:
		return th.fromUser
	case screen.FromModel:
		return th.assistant
	case screen.Code:
		return th.code
	case screen.Rule:
		return th.rule
	}
	return th.plain
}

func (th theme) onLine(item placedItem) lipgloss.Style {
	if item.label != nil {
		return *item.label
	}
	return th.role(item.role())
}

func (th theme) inGray(item placedItem) lipgloss.Style {
	switch {
	case item.label != nil:
		return th.fixed().muted
	case item.role() == screen.Warning:
		return th.warning
	}
	return th.muted
}
