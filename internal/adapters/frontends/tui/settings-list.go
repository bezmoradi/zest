package tui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	panelRowsKeys   = keysFilter + separator + keysMove + separator + keysChange + separator + keysClose
	panelFilterKeys = keysMove + separator + keysChange + separator + keysClear
	shortWindow     = 20
	roomyRows       = 8
)

var listsElsewhere = []struct {
	what  string
	where string
	words []string
}{
	{what: "Hooks", where: "in `/hooks`", words: []string{"hooks"}},
	{what: "Permission rules", where: "in `" + permissionsCommandName + "`", words: []string{"permissions", "permission rules", "rules", "allowlist", "denylist", "asks"}},
	{what: "Extensions", where: "in `" + extensionsCommandName + "`", words: []string{"extensions", "wasm"}},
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
		m.commitError("`/settings` isn't available in this session")
		return
	}
	if len(args) == 0 {
		m.openSettings()
		return
	}
	name, path := strings.CutPrefix(rest, settingPathMark)
	s, ok := findSetting(func(s setting) bool { return strings.EqualFold(s.name, strings.TrimSpace(name)) })
	if !path || !ok {
		m.commitError("usage: `/settings`, with no arguments; to change one, type its name, such as `/command-timeout 300`")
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
		p.unread = m.errorText(err)
		return nil
	}
	for _, k := range keys {
		if _, named := settingOfKey(k.Key, m.cfg.Provider); !named {
			return conversation.OwnErrorf("%s has no name in `/settings`; this is a bug in Zest", k.Key)
		}
		p.values[k.Key] = k
	}
	if err := m.readLists(p); err != nil {
		p.unread = m.errorText(err)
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
	if !m.hasScreen(s.kind) || s.isList() {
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

func settingListRows(rows []settingRow) []screen.Record {
	out := make([]screen.Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, screen.Record{Group: r.heading, Name: r.name, Values: []screen.Value{value(screen.Plain, r.value)}, Text: details(r.about), Safety: screen.SaysHowFreely(r.key)})
	}
	return out
}

func (p *settingsPanel) row(rows []settingRow) int {
	return max(slices.IndexFunc(rows, func(r settingRow) bool { return r.key == p.at }), 0)
}

func (m *model) settingsKey(k tea.KeyPressMsg) {
	p := m.panel
	rows := m.settingRows()
	stroke := strokeOf(k)
	if pick, ok := moved(stroke, p.row(rows), len(rows)); ok {
		p.at = rows[pick].key
		return
	}
	switch stroke {
	case "esc", "ctrl+c":
		if p.filter.text() == "" {
			m.panel = nil
			return
		}
		p.filter.set("")
	case "enter":
		if len(rows) > 0 {
			chosen := rows[p.row(rows)].setting
			p.at = chosen.key
			p.filter.set("")
			m.openSetting(chosen)
		}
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
		return titleLines(th, m.width, "", panelRowsKeys)
	}
	return filterTitle(th, m.width, "", &p.filter, panelFilterKeys)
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
	rows := p.filtered(all)
	if len(rows) == 0 {
		return append(m.noMatchLines("", &p.filter, "setting", foundElsewhere(p.filter.text()), len(problems)), problems...)
	}
	at := p.row(rows)
	l := &list{th: th.inList(), width: m.width, rows: besideAbout(th, m.width, settingListRows(rows)), measured: besideAbout(th, m.width, settingListRows(all)), pick: at, top: p.top, cut: true}
	about := m.settingAbout(rows, at, l.table().textRoom())
	closing := wrapSpans([]span{{m.savedIn(), th.muted}}, m.width-len(sideMargin))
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
	apart := roomy && len(problems) > 0 && room > min(roomyRows, len(rows)+1)
	if apart {
		room--
	}
	lines := append(head, l.lines(room)...)
	p.top = l.top
	if roomy {
		lines = append(lines, "")
	}
	lines = append(lines, about...)
	if roomy {
		for _, line := range closing {
			lines = append(lines, sideMargin+line)
		}
	}
	if apart {
		lines = append(lines, "")
	}
	return append(lines, problems...)
}

func foundElsewhere(typed string) string {
	typed = strings.ToLower(strings.TrimSpace(typed))
	for _, list := range listsElsewhere {
		if slices.ContainsFunc(list.words, func(word string) bool { return strings.HasPrefix(word, typed) }) {
			return list.what + " are " + list.where
		}
	}
	return ""
}

func (m *model) settingsRoom() int {
	whole := m.approvalRoom()
	if whole < shortWindow {
		return whole
	}
	lastNotice := whole / 4
	return whole - lastNotice
}

func (m *model) settingAbout(rows []settingRow, at, room int) []string {
	width := max(m.width-len(sideMargin), 1)
	th := m.th.inList()
	if screen.SaysHowFreely(rows[at].key) {
		th = m.th.ownRows()
	}
	beside := roomForAbout(m.width)
	cut := func(r settingRow) bool { return m.th.proseWidth(r.about) > room }
	if beside && !slices.ContainsFunc(rows, cut) {
		return nil
	}
	var lines []string
	if !beside || cut(rows[at]) {
		lines = barred(sideMargin, th.proseRows(rows[at].about, width, th.muted))
	}
	height := 0
	for _, s := range settingsTable {
		height = max(height, len(m.th.proseRows(s.about, width, m.th.muted)))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}
