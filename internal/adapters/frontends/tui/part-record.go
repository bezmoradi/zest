package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type actions map[string]func() tea.Cmd

func (a actions) named(name string, do func() tea.Cmd) string {
	name += " " + strconv.Itoa(len(a)+1)
	a[name] = do
	return name
}

func value(role screen.Role, text string) screen.Value {
	return screen.Value{Text: text, Role: role}
}

func exactly(role screen.Role, text string) screen.Value {
	return screen.Value{Text: text, Role: role, Exact: true}
}

func number(text string) screen.Value {
	return screen.Value{Text: text, Role: screen.Plain, Number: true}
}

func quiet(text string) screen.Value {
	return value(screen.Muted, text)
}

func details(texts ...string) []screen.Value {
	values := make([]screen.Value, 0, len(texts))
	for _, text := range texts {
		values = append(values, quiet(text))
	}
	return values
}

func withMark(text []screen.Value, mark string) []screen.Value {
	if last := len(text) - 1; last >= 0 && text[last].Text != "" {
		text = append(text, quiet(separator))
	}
	return append(text, value(screen.Active, mark))
}

func cellOf(v screen.Value) cell {
	if err := screen.CheckValue(v); err != nil {
		return cell{err.Error(), asError}
	}
	how := asValue
	switch v.Role {
	case screen.Muted:
		how = asDetail
	case screen.Good:
		how = asDone
	case screen.Warning:
		how = asWarning
	case screen.Active:
		how = asActive
	case screen.Failure:
		how = asError
	}
	if v.Exact {
		how |= exact
	}
	return cell{v.Text, how}
}

func cellsOf(values ...screen.Value) []cell {
	cells := make([]cell, 0, len(values))
	for _, v := range values {
		cells = append(cells, cellOf(v))
	}
	return cells
}

func valueSpans(th theme, values []screen.Value, selected bool) []span {
	return styledCells(th, cellsOf(values...), selected)
}

func (th theme) valuesWidth(values []screen.Value) int {
	width := 0
	for _, v := range values {
		for _, p := range th.cellSpans(cellOf(v), false) {
			width += cellWidth(p.text)
		}
	}
	return width
}

func stateMark(th theme, state screen.State) string {
	if err := screen.CheckRowState(state); err != nil {
		return spans(refusedState(th, err))
	}
	switch state {
	case screen.Running:
		return spans(span{glyphRunning + " ", th.accentRegular})
	case screen.Ended:
		return spans(span{glyphDone + " ", th.success})
	case screen.Stopped:
		return spans(span{glyphNotice + " ", th.warning})
	case screen.Failed:
		return spans(span{glyphError + " ", th.danger})
	}
	return ""
}

func refusedState(th theme, err error) span {
	return span{err.Error() + " ", th.danger}
}
