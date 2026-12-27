package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	panelRowsKeys    = "type to filter · ↑↓ to move · Enter to change · Esc to close"
	panelFilterKeys  = "↑↓ to move · Enter to change · Esc to clear"
	panelNoMatch     = "nothing matches"
	filterMax        = 32
	settingValueMost = 23
	describedWindow  = 115
	shortWindow      = 20
	roomyRows        = 8
	spacedRows       = 16
	fewestRows       = 3
	groupIndent      = "  "
)

var listsElsewhere = []struct {
	command string
	what    string
	words   []string
}{
	{command: "/hooks", what: "hooks", words: []string{"hooks"}},
	{command: permissionsCommandName, what: "permission rules", words: []string{"permissions", "permission rules", "rules", "allowlist", "denylist", "asks"}},
	{command: extensionsCommandName, what: "extensions", words: []string{"extensions", "wasm"}},
}

type settingRow struct {
	setting
	value string
}

func byName(a, b string) int {
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

func (m *model) settingsCommand(args []string, rest string) {
	if m.cfg.Settings == nil {
		m.commitUsage("/settings isn't available in this session")
		return
	}
	if len(args) == 0 {
		m.openSettings()
		return
	}
	name, path := strings.CutPrefix(rest, settingPathMark)
	s, ok := findSetting(func(s setting) bool { return strings.EqualFold(s.name, strings.TrimSpace(name)) })
	if !path || !ok {
		m.commitUsage("usage: /settings, with no arguments; to change one, type its name, such as /command-timeout 300")
		return
	}
	m.openDirect(s)
}

func (m *model) openSettings() {
	p := &settingsPanel{filter: lineField{limit: filterMax}, at: settingsTable[0].key}
	if err := m.readSettings(p); err != nil {
		m.commitFailure(err, "")
		return
	}
	m.panel = p
}

func (m *model) readSettings(p *settingsPanel) error {
	p.values, p.unread = map[string]ConfigKey{}, ""
	keys, err := m.cfg.Settings.ConfigKeys()
	if err != nil {
		p.unread = m.sanitize(err.Error())
		return nil
	}
	for _, k := range keys {
		if _, named := settingOfKey(k.Key, m.cfg.Provider); !named {
			return fmt.Errorf("%s has no name in /settings; this is a bug in Zest", k.Key)
		}
		p.values[k.Key] = k
	}
	return nil
}

func (m *model) hasScreen(kind settingKind) bool {
	switch kind {
	case settingKey:
		return false
	case settingTheme:
		return m.cfg.Themes != nil
	case settingBuilder:
		return m.session.Builder != nil
	case settingReadOnly:
		return m.session.ReadOnly != nil
	case settingProvider:
		return len(m.cfg.Providers) > 1
	case settingNotify:
		return m.cfg.Notifier != nil
	}
	return true
}

func (m *model) settingValue(s setting) (string, bool) {
	if !m.hasScreen(s.kind) {
		p := m.panel
		if p.unread != "" {
			return cantBeRead, true
		}
		k, ok := p.values[s.keyFor(m.cfg.Provider)]
		return m.valueShown(s, k), ok
	}
	switch s.kind {
	case settingModel:
		return m.modelName(m.session.Info.Model), true
	case settingEffort:
		level := effortLabel(m.cfg.Effort.Effort())
		return m.reveal(strings.ToUpper(level[:1]) + level[1:]), true
	case settingLimit:
		return m.limitInForce(), true
	case settingTheme:
		return m.reveal(m.theme.Name()), true
	case settingAutopilot, settingReadOnly:
		return m.modeRow(s.kind), true
	case settingBuilder:
		return onOff(m.builderOn), true
	case settingVerbosity:
		return m.cfg.Verbosity, true
	case settingWeb:
		return m.webRow(), true
	case settingProvider:
		return m.providerRow(), true
	case settingNotify:
		return m.cfg.Notify.setting, true
	}
	return errUnknownSetting.Error(), true
}

func (m *model) allSettingRows() []settingRow {
	var rows []settingRow
	for _, s := range settingsTable {
		if value, ok := m.settingValue(s); ok {
			rows = append(rows, settingRow{setting: s, value: value})
		}
	}
	return rows
}

func (m *model) settingRows() []settingRow {
	return m.panel.filtered(m.allSettingRows())
}

func (p *settingsPanel) filtered(rows []settingRow) []settingRow {
	text := p.filter.text()
	if text == "" {
		return rows
	}
	text = strings.TrimRight(text, " ")
	return slices.DeleteFunc(slices.Clone(rows), func(r settingRow) bool { return r.match(text) == matchNone })
}

type settingColumns struct {
	name, value int
}

func columnsOf(rows []settingRow) settingColumns {
	var c settingColumns
	for _, r := range rows {
		c.name = max(c.name, cellWidth(r.name))
		c.value = max(c.value, min(cellWidth(r.value), settingValueMost))
	}
	return settingColumns{name: c.name + choiceGap, value: c.value + choiceGap}
}

func (p *settingsPanel) row(rows []settingRow) int {
	return max(slices.IndexFunc(rows, func(r settingRow) bool { return r.key == p.at }), 0)
}

func (m *model) settingsKey(k tea.KeyPressMsg) {
	p := m.panel
	rows := m.settingRows()
	switch stroke := k.Keystroke(); stroke {
	case "esc", "ctrl+c":
		if p.filter.text() == "" {
			m.panel = nil
			return
		}
		p.filter.set("")
	case "up", "down":
		if len(rows) == 0 {
			return
		}
		step := 1
		if stroke == "up" {
			step = len(rows) - 1
		}
		p.at = rows[(p.row(rows)+step)%len(rows)].key
	case "enter":
		if len(rows) > 0 {
			chosen := rows[p.row(rows)].setting
			p.at = chosen.key
			p.filter.set("")
			m.openSetting(chosen)
		}
	case "left", "right", "home", "end", "delete":
	default:
		before := p.filter.text()
		p.filter.key(k)
		if p.filter.text() != before {
			m.filterEdited()
		}
	}
}

func (m *model) filterEdited() {
	p := m.panel
	text := strings.TrimLeft(p.filter.text(), " ")
	if text != p.filter.text() {
		p.filter.set(text)
	}
	rows := m.settingRows()
	if text == "" || len(rows) == 0 {
		return
	}
	text = strings.TrimRight(text, " ")
	p.at = slices.MinFunc(rows, func(a, b settingRow) int { return cmp.Compare(a.match(text), b.match(text)) }).key
}

func (m *model) settingsHead() []string {
	th, p := m.th, m.panel
	if p.filter.text() == "" {
		return inMargin([]span{{"Settings", th.strong}, {separator + panelRowsKeys, th.muted}}, m.width)
	}
	return inMargin([]span{{"Settings", th.strong}, {separator + "filter: ", th.muted}, {p.filter.text(), th.plain}, {" ", th.plain.Reverse(true)}, {separator + panelFilterKeys, th.muted}}, m.width)
}

func (m *model) settingsLines() []string {
	th, p := m.th, m.panel
	head := m.settingsHead()
	var problems []string
	for _, problem := range []string{p.unread, p.problem} {
		if problem != "" {
			problems = append(problems, problemRows(th, problem, m.width)...)
		}
	}
	all := m.allSettingRows()
	rows, columns := p.filtered(all), columnsOf(all)
	if len(rows) == 0 {
		return append(append(head, fit(spans(span{groupIndent + noSettingFound(p.filter.text()), th.muted}), m.width)), problems...)
	}
	at := p.row(rows)
	about := m.settingAbout(rows, at, columns)
	closing := wrapSpans([]span{{"Saved in " + shortPath(m.reveal(m.cfg.Settings.File()), m.home), th.muted}}, m.width-len(groupIndent))
	room := m.settingsRoom() - len(head) - len(problems)
	roomy := room-len(about)-len(closing)-2 >= min(roomyRows, len(rows)+1)
	switch {
	case roomy:
		room -= len(about) + len(closing) + 2
		head = append(head, "")
	case room-len(about) >= fewestRows:
		room -= len(about)
	default:
		about = nil
	}
	list := newRowList(len(rows), m.settingDraw(rows, at, room, columns))
	shown, hidden, top := list.marked(at, p.top, room)
	p.top = top
	marks := hidden.lines(th, m.width)
	lines := append(head, list.settled(shown, room-len(marks))...)
	lines = append(lines, marks...)
	if roomy {
		lines = append(lines, "")
	}
	lines = append(lines, about...)
	if roomy {
		for _, line := range closing {
			lines = append(lines, groupIndent+line)
		}
	}
	return append(lines, problems...)
}

func noSettingFound(typed string) string {
	typed = strings.ToLower(strings.TrimSpace(typed))
	for _, list := range listsElsewhere {
		if slices.ContainsFunc(list.words, func(word string) bool { return strings.HasPrefix(word, typed) }) {
			return panelNoMatch + separator + list.what + " are in " + list.command
		}
	}
	return panelNoMatch
}

func (m *model) settingsRoom() int {
	whole := m.approvalRoom()
	if whole < shortWindow {
		return whole
	}
	lastNotice := whole / 4
	return whole - lastNotice
}

func (m *model) settingDraw(rows []settingRow, at, room int, columns settingColumns) func(int) []string {
	th := m.th
	return func(i int) []string {
		r := rows[i]
		lead, style := span{groupIndent + "  ", th.plain}, th.plain
		if i == at {
			lead, style = span{groupIndent + glyphUser + " ", th.accentRegular}, th.accentRegular
		}
		cells := []span{lead, {r.name + strings.Repeat(" ", columns.name-cellWidth(r.name)), style}, {r.value, th.plain}}
		if m.describesRows() {
			value := cellTruncate(r.value, settingValueMost, ellipsis)
			cells[2].text = value + strings.Repeat(" ", columns.value-cellWidth(value))
			cells = append(cells, span{r.about, th.muted})
		}
		line := fit(spans(cells...), m.width)
		if room < 2 || i > 0 && rows[i-1].heading == r.heading {
			return []string{line}
		}
		return m.underHeading(r.heading, line, i > 0 && room >= spacedRows)
	}
}

func (m *model) underHeading(heading, line string, spaced bool) []string {
	if spaced {
		return []string{"", m.groupHeading(heading), line}
	}
	return []string{m.groupHeading(heading), line}
}

func (m *model) groupHeading(text string) string {
	return fit(spans(span{groupIndent, m.th.plain}, span{text, m.th.strong}), m.width)
}

func (m *model) describesRows() bool {
	return m.width >= describedWindow
}

func (m *model) settingAbout(rows []settingRow, at int, columns settingColumns) []string {
	r := rows[at]
	width := max(m.width-len(groupIndent), 1)
	text, room := r.about, m.width-len(groupIndent)*2-columns.name
	if m.describesRows() {
		text, room = "", settingValueMost
		if !slices.ContainsFunc(rows, func(r settingRow) bool { return cellWidth(r.value) > room }) {
			return nil
		}
	}
	if cellWidth(r.value) > room {
		now := "Now: " + r.value
		if text != "" {
			now = text + ". " + now
		}
		text = now
	}
	lines := wrapLines(text, width)
	height := 0
	for _, s := range settingsTable {
		height = max(height, len(wrapLines(s.about, width)))
	}
	for i, line := range lines {
		lines[i] = groupIndent + m.th.muted.Render(line)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}
