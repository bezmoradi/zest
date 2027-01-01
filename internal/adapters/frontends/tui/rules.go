package tui

import (
	"context"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

const (
	removeLabel      = "Remove"
	addRuleLabel     = "Add a rule"
	addHookLabel     = "Add a hook"
	panelRuleText    = "A command, such as npm test, or npm * for every npm command" + separator + keysNextBack
	panelHookText    = `A TOML inline table, such as {event = "turn_end", command = ["make", "check"]}` + separator + keysSaveBack
	hooksKey         = "hooks"
	extensionsKey    = "extensions"
	itemsKey         = "ui.items"
	allowKey         = "permissions.allow"
	denyKey          = "permissions.deny"
	askKey           = "permissions.ask"
	allowMCPKey      = "permissions.allow_mcp_tools"
	allowExtKey      = "permissions.allow_extension_tools"
	goneFromFile     = "no longer in the config file"
	goneFromFileLong = " is no longer in the config file. It applies until `/reload`"
)

type SavedEntry struct {
	Key   string
	Label string
	Nth   int
}

func (e SavedEntry) name() string {
	if name, err := strconv.Unquote(e.Label); err == nil {
		return name
	}
	return e.Label
}

func (m *model) savedEntries(key string) ([]SavedEntry, error) {
	labels, err := m.cfg.Settings.ListEntries(key)
	return entriesOf(key, labels), err
}

func entriesOf(key string, labels []string) []SavedEntry {
	entries := make([]SavedEntry, 0, len(labels))
	seen := map[string]int{}
	for _, label := range labels {
		seen[label]++
		entries = append(entries, SavedEntry{Key: key, Label: label, Nth: seen[label]})
	}
	return entries
}

func (m *model) removeRow(e SavedEntry) func() tea.Cmd {
	return func() tea.Cmd {
		m.askToConfirm("Remove "+m.reveal(e.Label)+" from "+m.settingName(e.Key)+"?", removeLabel, func() { m.removeEntry(e) })
		return nil
	}
}

func (m *model) removeEntry(e SavedEntry) {
	settings := m.cfg.Settings
	m.removing(e.Key, e.Label, func(ctx context.Context) (EntryChange, error) { return settings.RemoveEntry(ctx, e) })
}

func (m *model) removeEvery(key, label string) {
	settings := m.cfg.Settings
	m.removing(key, label, func(ctx context.Context) (EntryChange, error) { return settings.RemoveEvery(ctx, key, label) })
}

func (m *model) removing(key, label string, remove func(ctx context.Context) (EntryChange, error)) {
	p, change := m.panel, EntryChange{}
	var job *saveJob
	job = m.saveInPanelOr(keysSaving, func(ctx context.Context) (err error) {
		change, err = remove(ctx)
		return err
	}, func() {
		if change.Wrote {
			m.entrySaved([]cell{{"removed ", asDetail}, {m.reveal(label), asValue | exact}, {" from " + m.settingName(key), asDetail}}, m.reveal(keyNamed(change.Warning, key, m.settingName(key))))
		} else {
			m.nothingWritten(m.reveal(label) + " is no longer in " + m.settingName(key))
		}
		m.redrawScreen(p)
	}, func(err error) {
		if job.ctx.Err() != nil {
			return
		}
		m.redrawScreen(p)
		p.problem = keyNamed(m.errorText(err), key, m.settingName(key))
	})
}

func (m *model) addEntry(key, value string) {
	settings := m.cfg.Settings
	var change EntryChange
	m.saveOnScreen(func(ctx context.Context) (err error) {
		change, err = settings.AddEntry(ctx, key, value)
		return err
	}, func() {
		if !change.Wrote {
			m.nothingWritten(m.reveal(change.Label) + " is already in " + m.settingName(key))
			return
		}
		m.entrySaved([]cell{{"added ", asDetail}, {m.reveal(change.Label), asValue | exact}, {" to " + m.settingName(key), asDetail}}, m.reveal(change.Warning))
	})
}

func (m *model) entrySaved(line []cell, warning string) {
	m.commitDone(line)
	if warning != "" {
		m.commitWarning(warning)
	}
	m.useSaved()
}

func (m *model) nothingWritten(note string) {
	m.commitNote(note+", so nothing was written", asDetail)
	m.useSaved()
}

func (m *model) useSaved() {
	if m.noteSaved("") {
		m.sayKeyUse(keyUse{})
		return
	}
	if m.cfg.Reload != nil {
		m.reload(keyUse{})
	}
}

func (m *model) addRule() tea.Cmd {
	m.askText(addRuleLabel, panelRuleText, func(text string) {
		var lists []way
		for _, list := range ruleLists {
			lists = append(lists, way{name: list.name, text: details(list.about), enter: func() tea.Cmd {
				m.addEntry(list.key, text)
				return nil
			}})
		}
		m.askChoice("Add "+m.reveal(text)+" to", lists...)
	})
	return nil
}

func (m *model) addHook() tea.Cmd {
	m.askText(addHookLabel, panelHookText, func(text string) { m.addEntry(hooksKey, text) })
	return nil
}

type ruleList struct {
	key   string
	name  string
	title string
	about string
}

var ruleLists = []ruleList{
	{key: allowKey, name: "allow", title: "Allow", about: "runs without asking"},
	{key: denyKey, name: "deny", title: "Deny", about: "never runs"},
	{key: askKey, name: "ask", title: "Ask", about: "asks, even with autopilot on"},
}
