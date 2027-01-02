package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const lineEnds = 1

type lineTexts struct {
	left, center, right []span
}

func widthOnLine(groups ...int) int {
	width := 2 * lineEnds
	shown := 0
	for _, text := range groups {
		if text > 0 {
			width += text + 2
			shown++
		}
	}
	return width + max(shown-1, 0)
}

func (l lineTexts) drawn(th theme, width int, ruled bool) string {
	room := width - 2*lineEnds - 2
	left := onLine(th, l.left, room)
	center := onLine(th, l.center, room)
	right := onLine(th, l.right, room)
	leftAt, rightAt := lineEnds, max(width-lineEnds-cellWidth(right), lineEnds)
	from, to := lineEnds, rightAt
	if left != "" {
		from += cellWidth(left) + 1
	}
	if right != "" {
		to--
	}
	centerAt := max(min((width-cellWidth(center))/2, to-cellWidth(center)), from)
	between := func(width int) string { return strings.Repeat(" ", max(width, 0)) }
	if ruled {
		between = func(width int) string { return rule(th, width) }
	}
	var line strings.Builder
	at := 0
	for _, part := range []struct {
		at   int
		text string
	}{{leftAt, left}, {centerAt, center}, {rightAt, right}} {
		if part.text == "" {
			continue
		}
		line.WriteString(between(part.at - at))
		line.WriteString(part.text)
		at = part.at + cellWidth(part.text)
	}
	if ruled {
		line.WriteString(rule(th, width-at))
	}
	return line.String()
}

func rule(th theme, width int) string {
	return th.rule.Render(strings.Repeat(ruleChar, max(width, 0)))
}

func onLine(th theme, items []span, room int) string {
	if joinedWidth(items) == 0 || room < 1 {
		return ""
	}
	return " " + fit(spans(joined(items, th.rule)...), room) + " "
}

func joined(items []span, between lipgloss.Style) []span {
	var parts []span
	for _, item := range items {
		if item.text == "" {
			continue
		}
		if len(parts) > 0 {
			parts = append(parts, span{separator, between})
		}
		parts = append(parts, item)
	}
	return parts
}

func joinedWidth(items []span) int {
	width := 0
	for _, item := range items {
		if item.text == "" {
			continue
		}
		if width > 0 {
			width += cellWidth(separator)
		}
		width += cellWidth(item.text)
	}
	return width
}
