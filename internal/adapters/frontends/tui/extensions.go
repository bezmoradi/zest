package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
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
	Waits  bool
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
	ViewTools   []string
}

type ExtensionPlan struct {
	Prompt   string
	Question string
	Yes      string
	No       string
	Done     string
	Declined string
	Apply    func(context.Context) (string, error)
}

const (
	extensionsCommandName = "/extensions"
	extensionsNone        = "No extensions yet. From your terminal: `zest extension add <file.wasm>`"
	extensionAddLabel     = "Add an extension"
	extensionGoOn         = "\x00go-on"
	extensionYes          = "yes"
	extensionNo           = "no"
	actionTurnOff         = "Turn off"
	actionTurnOn          = "Turn on"
	actionRepin           = "Re-pin"
	actionClear           = "Clear data"
	actionRemove          = "Remove"
	copyCheckbox          = "Copy into Zest's folder"
	extensionPathMax      = 4096
	extensionNameMax      = 64
	extensionToolsMax     = 1024
	extensionWorking      = "working"
	extensionDataUnknown  = "counting"
	extensionNoKind       = "check at least one kind"
	keysExtensionPath     = "The path of the .wasm module" + separator + keysNextBack
	keysExtensionPinPath  = "The path of the new build" + separator + keysNextBack
	keysExtensionName     = "Lowercase letters, digits and hyphens" + separator + keysNextBack
	keysExtensionChecks   = keysMove + separator + "Space or " + keysEnterTo + "check" + separator + keysBack
	keysExtensionLead     = keysAllScroll + separator + keysBack
	extensionLeadUnread   = "scroll to the end to say yes"
	extensionLeadShort    = "make the window taller to see all of it"
	extensionDown         = "unavailable in this session"
)

var kindLabels = map[string]string{
	"output_filter": "output_filter: filters what the model reads from tools",
	"command_check": "command_check: checks commands before they run",
	"edit_check":    "edit_check: checks every edit before it is written",
	"tool":          "tool: offers its tools to the model",
	"panel":         "panel: shows items beside the input; it gets the folder, model, effort, plan, context, cost, limit, shells and whether a draft is kept",
	"view":          "view: draws the results of tools; it gets the folder, what the tool was asked and its result",
	"answer":        "answer: changes how headings, lists and other parts of answers look; it gets the folder and whether the screen is light or dark, and none of their words",
	"command":       "command: adds `/` commands with screens of its own; it gets the folder and the names of the rows you choose",
	"completion":    "completion: completes the word after its sign in the input; it gets the folder and that word, and no other word of your text",
}

var runsLabels = map[screen.OtherKind]string{
	screen.OtherPanel:  "Items",
	screen.OtherView:   "Results",
	screen.OtherAnswer: "Answers",

	screen.OtherCommands:    "Commands",
	screen.OtherCompletions: "Completions",
}

var toolsKeys = map[string]string{
	"output_filter": "Tool names separated by commas, such as bash,read" + separator + keysNextBack,
	"command_check": "bash or the names of your command tools, separated by commas, such as bash" + separator + keysNextBack,
	"view":          "Tool names separated by commas, such as bash,read" + separator + keysNextBack,
}

var toolsTitles = map[string]string{
	"output_filter": "Tools whose output it filters",
	"command_check": "Tools whose commands it checks",
	"view":          "Tools whose results it draws",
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
		m.commitError("usage: `/extensions`, with no arguments")
		return nil
	}
	list, err := m.cfg.Extensions.List(context.Background())
	if err != nil {
		m.commitError("couldn't list the extensions: " + m.errorText(err))
		return nil
	}
	if m.run != nil {
		m.commitExtensions(list)
		return nil
	}
	m.panel = &settingsPanel{direct: true, editing: true, ext: &extensionFlow{}}
	m.showExtensions(list)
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
		p.problem = "couldn't count the data of " + m.reveal(msg.name) + ": " + m.errorText(msg.err)
		return
	}
	f.entries[at].Data, f.entries[at].Known = msg.data, true
	switch {
	case p.kind == settingExtensions:
		p.choices[at+1].row = m.extensionRow(f.entries[at])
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

func (m *model) showExtensions(list ExtensionList) {
	p := m.panel
	f, entries := p.ext, list.Entries
	f.entries, f.lead, f.busy = entries, nil, false
	f.listing++
	f.counted = false
	p.kind, p.title, p.text, p.top, p.pick = settingExtensions, "", false, 0, 0
	p.choices = []settingChoice{choiceOf(extensionGoOn, extensionAddLabel)}
	for i, e := range entries {
		p.choices = append(p.choices, settingChoice{value: strconv.Itoa(i), row: m.extensionRow(e)})
	}
	p.note, p.facts = "", m.extensionsFacts(list)
}

func (m *model) extensionsFacts(list ExtensionList) []screen.Value {
	var facts []screen.Value
	if len(list.Entries) == 0 {
		facts = details(extensionsNone)
	}
	for _, r := range m.cfg.Others.Runs() {
		if r.Kind != screen.OtherScript {
			continue
		}
		facts = append(facts, details("Item "+r.Name+separator+m.runsText(r))...)
		if r.Why != "" {
			facts = append(facts, exactly(screen.Warning, m.stoppedText(r)))
		}
	}
	return append(facts, details("Saved in "+shortPath(m.reveal(list.File), m.home)+appliesItself)...)
}

func (m *model) commitExtensions(list ExtensionList) {
	s := listScreen{facts: m.extensionsFacts(list)}
	for _, e := range list.Entries {
		s.rows = append(s.rows, m.extensionListed(e))
	}
	m.commitToLookAt(s, "open `/extensions` once it ends to add or change one")
}

func (m *model) extensionRow(e ExtensionEntry) screen.Record {
	data := extensionDataUnknown
	if e.Known {
		data = e.Data.Size
	}
	row := m.extensionListed(e)
	row.Text = append(row.Text, details(separator+"data "+data)...)
	return row
}

func (m *model) extensionListed(e ExtensionEntry) screen.Record {
	about := details(m.reveal(e.Kinds))
	if e.Copy {
		about = append(about, details(separator+"copy")...)
	}
	row := screen.Record{Name: m.reveal(e.Name), Values: []screen.Value{value(screen.Plain, onOff(e.On))}, Text: about}
	for i, problem := range m.extensionProblems(e) {
		if i > 0 {
			row.Below = append(row.Below, value(screen.Warning, separator))
		}
		row.Below = append(row.Below, problem)
	}
	return row
}

func (m *model) extensionProblems(e ExtensionEntry) []screen.Value {
	problems := m.extensionFaults(e)
	if e.Unused != "" {
		problems = append(problems, exactly(screen.Warning, "unused: "+m.revealLine(e.Unused)))
	}
	return problems
}

func (m *model) extensionFaults(e ExtensionEntry) []screen.Value {
	var faults []screen.Value
	if e.On && e.Down != "" {
		faults = append(faults, value(screen.Warning, extensionDown+": it "+m.sanitize(e.Down)))
	}
	if e.Waits {
		faults = append(faults, value(screen.Warning, afterReload))
	}
	for _, r := range m.runsOf(e) {
		if r.Why != "" {
			faults = append(faults, exactly(screen.Warning, string(r.Kind)+" "+m.stoppedText(r)))
		}
	}
	if e.File != "" {
		faults = append(faults, exactly(screen.Warning, m.revealLine(e.File)))
	}
	return faults
}

func (m *model) extensionFacts(e ExtensionEntry) []screen.Record {
	var facts []screen.Record
	for _, fault := range m.extensionFaults(e) {
		facts = append(facts, screen.Record{Text: []screen.Value{fault}})
	}
	facts = append(facts, exactRow("Used for", m.reveal(e.Kinds)), exactRow("Doors", m.revealLine(e.Doors)))
	if e.Unused != "" {
		facts = append(facts, screen.Record{Name: "Unused", Text: []screen.Value{exactly(screen.Warning, m.revealLine(e.Unused))}})
	}
	for _, r := range m.runsOf(e) {
		facts = append(facts, exactRow(runsLabels[r.Kind], m.runsText(r)))
	}
	module := m.revealLine(e.Module)
	if e.Copy {
		module += " (Zest's copy)"
	}
	return append(facts, exactRow("Module", shortPath(module, m.home)), exactRow("SHA-256", e.Hash))
}

func (m *model) runsOf(e ExtensionEntry) []screen.OtherRuns {
	return slices.DeleteFunc(slices.Concat(m.cfg.Others.Runs(), m.cfg.Drawers.Runs()), func(r screen.OtherRuns) bool {
		return r.Kind == screen.OtherScript || r.Name != e.Name
	})
}

func (m *model) runsText(r screen.OtherRuns) string {
	text := "ran " + agentdomain.CountOf(r.Runs, "time", "times")
	if r.Kind != screen.OtherScript {
		text += separator + "used the network " + agentdomain.CountOf(r.NetworkUses, "time", "times")
	}
	return text
}

func (m *model) stoppedText(r screen.OtherRuns) string {
	if r.Stopped {
		return "stopped: " + m.revealLine(r.Why)
	}
	return "failed: " + m.revealLine(r.Why)
}

func (m *model) extensionActions() []settingChoice {
	f := m.panel.ext
	turn := actionTurnOff
	if !f.entry.On {
		turn = actionTurnOn
	}
	rows := []settingChoice{choiceOf(turn, turn), choiceOf(actionRepin, actionRepin)}
	if f.entry.Data.Stored {
		rows = append(rows, choiceOf(actionClear, actionClear))
	}
	return append(rows, choiceOf(actionRemove, actionRemove))
}

func (m *model) relistExtensions() {
	list, err := m.cfg.Extensions.List(context.Background())
	if err != nil {
		m.panel.problem = m.errorText(err)
		return
	}
	m.showExtensions(list)
}

func (m *model) showWhichExtensionsWork() {
	p := m.panel
	f := p.ext
	list, err := m.cfg.Extensions.List(context.Background())
	if err != nil {
		p.problem = m.errorText(err)
		return
	}
	for _, now := range list.Entries {
		at := slices.IndexFunc(f.entries, func(e ExtensionEntry) bool { return e.Name == now.Name })
		if at < 0 {
			continue
		}
		f.entries[at].Down, f.entries[at].Waits = now.Down, now.Waits
		if p.kind == settingExtensions {
			p.choices[at+1].row = m.extensionRow(f.entries[at])
		}
		if f.entry.Name == now.Name {
			f.entry.Down, f.entry.Waits = now.Down, now.Waits
		}
	}
}

func (m *model) extensionChecks(kind settingKind, title string, rows []settingChoice) {
	p := m.panel
	p.kind, p.title, p.text, p.top, p.pick, p.note, p.facts = kind, title, false, 0, 0, "", nil
	p.choices = append(rows, choiceOf(extensionGoOn, "Go on"))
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
	stroke := strokeOf(k)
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
	if p.factKey(stroke) || p.kind == settingExtensionConfirm && m.leadKey(stroke) {
		return nil
	}
	p.pick, _ = moved(stroke, p.pick, len(p.choices))
	switch stroke {
	case "space":
		checks := p.kind == settingExtensionCopy || p.kind == settingExtensionKinds
		if value := p.choices[p.pick].value; checks && value != extensionGoOn {
			p.problem = ""
			return m.extensionChosen(value)
		}
	case "enter":
		p.problem = ""
		return m.extensionChosen(p.choices[p.pick].value)
	}
	return nil
}

func (m *model) leadKey(stroke string) bool {
	f := m.panel.ext
	rows, visible := m.leadWindow()
	if f.leadEnd && (stroke == "up" || stroke == "down") {
		return false
	}
	top, ok := scrolled(stroke, f.leadTop, visible, len(rows)-visible)
	if !ok {
		return false
	}
	f.leadTop = top
	if stroke == "end" && visible > 0 {
		f.leadSeen = max(f.leadSeen, f.leadTop)
	}
	return true
}

func (m *model) leadRows() []string {
	var rows []string
	for _, l := range m.panel.ext.lead {
		rows = append(rows, indentedLines(m.th, span{sideMargin, m.th.plain}, l, m.width)...)
	}
	return rows
}

func (m *model) leadWindow() (rows []string, visible int) {
	p := m.panel
	rows = m.leadRows()
	room := m.approvalRoom() - max(len(m.confirmTitle(keysExtensionLead)), len(m.confirmTitle(keysPickBack))) - len(choiceList(m.th, m.width, p.choices, p.pick).whole())
	if p.ext.busy {
		room -= len(noteLines(m.th, m.width, extensionWorking))
	}
	if p.problem != "" {
		room -= len(problemRows(m.th, p.problem, m.width))
	}
	if len(rows) > room {
		last := len(rows)
		room -= max(len(m.leadNote(last, last, last, extensionLeadUnread)), len(m.leadNote(last, last, last, keysPages)))
	}
	return rows, min(max(room, 0), len(rows))
}

func (m *model) leadNote(first, last, total int, hint string) []string {
	note := fmt.Sprintf("lines %d-%d of %d%s%s", first, last, total, separator, hint)
	return noteLines(m.th, m.width, note)
}

func (m *model) confirmTitle(keys string) []string {
	return titleLines(m.th, m.width, m.panel.title, keys)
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
	keys, hint, choices := keysPickBack, keysPages, p.choices
	if !f.leadEnd {
		keys, hint, choices = keysExtensionLead, extensionLeadUnread, p.choices[:1]
	}
	lines := slices.Clone(rows[f.leadTop : f.leadTop+visible])
	switch {
	case visible == 0:
		lines = append(lines, warningLines(th, m.width, extensionLeadShort)...)
	case visible < len(rows):
		lines = append(lines, m.leadNote(f.leadTop+1, f.leadTop+visible, len(rows), hint)...)
	}
	lines = append(lines, m.confirmTitle(keys)...)
	shown := choiceList(th, m.width, choices, p.pick)
	shown.notes = m.extensionNotes()
	return append(lines, m.visibleChoices(shown, len(lines))...)
}

func (m *model) extensionNotes() []string {
	var notes []string
	if m.panel.note != "" {
		notes = noteLines(m.th, m.width, m.panel.note)
	}
	if m.panel.ext.busy {
		notes = append(notes, noteLines(m.th, m.width, extensionWorking)...)
	}
	return notes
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
		m.commitDoneText(text)
	}
	if err != nil {
		m.commitError(m.errorText(err))
	} else if m.cfg.Reload != nil {
		m.reload(keyUse{})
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
		p.facts = nil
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
				Yes:      "Delete",
				No:       cancelLabel,
				Declined: "nothing was deleted",
				Apply:    func(ctx context.Context) (string, error) { return ext.Clear(ctx, name) },
			}, nil)
		case actionRemove:
			m.extensionPlanned(ExtensionPlan{
				Prompt:   "This deletes " + name + "'s entry, its state folder and Zest's copy of its module,\nif it has one; never your own file.",
				Question: "Remove " + name + "?",
				Yes:      removeLabel,
				No:       cancelLabel,
				Declined: "nothing was removed",
				Apply:    func(ctx context.Context) (string, error) { return ext.Remove(ctx, name) },
			}, nil)
		case actionRepin:
			if f.entry.Copy {
				m.extensionText(settingExtensionPinPath, actionRepin+" "+m.reveal(name), extensionPathMax, "")
				return nil
			}
			return m.planPin(name, "")
		}
	case settingExtensionCopy:
		if value != extensionGoOn {
			f.add.Copy = !f.add.Copy
			p.choices[0].row.Name = checkbox(f.add.Copy, copyCheckbox)
			return nil
		}
		m.extensionText(settingExtensionName, "Name", extensionNameMax, m.typable(f.module.Name))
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
			p.choices[at].row.Name = checkbox(on, kindLabels[kind])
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
		p.problem = m.errorText(err)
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
	p.facts = nil
	p.choices = []settingChoice{choiceOf(extensionNo, plan.No), choiceOf(extensionYes, plan.Yes)}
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
					m.panel.problem = m.errorText(err)
					return
				}
				f.module = module
				f.add = ExtensionAdd{Path: module.Path}
				m.extensionChecks(settingExtensionCopy, m.revealLine(module.Path), []settingChoice{choiceOf("copy", checkbox(false, copyCheckbox))})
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
		f.add.Name, f.add.Kinds, f.add.FilterTools, f.add.CheckTools, f.add.ViewTools = text, nil, nil, nil, nil
		var rows []settingChoice
		for i, k := range f.module.Kinds {
			rows = append(rows, choiceOf(strconv.Itoa(i), checkbox(false, kindLabels[k])))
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
		switch f.asked {
		case "output_filter":
			add.FilterTools = tools
		case "view":
			add.ViewTools = tools
		default:
			add.CheckTools = tools
		}
		if err := ext.CheckTools(m.parent, add); err != nil {
			p.problem = m.errorText(err)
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
		lines = append(lines, titleLines(th, m.width, p.title, keys)...)
		lines = append(lines, p.field.line(th, m.width))
	default:
		keys := keysPickBack
		switch p.kind {
		case settingExtensions:
			keys = keysPickClose
		case settingExtensionCopy, settingExtensionKinds:
			keys = keysExtensionChecks
		}
		lines = append(lines, titleLines(th.aboveList(), m.width, p.title, keys)...)
		shown := choiceList(th, m.width, p.choices, p.pick)
		shown.facts, shown.spelled = p.facts, true
		if p.kind == settingExtensionActions {
			shown.factRows = m.extensionFacts(f.entry)
		}
		shown.notes = m.extensionNotes()
		lines = append(lines, m.visibleChoices(shown, len(lines))...)
	}
	if f.busy && p.text {
		lines = append(lines, noteLines(th, m.width, extensionWorking)...)
	}
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	return lines
}
