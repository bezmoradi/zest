package tui

import (
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	permissionsCommandName = "/permissions"
	allowedToolOK          = "ok"
	allowedToolChanged     = "changed, will ask again"
	mcpToolNotOffered      = "no running server offers it now"
	extensionNotOffered    = "no extension in this session offers it"
	isolateOnText          = "in a container (`--isolate`)"
	sessionGrantsTitle     = "This session"
	allowedToolsAbout      = "run without asking"
)

type AllowedToolState struct {
	Tool    string
	Offered bool
	Changed bool
}

type PermissionsView struct {
	Isolate        bool
	Asks           asks.Set
	Session        []permission.Entry
	Allow          []permission.Entry
	Deny           []permission.Entry
	Ask            []permission.Entry
	MCPTools       []AllowedToolState
	ExtensionTools []AllowedToolState
}

func (v PermissionsView) rules() permission.Rules {
	return permission.Rules{Kinds: v.Asks, Allow: v.Allow, Deny: v.Deny, Ask: v.Ask}
}

func (m *model) permissionsCommand(args []string) {
	if len(args) > 0 {
		m.commitError("usage: `/permissions`, with no arguments")
		return
	}
	m.openOrShow(m.permissionsScreen, "open `/permissions` once it ends to change it")
}

func (m *model) permissionsScreen() listScreen {
	view := m.cfg.Permissions()
	s := listScreen{actions: actions{}, safety: true}
	s.rows = []screen.Record{{Name: addRuleLabel, Action: s.actions.named("add", m.addRule)}}
	add := func(title, about string, rows []screen.Record, err error) {
		if err != nil && s.problem == "" {
			s.problem = m.errorText(err)
		}
		for i := range rows {
			rows[i].Group, rows[i].GroupNote = title, about
		}
		s.rows = append(s.rows, rows...)
	}
	addSaved := func(title, about, key string, inUse []screen.Record) {
		rows, err := m.withSaved(s.actions, key, inUse)
		add(title, about, rows, err)
	}
	inUse := view.rules()
	saved, err := m.savedRules(inUse)
	add(askKindsTitle, askKindsSummary(saved.Kinds), m.askKindRows(s.actions, inUse.Kinds, saved.Kinds, err), err)
	for _, list := range ruleLists {
		entries := map[string][]permission.Entry{allowKey: view.Allow, denyKey: view.Deny, askKey: view.Ask}[list.key]
		addSaved(list.title, list.about, list.key, m.ruleRows(entries))
	}
	add(builtInTitle, builtInAbout(view.Isolate), m.builtInRows(s.actions, inUse, saved, err), err)
	addSaved("MCP tools", allowedToolsAbout, allowMCPKey, m.allowedToolRows(mcpToolNotOffered, view.MCPTools))
	addSaved("Extension tools", allowedToolsAbout, allowExtKey, m.allowedToolRows(extensionNotOffered, view.ExtensionTools))
	for _, e := range view.Session {
		name := m.reveal(e.Typed())
		s.rows = append(s.rows, screen.Record{Group: sessionGrantsTitle, GroupNote: "runs without asking until the session ends", Name: name, Action: s.actions.named("say", m.answerRow(name+" asks again in the next session, such as one you start with `/new`"))})
	}
	s.facts = details(m.savedIn())
	return s
}

func (m *model) withSaved(does actions, key string, inUse []screen.Record) ([]screen.Record, error) {
	saved, err := m.savedEntries(key)
	rows := make([]screen.Record, 0, len(inUse)+len(saved))
	for _, row := range inUse {
		at := slices.IndexFunc(saved, func(e SavedEntry) bool { return m.reveal(e.name()) == row.Name })
		switch {
		case err != nil:
			row.Action = does.named("say", m.answerRow(m.configUnread(err)))
		case at < 0:
			row.Text = []screen.Value{value(screen.Warning, goneFromFile)}
			row.Action = does.named("say", m.answerRow(row.Name+goneFromFileLong))
		default:
			row.Action = does.named("remove", m.removeRow(saved[at]))
			saved = slices.Delete(saved, at, at+1)
		}
		rows = append(rows, row)
	}
	for _, e := range saved {
		rows = append(rows, screen.Record{Name: m.reveal(e.name()), Text: []screen.Value{value(screen.Warning, inUseOnReload)}, Action: does.named("remove", m.removeRow(e))})
	}
	return rows, err
}

func (m *model) configUnread(err error) string {
	return "Zest can't read the config file: " + m.errorText(err)
}

func (m *model) ruleRows(entries []permission.Entry) []screen.Record {
	rows := make([]screen.Record, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, screen.Record{Name: m.reveal(e.Typed())})
	}
	return rows
}

func (m *model) answeringUnread(does actions, rows []screen.Record, err error) []screen.Record {
	if err == nil {
		return rows
	}
	for i := range rows {
		rows[i].Action = does.named("say", m.answerRow(m.configUnread(err)))
	}
	return rows
}

func (m *model) allowedToolRows(notOffered string, tools []AllowedToolState) []screen.Record {
	rows := make([]screen.Record, 0, len(tools))
	for _, t := range tools {
		status, how := allowedToolOK, screen.Good
		switch {
		case !t.Offered:
			status, how = notOffered, screen.Muted
		case t.Changed:
			status, how = allowedToolChanged, screen.Warning
		}
		rows = append(rows, screen.Record{Name: m.reveal(t.Tool), Text: []screen.Value{value(how, status)}})
	}
	return rows
}
