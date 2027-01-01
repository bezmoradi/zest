package tui

import (
	"math"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	rowLead         = "    "
	belowRow        = "      "
	columnGap       = 3
	stateWidth      = 2
	leastNameColumn = 24
	leastTextColumn = 20
	fewestRows      = 3
	spacedRows      = 16
	aboutBeside     = 115
	mostBesideAbout = 23
)

type kind int

const (
	asDetail kind = iota
	asValue
	asDone
	asWarning
	asActive
	asError
	asCommand
)

const (
	exact       kind = 1 << 8
	fixedColors kind = 1 << 9
)

func (k kind) style(th theme, selected bool) lipgloss.Style {
	th = th.of(k)
	switch k &^ (exact | fixedColors) {
	case asDone:
		return th.success
	case asWarning:
		return th.warning
	case asActive:
		return th.accentRegular
	case asError:
		return th.danger
	case asCommand:
		return th.command
	case asDetail:
		if !selected {
			return th.muted
		}
	}
	return th.plain
}

type cell struct {
	text string
	kind kind
}

func inColumns(r screen.Record) bool {
	return r.Name != "" && len(r.Values)+len(r.Text) > 0
}

func numbered(r screen.Record) bool {
	return len(r.Text) > 0 && r.Text[0].Number
}

type table struct {
	th      theme
	width   int
	name    int
	wanted  int
	cells   []int
	text    int
	digits  int
	states  bool
	cut     bool
	whole   bool
	stacked bool
}

func newTable(th theme, width int, rows []screen.Record) table {
	t := table{th: th, width: width}
	for _, r := range rows {
		if !inColumns(r) {
			continue
		}
		t.name = max(t.name, cellWidth(r.Name))
		for i, c := range r.Values {
			if i == len(t.cells) {
				t.cells = append(t.cells, 0)
			}
			t.cells[i] = max(t.cells[i], th.valuesWidth([]screen.Value{c}))
		}
		t.text = max(t.text, t.th.valuesWidth(r.Text))
		if numbered(r) {
			t.digits = max(t.digits, t.th.valuesWidth(r.Text))
		}
		t.states = t.states || r.State != ""
	}
	t.wanted = t.name
	t.name = min(t.name, max(width/3, min(leastNameColumn, width/2)))
	t.stacked = t.textRoom() < min(leastTextColumn, t.text)
	return t
}

func (t table) withLongNames() table {
	t.name = min(t.wanted, t.name+max(t.textRoom()-t.text, 0))
	return t
}

func (t table) oneLined() table {
	t.cut = true
	if over := t.textAt() - columnGap - t.width; over > 0 {
		t.name = max(t.name-over, 1)
	}
	return t
}

func (t table) textAt() int {
	at := len(rowLead)
	if t.states {
		at += stateWidth
	}
	if t.name > 0 {
		at += t.name + columnGap
	}
	for _, w := range t.cells {
		at += w + columnGap
	}
	return at
}

func (t table) textRoom() int {
	return t.width - t.textAt()
}

func (t table) lead(r screen.Record, selected bool) (span, lipgloss.Style) {
	switch {
	case selected:
		return span{t.th.row.sign, t.th.row.mark}, t.th.row.selected
	case r.Warns:
		return span{sideMargin + glyphNotice + " ", t.th.warning.Bold(true)}, t.th.row.name
	}
	return span{text: rowLead}, t.th.row.name
}

func choiceLead(th theme, selected bool, label string) (span, lipgloss.Style) {
	if selected {
		return span{glyphSelected + " " + label, th.accentRegular}, th.accentRegular
	}
	return span{belowMark + label, th.strong}, th.plain
}

func (t table) styled(values []screen.Value, selected bool) string {
	return spans(valueSpans(t.th, values, selected)...)
}

func (t table) wrapped(values []screen.Value, width int, selected bool) []string {
	return stylesOnEachLine(wrapLines(t.styled(values, selected), width))
}

func (t table) draw(r screen.Record, selected bool) []string {
	if r.Safety {
		t.th = t.th.ownRows()
	}
	lead, nameStyle := t.lead(r, selected)
	switch {
	case t.cut:
		return []string{t.cutRow(r, lead, nameStyle, selected)}
	case !inColumns(r) || t.stacked:
		return t.stackedRow(r, lead, nameStyle, selected)
	}
	var out []string
	if t.whole && cellWidth(r.Name) > t.name {
		out = barred(rowLead, styledLines(r.Name, t.width-len(rowLead), nameStyle))
		out[0] = spans(lead) + strings.TrimPrefix(out[0], rowLead)
		lead, r.Name = span{rowLead, t.th.plain}, ""
	}
	first := spans(lead) + t.columns(r, nameStyle, selected)
	if numbered(r) {
		first += strings.Repeat(" ", t.digits-t.th.valuesWidth(r.Text))
	}
	lines := t.wrapped(r.Text, t.textRoom(), selected)
	beside := len(lines) == 1 && t.textRoom()-t.text >= columnGap+leastTextColumn
	if beside && r.After != "" {
		lines[0] = fit(lines[0]+t.styled([]screen.Value{exactly(screen.Muted, strings.Repeat(" ", t.text-t.th.valuesWidth(r.Text)+columnGap)+r.After)}, selected), t.textRoom())
	}
	indent := strings.Repeat(" ", t.textAt())
	out = append(out, barred(indent, lines)...)
	at := len(out) - len(lines)
	out[at] = first + strings.TrimPrefix(out[at], indent)
	under := strings.Repeat(" ", len(rowLead)+t.name+columnGap)
	if !beside && r.After != "" {
		under = belowRow
		out = append(out, t.cutUnder(r.After, selected))
	}
	return append(out, t.under(r.Below, under, selected)...)
}

func (t table) columns(r screen.Record, nameStyle lipgloss.Style, selected bool) string {
	var row strings.Builder
	row.WriteString(nameStyle.Render(t.padded(r.Name, t.name)))
	for i, w := range t.cells {
		c := quiet("")
		if i < len(r.Values) {
			c = r.Values[i]
		}
		row.WriteString(t.aligned(c, w, selected))
	}
	return row.String()
}

func (t table) aligned(v screen.Value, column int, selected bool) string {
	if v.Number {
		v.Text = strings.Repeat(" ", column-cellWidth(v.Text)) + v.Text
	}
	return t.padded(spans(t.th.cellSpans(cellOf(v), selected)...), column)
}

func (t table) padded(text string, column int) string {
	text = fit(text, column)
	return text + strings.Repeat(" ", column-cellWidth(text)+columnGap)
}

func (t table) cutRow(r screen.Record, lead span, nameStyle lipgloss.Style, selected bool) string {
	if !inColumns(r) {
		return fit(spans(lead)+stateMark(t.th, r.State)+nameStyle.Render(r.Name)+t.styled(r.Text, selected), t.width)
	}
	line := spans(lead) + stateMark(t.th, r.State) + t.columns(r, nameStyle, selected)
	if gap := t.textAt() - t.width; gap >= 0 && gap <= columnGap {
		return cellTruncate(line, t.width, "")
	}
	return fit(line+t.styled(r.Text, selected), t.width)
}

func (t table) stackedRow(r screen.Record, lead span, nameStyle lipgloss.Style, selected bool) []string {
	var out []string
	if r.Name != "" {
		if t.textRoom() >= 0 && cellWidth(r.Name) <= t.name {
			out = []string{rowLead + t.columns(r, nameStyle, selected)}
		} else {
			out = barred(rowLead, styledLines(r.Name, t.width-len(rowLead), nameStyle))
			for _, c := range r.Values {
				out = append(out, t.under([]screen.Value{c}, belowRow, selected)...)
			}
		}
		out = append(out, t.under(r.Text, belowRow, selected)...)
	} else {
		out = barred(rowLead, t.wrapped(r.Text, t.width-len(rowLead), selected))
	}
	out[0] = spans(lead) + strings.TrimPrefix(out[0], rowLead)
	if r.After != "" {
		out = append(out, t.cutUnder(r.After, selected))
	}
	return append(out, t.under(r.Below, belowRow, selected)...)
}

func (t table) cutUnder(text string, selected bool) string {
	return fit(belowRow+t.styled([]screen.Value{exactly(screen.Muted, text)}, selected), t.width)
}

func (t table) under(values []screen.Value, indent string, selected bool) []string {
	if t.th.valuesWidth(values) == 0 {
		return nil
	}
	if cellWidth(indent) > t.width-leastTextColumn {
		indent = belowRow
	}
	return barred(indent, t.wrapped(values, t.width-len(indent), selected))
}

func (t table) hides(r screen.Record) bool {
	if t.whole {
		return false
	}
	if !inColumns(r) {
		return t.cut && cellWidth(r.Name) > t.width-len(rowLead)
	}
	return (t.cut || !t.stacked) && cellWidth(r.Name) > t.name
}

func (t table) wholeName(r screen.Record) []string {
	if !t.hides(r) {
		return nil
	}
	return barred(sideMargin, styledLines(r.Name, t.width-len(sideMargin), t.th.muted))
}

func (t table) underList(r screen.Record, withAbout bool) []string {
	lines := t.wholeName(r)
	if r.About == "" || !withAbout {
		return lines
	}
	about := barred(sideMargin, t.th.proseRows(r.About, t.width-len(sideMargin), t.th.muted))
	return append(append(lines, ""), about...)
}

func stylesOnEachLine(lines []string) []string {
	const unwrapped = 0
	return strings.Split(lipgloss.Wrap(strings.Join(lines, "\n"), unwrapped, ""), "\n")
}

func styledLines(text string, width int, style lipgloss.Style) []string {
	lines := wrapLines(text, width)
	for i, line := range lines {
		lines[i] = style.Render(line)
	}
	return lines
}

type list struct {
	th       theme
	width    int
	rows     []screen.Record
	measured []screen.Record
	pick     int
	top      int
	cut      bool
	spelled  bool
	facts    []screen.Value
	factRows []screen.Record
	below    [][]string
	notes    []string
	followed bool
	past     int
	more     bool
	fitted   bool
	marks    []string
	keys     []string
}

func (l *list) table() table {
	t := newTable(l.th, l.width, slices.Concat(l.rows, l.measured)).withLongNames()
	t.whole = l.spelled
	if l.cut {
		return t.oneLined()
	}
	return t
}

func (l *list) titled() bool {
	return slices.ContainsFunc(l.rows, func(r screen.Record) bool { return r.Group != "" })
}

func (l *list) groupTheme(group string) theme {
	protected := func(r screen.Record) bool { return r.Safety && r.Group == group }
	if slices.ContainsFunc(l.rows, protected) || slices.ContainsFunc(l.measured, protected) {
		return l.th.ownRows()
	}
	return l.th
}

func (l *list) scroller(t table, titles, gaps bool, below [][]string) rowList {
	return newRowList(len(l.rows)+len(below), func(i int) []string {
		if at := i - len(l.rows); at >= 0 {
			return below[at]
		}
		r := l.rows[i]
		drawn := t.draw(r, i == l.pick)
		if !titles || i > 0 && l.rows[i-1].Group == r.Group || r.Group == "" {
			return drawn
		}
		drawn = append(titleLines(l.groupTheme(r.Group), l.width, r.Group, r.GroupNote), drawn...)
		if gaps && i > 0 {
			return append([]string{""}, drawn...)
		}
		return drawn
	})
}

func (l *list) roomy(room int) bool {
	return room >= spacedRows || l.scroller(l.table(), l.titled(), true, l.below).endsWithin(room, 0)
}

func (l *list) lines(room int) []string {
	t := l.table()
	l.below = l.linesBelow()
	room -= len(l.notes)
	if len(l.rows)+len(l.below) == 0 {
		return l.withNotes(nil, room >= l.gapsAroundNotes(false), false)
	}
	under, describes, roomForAbout := 0, false, room >= spacedRows
	for _, r := range l.rows {
		under = max(under, len(t.underList(r, roomForAbout)))
		describes = describes || roomForAbout && r.About != ""
	}
	if under > 0 && room-under < min(fewestRows, len(l.rows)) {
		under, describes = 0, false
	}
	room = max(room-under, 1)
	gaps := l.roomy(room)
	titles := l.titled() && (room > 2 || l.scroller(t, true, gaps, l.below).endsWithin(room, 0))
	rows := l.scroller(t, titles, gaps, l.below)
	apart, noted := false, len(l.notes) > 0
	if gaps && len(l.below) > 0 {
		if spaced := l.scroller(t, titles, gaps, setApart(l.below, noted && !describes)); spaced.endsWithin(room, 0) {
			rows, apart = spaced, true
		} else if !rows.endsWithin(room, 0) {
			rows = l.scroller(t, titles, gaps, setApart(l.below, false))
		}
	}
	closed := apart && !describes
	if noted && describes && rows.endsWithin(room-1, 0) {
		under, room, closed = under+1, room-1, true
	}
	around := l.gapsAroundNotes(closed)
	spaced := rows.endsWithin(room-around, 0)
	if spaced {
		room -= around
	}
	first, atLast := l.pick, l.pick == len(l.rows)-1
	if len(l.below) > 0 && atLast {
		l.top = rows.firstWithin(max(room-1, 1), len(rows.drawn)-1, 0)
		l.past = min(l.past, max(l.top-l.pick, 0))
		first += l.past
	}
	shown, hidden, top := rows.marked(first, l.top, room, len(l.marks) > 0)
	l.top, l.more, l.fitted = top, atLast && hidden.below > 0, rows.endsWithin(room, 0)
	foot := l.foot(hidden)
	lines := append(rows.settled(shown, room-len(foot)), foot...)
	if len(l.rows) == 0 && apart && rows.endsWithin(room, 0) {
		lines = append([]string{""}, lines...)
	}
	if under > 0 {
		drawn := t.underList(l.rows[l.pick], roomForAbout)
		lines = append(append(lines, drawn...), make([]string, under-len(drawn))...)
	}
	return l.withNotes(lines, spaced, closed)
}

func (l *list) gapsAroundNotes(closed bool) int {
	gaps := 0
	if len(l.notes) == 0 {
		return gaps
	}
	if !closed {
		gaps++
	}
	if l.followed {
		gaps++
	}
	return gaps
}

func (l *list) linesBelow() [][]string {
	var below [][]string
	for _, fact := range l.facts {
		for _, line := range messageLines(l.th, l.width, noMark, cellsOf(fact)) {
			below = append(below, []string{line})
		}
	}
	columns := newTable(l.th, l.width, l.factRows)
	for _, r := range l.factRows {
		for _, line := range columns.draw(r, false) {
			below = append(below, []string{line})
		}
	}
	return below
}

func setApart(below [][]string, closes bool) [][]string {
	spaced := slices.Clone(below)
	spaced[0] = append([]string{""}, spaced[0]...)
	if last := len(spaced) - 1; closes {
		spaced[last] = append(slices.Clone(spaced[last]), "")
	}
	return spaced
}

func (l *list) withNotes(lines []string, spaced, closed bool) []string {
	if len(l.notes) == 0 {
		return lines
	}
	if spaced && !closed {
		lines = append(lines, "")
	}
	lines = append(lines, l.notes...)
	if spaced && l.followed {
		lines = append(lines, "")
	}
	return lines
}

func (l *list) foot(hidden hiddenRows) []string {
	parts := append(hidden.marks(), l.marks...)
	if len(parts) == 0 {
		return nil
	}
	parts = append(parts, l.keys...)
	return []string{spans(span{sideMargin, l.th.plain}, span{droppingParts(parts, l.width-len(sideMargin)), l.th.muted})}
}

type rowList struct {
	drawn [][]string
	draw  func(int) []string
}

func newRowList(count int, draw func(int) []string) rowList {
	return rowList{drawn: make([][]string, count), draw: draw}
}

func (l rowList) row(i int) []string {
	if l.drawn[i] == nil {
		l.drawn[i] = l.draw(i)
	}
	return l.drawn[i]
}

func (l rowList) firstWithin(room, last, first int) int {
	used := len(l.row(last))
	for last > first && used+len(l.row(last-1)) <= room {
		last--
		used += len(l.row(last))
	}
	return last
}

func (l rowList) endsWithin(room, first int) bool {
	used := 0
	for i := first; i < len(l.drawn); i++ {
		if used += len(l.row(i)); used > room {
			return false
		}
	}
	return true
}

type hiddenRows struct {
	above, below int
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

func (l rowList) marked(pick, top, room int, footed bool) ([]string, hiddenRows, int) {
	if room > 1 && (footed || !l.endsWithin(room, 0)) {
		shown, hidden, first := l.window(pick, top, room-1)
		if len(shown) < room {
			return shown, hidden, first
		}
	}
	shown, _, first := l.window(pick, top, room)
	return shown, hiddenRows{}, first
}

func (l rowList) window(pick, top, room int) ([]string, hiddenRows, int) {
	room = max(room, 1)
	last := len(l.drawn) - 1
	pick = min(max(pick, 0), last)
	top = l.firstWithin(room, pick, min(top, pick))
	if l.endsWithin(room, top) {
		top = l.firstWithin(room, last, 0)
	}
	var out []string
	next := top
	for ; next <= last; next++ {
		row := l.row(next)
		if len(out) > 0 && len(out)+len(row) > room {
			break
		}
		out = append(out, row...)
	}
	return out, hiddenRows{above: top, below: len(l.drawn) - next}, top
}

func (l rowList) settled(shown []string, room int) []string {
	if len(shown) > 0 && shown[0] == "" {
		shown = shown[1:]
	}
	for !l.endsWithin(room, 0) && len(shown) < room {
		shown = append(shown, "")
	}
	return shown
}

func valueRow(name, text string) screen.Record {
	return screen.Record{Name: name, Text: []screen.Value{value(screen.Plain, text)}}
}

func exactRow(name, text string) screen.Record {
	return screen.Record{Name: name, Text: []screen.Value{exactly(screen.Plain, text)}}
}

func roomForAbout(width int) bool {
	return width >= aboutBeside
}

func besideAbout(th theme, width int, rows []screen.Record) []screen.Record {
	out := slices.Clone(rows)
	for i, r := range out {
		if !roomForAbout(width) {
			out[i].Values, out[i].Text = nil, r.Values
			continue
		}
		out[i].Values = slices.Clone(r.Values)
		for j := range out[i].Values {
			out[i].Values[j].Text = th.proseWithin(r.Values[j].Text, mostBesideAbout)
		}
	}
	return out
}

func warningRows(texts []string) []screen.Record {
	rows := make([]screen.Record, 0, len(texts))
	for _, text := range texts {
		rows = append(rows, screen.Record{Warns: true, Text: []screen.Value{value(screen.Warning, text)}})
	}
	return rows
}

func (l *list) whole() []string {
	return l.lines(math.MaxInt32)
}

func cutRows(th theme, width int, rows []screen.Record, pick int) []string {
	t := newTable(th.inList(), width, rows).oneLined()
	var out []string
	for i, r := range rows {
		out = append(out, t.draw(r, i == pick)...)
	}
	return out
}

func (m *model) commitList(rows []screen.Record, pick int) {
	m.commitLines(func() []string { return cutRows(m.th, m.width, rows, pick) })
}
