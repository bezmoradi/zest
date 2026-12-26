package tui

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type hiddenRows struct {
	above, below int
}

func (l rowList) hidden(top, room int) hiddenRows {
	used, next := len(l.row(top)), top+1
	for next < len(l.drawn) && used+len(l.row(next)) <= room {
		used += len(l.row(next))
		next++
	}
	return hiddenRows{above: top, below: len(l.drawn) - next}
}

func (h hiddenRows) marks() []string {
	var marks []string
	if h.above > 0 {
		marks = append(marks, "↑ "+conversation.GroupDigits(int64(h.above))+" more")
	}
	if h.below > 0 {
		marks = append(marks, "↓ "+conversation.GroupDigits(int64(h.below))+" more")
	}
	return marks
}
