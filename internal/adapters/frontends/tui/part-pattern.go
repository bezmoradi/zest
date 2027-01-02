package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type look struct {
	th     theme
	rows   map[patternSlot]patternRow
	orders map[screen.Kind][]screen.Slot
}

type patternSlot struct {
	kind screen.Kind
	slot screen.Slot
}

type patternRow struct {
	indent  string
	lead    string
	mark    lipgloss.Style
	words   lipgloss.Style
	each    bool
	between span
}

func newLook(th theme, d screen.Drawing, wide bool) *look {
	marks := map[string]string{}
	for _, mark := range d.Marks {
		marks[mark.Name] = mark.Text
		if wide && mark.ASCII != "" {
			marks[mark.Name] = mark.ASCII
		}
	}
	l := &look{th: th, rows: map[patternSlot]patternRow{}, orders: map[screen.Kind][]screen.Slot{}}
	for _, element := range d.Elements {
		for _, row := range element.Pattern.Rows {
			drawn := patternRow{indent: strings.Repeat(" ", row.Indent), each: row.EachRow, between: span{marks[row.Between.Mark], th.piece(row.Between)}}
			for _, piece := range row.Pieces {
				if piece.Mark != "" {
					drawn.lead, drawn.mark = marks[piece.Mark], th.piece(piece)
				} else {
					drawn.words = th.piece(piece)
					l.orders[element.Kind] = append(l.orders[element.Kind], piece.Slot)
				}
				l.rows[patternSlot{element.Kind, piece.Slot}] = drawn
			}
		}
	}
	return l
}

func (th theme) piece(p screen.Piece) lipgloss.Style {
	style := th.role(p.Role)
	if p.Bold {
		style = style.Bold(true)
	}
	if p.Faint {
		style = style.Faint(true)
	}
	if p.Italic {
		style = style.Italic(true)
	}
	return style
}

func (l *look) pattern(kind screen.Kind, slot screen.Slot) patternRow {
	return l.rows[patternSlot{kind, slot}]
}

func (r patternRow) leads() span {
	if r.lead == "" {
		return span{"", r.mark}
	}
	return span{r.lead + " ", r.mark}
}

func (r patternRow) below() patternRow {
	if r.each {
		return r
	}
	r.indent += strings.Repeat(" ", cellWidth(r.leads().text))
	r.lead = ""
	return r
}

func (r patternRow) taken() int {
	return len(r.indent) + cellWidth(r.leads().text)
}

func (r patternRow) around(rows []string, words lipgloss.Style) []string {
	out := make([]string, 0, len(rows))
	for i, row := range rows {
		if i == 1 {
			r = r.below()
		}
		out = append(out, r.indent+spans(r.leads(), span{row, words}))
	}
	return out
}
