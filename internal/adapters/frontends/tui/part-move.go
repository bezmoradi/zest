package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

func moved(stroke string, pick, count int) (int, bool) {
	if count == 0 {
		return pick, false
	}
	switch stroke {
	case "up":
		return (max(pick, 0) + count - 1) % count, true
	case "down":
		return (pick + 1) % count, true
	}
	return pick, false
}

func pastTheRows(stroke string, past int, more bool) (int, bool) {
	switch {
	case stroke == "down" && more:
		return past + 1, true
	case stroke == "up" && past > 0:
		return past - 1, true
	}
	return 0, false
}

type stretch struct {
	from, row, rowEnd, to int
	enter                 func() tea.Cmd
}

func (s stretch) shown(top, page int) int {
	least := s.rowEnd
	if s.to-s.from <= page {
		least = s.to
	}
	return min(max(top, min(s.from, least-page)), max(s.from, s.to-page))
}

func (s stretch) onScreen(top, page int) bool {
	return s.row < top+page && s.rowEnd > top
}

func stepped(stroke string, entries []stretch, pick, top, page int) (int, int) {
	last := len(entries) - 1
	switch stroke {
	case "up":
		if entries[pick].from < top {
			return pick, top - 1
		}
		return max(pick-1, 0), top
	case "down":
		if entries[pick].to > top+page {
			return pick, top + 1
		}
		return min(pick+1, last), top
	case "pgup":
		for at, e := range slices.Backward(entries) {
			switch {
			case e.from >= top:
			case e.to < top+page:
				return at, e.to - page
			default:
				return at, top - page
			}
		}
		return 0, top
	case "pgdown":
		for at, e := range entries {
			switch {
			case e.to <= top+page:
			case e.from > top:
				return at, e.from
			default:
				return at, top + page
			}
		}
		return last, top
	case "home":
		return 0, 0
	case "end":
		if e := entries[last]; pick != last && e.to-e.from > page {
			return last, e.from
		}
		return last, entries[last].to
	}
	return pick, top
}

func scrolled(stroke string, top, page, last int) (int, bool) {
	switch stroke {
	case "up":
		top--
	case "down":
		top++
	case "pgup":
		top -= page
	case "pgdown":
		top += page
	case "home":
		top = 0
	case "end":
		top = last
	default:
		return top, false
	}
	return min(max(top, 0), last), true
}
