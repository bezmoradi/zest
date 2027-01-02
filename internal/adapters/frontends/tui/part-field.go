package tui

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

const (
	hiddenMask = "********"

	zeroWidthNonJoiner = '\u200c'
	zeroWidthJoiner    = '\u200d'

	filterLabel  = "filter: "
	filterMax    = 200
	filterCells  = 25
	filterFewest = 8
)

type lineField struct {
	value  []rune
	at     int
	hidden bool
	words  bool
	limit  int
}

func (f *lineField) set(text string) {
	f.value, f.at = nil, 0
	f.insert(text)
}

func (f *lineField) text() string {
	return string(f.value)
}

func (f *lineField) insert(text string) {
	for _, r := range text {
		if !f.takes(r) || len(f.value) >= f.limit {
			continue
		}
		f.value = slices.Insert(f.value, f.at, r)
		f.at++
	}
}

func (f *lineField) takes(r rune) bool {
	return unicode.IsPrint(r) || f.words && (r == zeroWidthNonJoiner || r == zeroWidthJoiner)
}

func (f *lineField) letterAt(at int) (int, int) {
	if at < 0 || at >= len(f.value) {
		return max(at, 0), len(f.value)
	}
	start, size, _ := letterAround(string(f.value), at)
	return start, start + size
}

func (f *lineField) key(k tea.KeyPressMsg) {
	switch strokeOf(k) {
	case "backspace", "ctrl+h":
		start, _ := f.letterAt(f.at - 1)
		f.cutTo(start)
	case "delete":
		_, end := f.letterAt(f.at)
		f.value = slices.Delete(f.value, f.at, end)
	case "ctrl+u":
		f.cutTo(0)
	case "ctrl+w":
		f.cutTo(f.wordStart())
	case "left":
		start, _ := f.letterAt(f.at - 1)
		f.jump(start)
	case "right":
		_, end := f.letterAt(f.at)
		f.jump(end)
	case "home":
		f.jump(0)
	case "end":
		f.jump(len(f.value))
	default:
		f.insert(k.Text)
	}
}

func (f *lineField) cutTo(start int) {
	f.value = slices.Delete(f.value, start, f.at)
	f.at = start
}

func (f *lineField) wordStart() int {
	i := f.at
	for i > 0 && unicode.IsSpace(f.value[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(f.value[i-1]) {
		i--
	}
	return i
}

func (f *lineField) jump(to int) {
	if !f.hidden {
		f.at = to
	}
}

func (f *lineField) parts(th theme, width int) []span {
	cursor := th.plain.Reverse(true)
	if f.hidden {
		return []span{{hiddenView(len(f.value)), th.plain}, {" ", cursor}}
	}
	under, after := " ", ""
	if f.at < len(f.value) {
		_, next := f.letterAt(f.at)
		under, after = string(f.value[f.at:next]), string(f.value[next:])
	}
	before, mark, room := f.value[:f.at], "", width-cellWidth(under)
	if after != "" {
		room -= cellWidth(ellipsis)
	}
	if cellWidth(string(before)) > room {
		mark = ellipsis
		room -= cellWidth(mark)
		from := sort.Search(len(before), func(start int) bool { return cellWidth(string(before[start:])) <= room })
		if start, end := f.letterAt(from); start < from {
			from = min(end, f.at)
		}
		before = before[from:]
	}
	shown := []span{{mark, th.muted}, {string(before), th.plain}, {under, cursor}}
	room = max(width-cellWidth(mark+string(before)+under), 0)
	if cellWidth(after) <= room {
		return append(shown, span{after, th.plain})
	}
	return append(shown, span{cellTruncate(after, room-cellWidth(ellipsis), ""), th.plain}, span{ellipsis, th.muted})
}

func (f *lineField) view(th theme, width int) string {
	return spans(f.parts(th, width)...)
}

func (f *lineField) line(th theme, width int) string {
	return typedLine(th, f.view(th, width-len(belowMark)))
}

func typedLine(th theme, shown string) string {
	return spans(fieldMark(th)) + shown
}

func fieldMark(th theme) span {
	return span{glyphUser + " ", th.accentRegular}
}

type formField struct {
	label   string
	example string
	lineField
}

func (f *formField) shown(th theme, width int, picked bool) string {
	switch {
	case picked && len(f.value) == 0:
		return f.view(th, width) + th.muted.Render(cellTruncate(f.example, width-1, ellipsis))
	case picked:
		return f.view(th, width)
	case len(f.value) == 0:
		return th.muted.Render(cellTruncate(f.example, width, ellipsis))
	case f.hidden:
		return th.plain.Render(hiddenView(len(f.value)))
	}
	return th.plain.Render(cellTruncate(f.text(), width, ellipsis))
}

func formLines(th theme, width int, fields []*formField, at int) []string {
	column := 0
	for _, field := range fields {
		column = max(column, cellWidth(field.label)+2)
	}
	lines := make([]string, 0, len(fields))
	for i, field := range fields {
		mark := span{belowMark, th.plain}
		if i == at {
			mark = fieldMark(th)
		}
		label := field.label + strings.Repeat(" ", column-cellWidth(field.label))
		lines = append(lines, spans(mark, span{label, th.plain})+field.shown(th, width-column-len(belowMark), i == at))
	}
	return lines
}

func filterTitle(th theme, width int, title string, filter *lineField, keys string) []string {
	label := besideTitle(title, filterLabel)
	taken := sideMargin + title + label
	room := width - cellWidth(taken+strings.TrimRight(separator, " "))
	beside := width - cellWidth(taken+separator) - filterCells
	if fewer := strings.TrimPrefix(keys, keysMove+separator); cellWidth(keys) > beside && cellWidth(fewer) <= beside {
		keys = fewer
	}
	parts := []span{{title, th.strong}, {label, th.muted}}
	parts = append(parts, filter.parts(th, min(max(room, filterFewest), filterCells))...)
	return inMargin(append(parts, span{separator + keys, th.muted}), width)
}

func (m *model) noMatchLines(title string, filter *lineField, what, elsewhere string, below int) []string {
	th := m.th
	before, after := "No "+what+` matches "`, `"`
	typed := m.prose(strings.TrimSpace(filter.text()))
	typed = fit(typed, max(m.width-cellWidth(sideMargin+before+after), filterCells-1))
	head := filterTitle(th.aboveList(), m.width, title, filter, keysClear)
	found := inMargin([]span{{before + typed + after, th.plain}}, m.width)
	if elsewhere != "" {
		found = append(found, noteLines(th, m.width, elsewhere)...)
	}
	spaced := append([]string{""}, found...)
	if below > 0 {
		spaced = append(spaced, "")
	}
	if m.approvalRoom() >= len(head)+len(spaced)+below {
		found = spaced
	}
	return append(head, found...)
}

func hiddenView(count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return hiddenMask + " 1 character"
	default:
		return hiddenMask + " " + strconv.Itoa(count) + " characters"
	}
}
