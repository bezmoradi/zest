package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type Extensions interface {
	List(ctx context.Context) (ExtensionList, error)
	Inspect(ctx context.Context, path string) (ExtensionModule, error)
	CheckTools(ctx context.Context, add ExtensionAdd) error
	PlanAdd(ctx context.Context, add ExtensionAdd) (ExtensionPlan, error)
	PlanPin(ctx context.Context, name, path string) (ExtensionPlan, error)
	Turn(ctx context.Context, name string, on bool) (string, error)
	Clear(ctx context.Context, name string) (string, error)
	Remove(ctx context.Context, name string) (string, error)
	Data(ctx context.Context, name string) (ExtensionData, error)
}

type ExtensionData struct {
	Size   string
	Stored bool
}

type ExtensionList struct {
	File    string
	Entries []ExtensionEntry
}

type ExtensionEntry struct {
	Name   string
	On     bool
	Down   string
	Kinds  string
	Doors  string
	Unused string
	Module string
	Copy   bool
	Hash   string
	File   string
	Data   ExtensionData
	Known  bool
}

type ExtensionModule struct {
	Path  string
	Name  string
	Kinds []string
}

type ExtensionAdd struct {
	Path        string
	Name        string
	Copy        bool
	Kinds       []string
	FilterTools []string
	CheckTools  []string
}

type ExtensionPlan struct {
	Prompt   string
	Question string
	Yes      string
	Done     string
	Declined string
	Apply    func(context.Context) (string, error)
}

const (
	extensionsCommandName = "/extensions"
	extensionsTitle       = "Extensions"
	extensionsAbout       = "Add, turn on or off, re-pin, clear or remove an extension in the panel below or with zest extension; a change is written to the config file at once and applies from the next session."
	extensionsNone        = "No extensions in the config file: add one in the panel below or with zest extension add."
	extensionAddLabel     = "Add an extension"
	extensionGoOn         = "\x00go-on"
	extensionYes          = "yes"
	extensionNo           = "no"
	actionTurnOff         = "Turn off"
	actionTurnOn          = "Turn on"
	actionRepin           = "Re-pin"
	actionClear           = "Clear data"
	actionRemove          = "Remove"
	actionBack            = "Back"
	copyCheckbox          = "Copy into Zest's folder"
	extensionPathMax      = 4096
	extensionNameMax      = 64
	extensionToolsMax     = 1024
	extensionWorking      = "working"
	extensionDataUnknown  = "counting"
	extensionNoKind       = "check at least one kind"
	keysExtensionPath     = "The path of the .wasm module · Enter to go on · Esc to go back"
	keysExtensionPinPath  = "The path of the new build · Enter to go on · Esc to go back"
	keysExtensionName     = "The extension's name: lowercase letters, digits and hyphens · Enter to go on · Esc to go back"
	keysExtensionChecks   = "↑↓ to move · Space or Enter to check · Esc to go back"
	keysExtensionLead     = "↑↓ PgUp PgDn End to scroll · Esc to go back"
	extensionLeadUnread   = "scroll to the end to say yes"
	extensionLeadRead     = "PgUp PgDn to scroll"
	extensionLeadShort    = "make the window taller to see all of it"
	extensionDown         = "unavailable in this session"
	keysExtensionList     = "↑↓ to move · Enter to choose · Esc to close"
)

var kindLabels = map[string]string{
	"output_filter": "output_filter: filters what the model reads from tools",
	"command_check": "command_check: checks commands before they run",
	"edit_check":    "edit_check: checks every edit before it is written",
	"tool":          "tool: offers its tools to the model",
}

var toolsKeys = map[string]string{
	"output_filter": "Tool names separated by commas, such as bash,read · Enter to go on · Esc to go back",
	"command_check": "bash or the names of your command tools, separated by commas, such as bash · Enter to go on · Esc to go back",
}

var toolsTitles = map[string]string{
	"output_filter": "Tools whose output it filters",
	"command_check": "Tools whose commands it checks",
}

type extensionFlow struct {
	entries []ExtensionEntry
	entry   ExtensionEntry
	module  ExtensionModule
	add     ExtensionAdd
	asked   string
	tools   []string
	plan    ExtensionPlan
	lead    []string
	busy    bool
	cancel  context.CancelFunc
	listing int
	counted bool
	stop    context.CancelFunc

	leadTop   int
	leadSeen  int
	leadWidth int
	leadEnd   bool
}

type extensionDoneMsg struct {
	flow  *extensionFlow
	apply func(m *model)
}

type extensionDataMsg struct {
	flow    *extensionFlow
	listing int
	name    string
	data    ExtensionData
	err     error
}

func (m *model) extensionsCommand(args []string) tea.Cmd {
	if len(args) > 0 {
		m.commitUsage("usage: /extensions, with no arguments")
		return nil
	}
	list, err := m.cfg.Extensions.List(context.Background())
	if err != nil {
		m.commitError("couldn't list the extensions: " + m.sanitize(err.Error()))
		return nil
	}
	m.commitReport(m.extensionsReport(list))
	m.panel = &settingsPanel{direct: true, editing: true, ext: &extensionFlow{}}
	m.showExtensions(list.Entries)
	return m.countExtensionData()
}

func (m *model) countExtensionData() tea.Cmd {
	if m.panel == nil || m.panel.ext == nil || m.panel.ext.counted {
		return nil
	}
	f := m.panel.ext
	f.counted = true
	f.stopCounting()
	ctx, stop := context.WithCancel(context.Background())
	f.stop = stop
	ext, listing := m.cfg.Extensions, f.listing
	cmds := make([]tea.Cmd, len(f.entries))
	for i, e := range f.entries {
		name := e.Name
		cmds[i] = func() tea.Msg {
			data, err := ext.Data(ctx, name)
			return extensionDataMsg{flow: f, listing: listing, name: name, data: data, err: err}
		}
	}
	return tea.Batch(cmds...)
}

func (f *extensionFlow) stopCounting() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
}

func (m *model) extensionDataCounted(msg extensionDataMsg) {
	f := msg.flow
	if !m.extensionOpen(f) || msg.listing != f.listing {
		return
	}
	at := slices.IndexFunc(f.entries, func(e ExtensionEntry) bool { return e.Name == msg.name })
	if at < 0 {
		return
	}
	p := m.panel
	if msg.err != nil {
		p.problem = "couldn't count the data of " + m.reveal(msg.name) + ": " + m.sanitize(msg.err.Error())
		return
	}
	f.entries[at].Data, f.entries[at].Known = msg.data, true
	switch {
	case p.kind == settingExtensions:
		p.choices[at+1].cols = m.extensionRow(f.entries[at])
	case p.kind == settingExtensionActions && f.entry.Name == msg.name:
		f.entry = f.entries[at]
		picked := ""
		if p.pick >= 0 && p.pick < len(p.choices) {
			picked = p.choices[p.pick].value
		}
		p.choices = m.extensionActions()
		p.pick = max(slices.IndexFunc(p.choices, func(c settingChoice) bool { return c.value == picked }), 0)
	}
}

func (m *model) extensionsReport(list ExtensionList) report {
	th := m.th
	file := []reportRow{{cols: []span{{"Config file", th.muted}}, value: []span{{shortPath(m.reveal(list.File), m.home), th.plain}}}}
	if len(list.Entries) == 0 {
		return report{heading: extensionsTitle, groups: [][]reportRow{file}, closing: extensionsNone}
	}
	var groups [][]reportRow
	for _, e := range list.Entries {
		module := m.reveal(e.Module)
		if e.Copy {
			module += " (Zest's copy)"
		}
		hash := []span{{e.Hash, th.plain}}
		if e.File != "" {
			hash = append(hash, span{separator + m.sanitize(e.File), th.warning})
		}
		rows := []reportRow{
			{cols: []span{{m.reveal(e.Name), th.accentRegular}}, value: m.extensionState(e)},
			{cols: []span{{"kinds", th.muted}}, value: []span{{m.reveal(e.Kinds), th.plain}}},
			{cols: []span{{"doors", th.muted}}, value: []span{{m.reveal(e.Doors), th.plain}}},
		}
		if e.Unused != "" {
			rows = append(rows, reportRow{cols: []span{{"unused", th.muted}}, value: []span{{m.reveal(e.Unused), th.warning}}})
		}
		groups = append(groups, append(rows,
			reportRow{cols: []span{{"module", th.muted}}, value: []span{{shortPath(module, m.home), th.plain}}},
			reportRow{cols: []span{{"sha256", th.muted}}, value: hash},
		))
	}
	return report{heading: extensionsTitle, groups: append(groups, file), closing: extensionsAbout}
}

func (m *model) extensionState(e ExtensionEntry) []span {
	state := []span{{onOff(e.On), m.th.plain}}
	if e.On && e.Down != "" {
		state = append(state, span{", but " + extensionDown + ": it " + m.sanitize(e.Down), m.th.warning})
	}
	return state
}

func (m *model) showExtensions(entries []ExtensionEntry) {
	p := m.panel
	f := p.ext
	f.entries, f.lead, f.busy = entries, nil, false
	f.listing++
	f.counted = false
	p.kind, p.title, p.text, p.top, p.pick = settingExtensions, extensionsTitle, false, 0, 0
	p.choices = []settingChoice{{value: extensionGoOn, cols: []string{extensionAddLabel}}}
	for i, e := range entries {
		p.choices = append(p.choices, settingChoice{value: strconv.Itoa(i), cols: m.extensionRow(e)})
	}
	p.note = "changes apply from the next session"
}

func (m *model) extensionRow(e ExtensionEntry) []string {
	var about []string
	if e.On && e.Down != "" {
		about = append(about, extensionDown)
	}
	if e.Copy {
		about = append(about, "copy")
	}
	if e.File != "" {
		about = append(about, m.sanitize(e.File))
	}
	data := extensionDataUnknown
	if e.Known {
		data = e.Data.Size
	}
	about = append(about, "data "+data)
	return []string{m.reveal(e.Name), onOff(e.On), strings.Join(about, separator)}
}

func (m *model) extensionActions() []settingChoice {
	f := m.panel.ext
	turn := actionTurnOff
	if !f.entry.On {
		turn = actionTurnOn
	}
	rows := []settingChoice{{value: turn, cols: []string{turn}}, {value: actionRepin, cols: []string{actionRepin}}}
	if f.entry.Data.Stored {
		rows = append(rows, settingChoice{value: actionClear, cols: []string{actionClear}})
	}
	return append(rows, settingChoice{value: actionRemove, cols: []string{actionRemove}}, settingChoice{value: actionBack, cols: []string{actionBack}})
}

func (m *model) relistExtensions() {
	list, err := m.cfg.Extensions.List(context.Background())
	if err != nil {
		m.panel.problem = m.sanitize(err.Error())
		return
	}
	m.showExtensions(list.Entries)
}

func (m *model) extensionChecks(kind settingKind, title string, rows []settingChoice) {
	p := m.panel
	p.kind, p.title, p.text, p.top, p.pick, p.note = kind, title, false, 0, 0, ""
	p.choices = append(rows, settingChoice{value: extensionGoOn, cols: []string{"Go on"}})
}

func (m *model) extensionText(kind settingKind, title string, limit int, value string) {
	p := m.panel
	p.kind, p.title, p.text, p.note = kind, title, true, ""
	p.field = lineField{limit: limit}
	p.field.set(value)
}

func checkbox(on bool, label string) string {
	if on {
		return "[x] " + label
	}
	return "[ ] " + label
}

func (m *model) extensionsKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	f := p.ext
	stroke := k.Keystroke()
	if f.busy {
		if stroke == "esc" || stroke == "ctrl+c" {
			f.cancel()
		}
		return nil
	}
	if stroke == "esc" || stroke == "ctrl+c" {
		if p.kind == settingExtensions {
			f.stopCounting()
			m.panel = nil
			return nil
		}
		p.problem = ""
		m.relistExtensions()
		return nil
	}
	if p.text {
		if stroke != "enter" {
			p.field.key(k)
			return nil
		}
		return m.extensionTyped(strings.TrimSpace(p.field.text()))
	}
	if p.kind == settingExtensionConfirm && m.leadKey(stroke) {
		return nil
	}
	switch stroke {
	case "space":
		checks := p.kind == settingExtensionCopy || p.kind == settingExtensionKinds
		if value := p.choices[p.pick].value; checks && value != extensionGoOn {
			p.problem = ""
			return m.extensionChosen(value)
		}
	case "up":
		p.pick = (max(p.pick, 0) + len(p.choices) - 1) % len(p.choices)
	case "down":
		p.pick = (p.pick + 1) % len(p.choices)
	case "enter":
		p.problem = ""
		return m.extensionChosen(p.choices[p.pick].value)
	}
	return nil
}

func (m *model) leadKey(stroke string) bool {
	f := m.panel.ext
	rows, visible := m.leadWindow()
	switch stroke {
	case "up", "down":
		if f.leadEnd {
			return false
		}
		f.leadTop += map[string]int{"up": -1, "down": 1}[stroke]
	case "pgup":
		f.leadTop -= visible
	case "pgdown":
		f.leadTop += visible
	case "home":
		f.leadTop = 0
	case "end":
		f.leadTop = len(rows) - visible
		if visible > 0 {
			f.leadSeen = max(f.leadSeen, f.leadTop)
		}
	default:
		return false
	}
	return true
}

func (m *model) leadRows() []string {
	var rows []string
	for _, l := range m.panel.ext.lead {
		rows = append(rows, indentedLines(m.th, span{"", m.th.plain}, l, m.width)...)
	}
	return rows
}

func (m *model) leadWindow() (rows []string, visible int) {
	p := m.panel
	rows = m.leadRows()
	room := m.approvalRoom() - max(len(m.confirmTitle(keysExtensionLead)), len(m.confirmTitle(panelListKeys))) - len(choiceRows(m.th, p.choices, p.pick, m.width).all())
	if p.ext.busy {
		room -= len(wrapSpans([]span{{extensionWorking, m.th.muted}}, m.width))
	}
	if p.problem != "" {
		room -= len(problemRows(m.th, p.problem, m.width))
	}
	if len(rows) > room {
		last := len(rows)
		room -= max(len(m.leadNote(last, last, last, extensionLeadUnread)), len(m.leadNote(last, last, last, extensionLeadRead)))
	}
	return rows, min(max(room, 0), len(rows))
}

func (m *model) leadNote(first, last, total int, hint string) []string {
	note := fmt.Sprintf("lines %d-%d of %d%s%s", first, last, total, separator, hint)
	return wrapSpans([]span{{note, m.th.muted}}, m.width)
}

func (m *model) confirmTitle(keys string) []string {
	return wrapSpans([]span{{m.panel.title, m.th.strong}, {separator + keys, m.th.muted}}, m.width)
}

func (m *model) confirmLines() []string {
	th := m.th
	p := m.panel
	f := p.ext
	if f.leadWidth != m.width && !f.leadEnd {
		f.leadTop, f.leadSeen = 0, 0
	}
	f.leadWidth = m.width
	rows, visible := m.leadWindow()
	f.leadTop = min(max(f.leadTop, 0), len(rows)-visible)
	if f.leadTop <= f.leadSeen {
		f.leadSeen = max(f.leadSeen, f.leadTop+visible)
	}
	f.leadEnd = f.leadEnd || visible > 0 && f.leadSeen >= len(rows)
	keys, hint, choices := panelListKeys, extensionLeadRead, p.choices
	if !f.leadEnd {
		keys, hint, choices = keysExtensionLead, extensionLeadUnread, p.choices[:1]
	}
	lines := slices.Clone(rows[f.leadTop : f.leadTop+visible])
	switch {
	case visible == 0:
		lines = append(lines, wrapSpans([]span{{extensionLeadShort, th.warning}}, m.width)...)
	case visible < len(rows):
		lines = append(lines, m.leadNote(f.leadTop+1, f.leadTop+visible, len(rows), hint)...)
	}
	lines = append(lines, m.confirmTitle(keys)...)
	return append(lines, choiceRows(th, choices, p.pick, m.width).all()...)
}

func (m *model) extensionWork(work func(ctx context.Context) func(*model)) tea.Cmd {
	f := m.panel.ext
	ctx, cancel := context.WithCancel(context.Background())
	f.busy, f.cancel = true, cancel
	return func() tea.Msg {
		defer cancel()
		return extensionDoneMsg{flow: f, apply: work(ctx)}
	}
}

func (m *model) extensionDone(msg extensionDoneMsg) {
	msg.flow.busy = false
	msg.apply(m)
}

func (m *model) extensionOpen(f *extensionFlow) bool {
	return m.panel != nil && m.panel.ext == f
}

func (m *model) extensionResult(out string, err error) {
	if out != "" {
		text := m.sanitize(strings.TrimSuffix(out, "\n"))
		m.commit(func() string {
			th := m.th
			var lines []string
			for i, line := range strings.Split(text, "\n") {
				lead := span{"  ", th.plain}
				if i == 0 {
					lead = span{glyphDone + " ", th.success.Bold(true)}
				}
				lines = append(lines, indentedLines(th, lead, line, m.width)...)
			}
			return strings.Join(lines, "\n")
		})
	}
	if err != nil {
		m.commitError(m.sanitize(err.Error()))
	}
	if m.panel != nil && m.panel.ext != nil {
		m.relistExtensions()
	}
}

func indentedLines(th theme, lead span, line string, width int) []string {
	text := strings.TrimLeft(line, " ")
	indent := strings.Repeat(" ", cellWidth(lead.text)+len(line)-len(text))
	first := span{lead.text + strings.Repeat(" ", len(line)-len(text)), lead.style}
	return gutter(first, indent, wrapLines(text, width-len(indent)), th.plain)
}

func (m *model) extensionChosen(value string) tea.Cmd {
	p := m.panel
	f := p.ext
	ext := m.cfg.Extensions
	switch p.kind {
	case settingExtensions:
		if value == extensionGoOn {
			f.add = ExtensionAdd{}
			m.extensionText(settingExtensionPath, extensionAddLabel, extensionPathMax, "")
			return nil
		}
		at, err := strconv.Atoi(value)
		if err != nil || at < 0 || at >= len(f.entries) {
			return nil
		}
		f.entry = f.entries[at]
		p.kind, p.title, p.choices, p.pick, p.top, p.note = settingExtensionActions, m.reveal(f.entry.Name), m.extensionActions(), 0, 0, ""
	case settingExtensionActions:
		name := f.entry.Name
		switch value {
		case actionTurnOff, actionTurnOn:
			return m.extensionWork(func(ctx context.Context) func(*model) {
				out, err := ext.Turn(ctx, name, value == actionTurnOn)
				return func(m *model) { m.extensionResult(out, err) }
			})
		case actionClear:
			m.extensionPlanned(ExtensionPlan{
				Prompt:   "This deletes everything in " + name + "'s state folder.\nThe extension, its pin and whether it is on stay.",
				Question: "Clear " + name + "'s data?",
				Yes:      "yes, delete its data",
				Declined: "nothing was deleted",
				Apply:    func(ctx context.Context) (string, error) { return ext.Clear(ctx, name) },
			}, nil)
		case actionRemove:
			m.extensionPlanned(ExtensionPlan{
				Prompt:   "This deletes " + name + "'s entry, its state folder and Zest's copy of its module,\nif it has one; never your own file.",
				Question: "Remove " + name + "?",
				Yes:      "yes, remove it",
				Declined: "nothing was removed",
				Apply:    func(ctx context.Context) (string, error) { return ext.Remove(ctx, name) },
			}, nil)
		case actionRepin:
			if f.entry.Copy {
				m.extensionText(settingExtensionPinPath, actionRepin+" "+m.reveal(name), extensionPathMax, "")
				return nil
			}
			return m.planPin(name, "")
		default:
			m.relistExtensions()
		}
	case settingExtensionCopy:
		if value != extensionGoOn {
			f.add.Copy = !f.add.Copy
			p.choices[0].cols = []string{checkbox(f.add.Copy, copyCheckbox)}
			return nil
		}
		m.extensionText(settingExtensionName, "Name", extensionNameMax, m.reveal(f.module.Name))
	case settingExtensionKinds:
		if value != extensionGoOn {
			at, err := strconv.Atoi(value)
			if err != nil || at < 0 || at >= len(f.module.Kinds) {
				return nil
			}
			kind := f.module.Kinds[at]
			on := !slices.Contains(f.add.Kinds, kind)
			if on {
				f.add.Kinds = append(f.add.Kinds, kind)
			} else {
				f.add.Kinds = slices.DeleteFunc(f.add.Kinds, func(k string) bool { return k == kind })
			}
			p.choices[at].cols = []string{checkbox(on, kindLabels[kind])}
			return nil
		}
		if len(f.add.Kinds) == 0 {
			p.problem = extensionNoKind
			return nil
		}
		f.tools = nil
		for _, k := range f.module.Kinds {
			if toolsTitles[k] != "" && slices.Contains(f.add.Kinds, k) {
				f.tools = append(f.tools, k)
			}
		}
		return m.nextTools()
	case settingExtensionConfirm:
		if value != extensionYes {
			declined := f.plan.Declined
			m.relistExtensions()
			m.panel.problem = declined
			return nil
		}
		apply := f.plan.Apply
		return m.extensionWork(func(ctx context.Context) func(*model) {
			out, err := apply(ctx)
			return func(m *model) { m.extensionResult(out, err) }
		})
	}
	return nil
}

func (m *model) nextTools() tea.Cmd {
	f := m.panel.ext
	if len(f.tools) == 0 {
		add := f.add
		ext := m.cfg.Extensions
		return m.extensionWork(func(ctx context.Context) func(*model) {
			plan, err := ext.PlanAdd(ctx, add)
			return func(m *model) {
				if err != nil && m.extensionOpen(f) {
					m.extensionText(settingExtensionName, "Name", extensionNameMax, add.Name)
				}
				m.extensionPlanned(plan, err)
			}
		})
	}
	f.asked, f.tools = f.tools[0], f.tools[1:]
	m.extensionText(settingExtensionTools, toolsTitles[f.asked], extensionToolsMax, "")
	return nil
}

func (m *model) planPin(name, path string) tea.Cmd {
	ext := m.cfg.Extensions
	return m.extensionWork(func(ctx context.Context) func(*model) {
		plan, err := ext.PlanPin(ctx, name, path)
		return func(m *model) { m.extensionPlanned(plan, err) }
	})
}

func (m *model) extensionPlanned(plan ExtensionPlan, err error) {
	if m.panel == nil || m.panel.ext == nil {
		return
	}
	p := m.panel
	if err != nil {
		p.problem = m.sanitize(err.Error())
		return
	}
	if plan.Done != "" {
		m.extensionResult(plan.Done, nil)
		return
	}
	p.ext.plan = plan
	p.ext.leadTop, p.ext.leadSeen, p.ext.leadEnd = 0, 0, false
	p.ext.lead = strings.Split(strings.TrimSuffix(m.reveal(plan.Prompt), "\n"), "\n")
	p.kind, p.title, p.text, p.pick, p.top, p.note = settingExtensionConfirm, plan.Question, false, 0, 0, ""
	p.choices = []settingChoice{{value: extensionNo, cols: []string{"no, change nothing"}}, {value: extensionYes, cols: []string{plan.Yes}}}
}

func (m *model) extensionTyped(text string) tea.Cmd {
	p := m.panel
	f := p.ext
	ext := m.cfg.Extensions
	p.problem = ""
	switch p.kind {
	case settingExtensionPath:
		if text == "" {
			return nil
		}
		return m.extensionWork(func(ctx context.Context) func(*model) {
			module, err := ext.Inspect(ctx, text)
			return func(m *model) {
				if !m.extensionOpen(f) {
					return
				}
				if err != nil {
					m.panel.problem = m.sanitize(err.Error())
					return
				}
				f.module = module
				f.add = ExtensionAdd{Path: module.Path}
				m.extensionChecks(settingExtensionCopy, m.reveal(module.Path), []settingChoice{{value: "copy", cols: []string{checkbox(false, copyCheckbox)}}})
				m.panel.note = "a copy keeps working when the file changes or goes; without one, Zest pins your file where it is"
			}
		})
	case settingExtensionPinPath:
		if text == "" {
			return nil
		}
		return m.planPin(f.entry.Name, text)
	case settingExtensionName:
		if text == "" {
			return nil
		}
		f.add.Name, f.add.Kinds, f.add.FilterTools, f.add.CheckTools = text, nil, nil, nil
		var rows []settingChoice
		for i, k := range f.module.Kinds {
			rows = append(rows, settingChoice{value: strconv.Itoa(i), cols: []string{checkbox(false, kindLabels[k])}})
		}
		m.extensionChecks(settingExtensionKinds, "What "+m.reveal(text)+" is used for", rows)
	case settingExtensionTools:
		var tools []string
		for t := range strings.SplitSeq(text, ",") {
			if t = strings.TrimSpace(t); t != "" {
				tools = append(tools, t)
			}
		}
		if len(tools) == 0 {
			return nil
		}
		add := f.add
		if f.asked == "output_filter" {
			add.FilterTools = tools
		} else {
			add.CheckTools = tools
		}
		if err := ext.CheckTools(m.parent, add); err != nil {
			p.problem = m.sanitize(err.Error())
			return nil
		}
		f.add = add
		return m.nextTools()
	}
	return nil
}

func (m *model) extensionLines() []string {
	th := m.th
	p := m.panel
	f := p.ext
	var lines []string
	switch {
	case p.kind == settingExtensionConfirm:
		lines = m.confirmLines()
	case p.text:
		keys := keysExtensionPath
		switch p.kind {
		case settingExtensionPinPath:
			keys = keysExtensionPinPath
		case settingExtensionName:
			keys = keysExtensionName
		case settingExtensionTools:
			keys = toolsKeys[f.asked]
		}
		lines = append(lines, wrapSpans([]span{{p.title, th.strong}}, m.width)...)
		lines = append(lines, wrapSpans([]span{{keys, th.muted}}, m.width)...)
		lines = append(lines, spans(span{glyphUser + " ", th.accentRegular})+p.field.view(m.width-2, th.plain.Reverse(true)))
	default:
		keys := panelListKeys
		switch p.kind {
		case settingExtensions:
			keys = keysExtensionList
		case settingExtensionCopy, settingExtensionKinds:
			keys = keysExtensionChecks
		}
		lines = append(lines, wrapSpans([]span{{p.title, th.strong}, {separator + keys, th.muted}}, m.width)...)
		lines = append(lines, m.markedChoices(choiceRows(th, p.choices, p.pick, m.width), len(lines))...)
		if p.note != "" {
			lines = append(lines, wrapSpans([]span{{p.note, th.muted}}, m.width)...)
		}
	}
	if f.busy {
		lines = append(lines, wrapSpans([]span{{extensionWorking, th.muted}}, m.width)...)
	}
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	return lines
}

func (m *model) markedChoices(rows rowList, head int) []string {
	shown := m.visibleChoices(rows, head)
	if len(shown) == len(rows.all()) {
		return shown
	}
	shown = m.visibleChoices(rows, head+1)
	above := m.panel.top
	below := len(rows.drawn) - above
	for lines := 0; lines < len(shown); below-- {
		lines += len(rows.row(len(rows.drawn) - below))
	}
	var marks []string
	if above > 0 {
		marks = append(marks, fmt.Sprintf("↑ %d more", above))
	}
	if below > 0 {
		marks = append(marks, fmt.Sprintf("↓ %d more", below))
	}
	return append(shown, m.th.muted.Render(fit(strings.Join(marks, separator), m.width)))
}
