package tui

import (
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	permissionsCommandName = "/permissions"
	permissionsAbout       = "Add or remove a rule in the panel below or with zest permissions add and remove; a change made to the config file by hand applies after /reload."
	permissionsAboutBusy   = "To add or remove a rule, send /permissions again once the run is over; a change made with zest permissions add or remove, or by hand, applies after /reload."
	allowedToolOK          = "ok"
	allowedToolChanged     = "changed, will ask again"
	mcpToolNotOffered      = "no running server offers it now"
	extensionNotOffered    = "no extension in this session offers it"
	isolateOnText          = "in a container (--isolate)"
	isolateOffText         = "on this computer, with your account's permissions"
	permissionsNoEntry     = "none"
	sessionGrantNote       = "until this session ends"
)

const SourceBuiltIn = "built-in"

type PermissionEntry struct {
	Entry  permission.Entry
	Source string
}

type AllowedToolState struct {
	Tool    string
	Offered bool
	Changed bool
}

type PermissionsView struct {
	Isolate        bool
	Session        []permission.Entry
	Allow          []PermissionEntry
	Deny           []PermissionEntry
	Ask            []PermissionEntry
	MCPTools       []AllowedToolState
	ExtensionTools []AllowedToolState
}

func (m *model) permissionsCommand(args []string) {
	if len(args) > 0 {
		m.commitUsage("usage: /permissions, with no arguments")
		return
	}
	view := m.cfg.Permissions()
	th := m.th
	autopilot := "off"
	if m.session.Autopilot != nil && m.session.Autopilot.Autopilot() {
		autopilot = "on"
	}
	where := isolateOffText
	if view.Isolate {
		where = isolateOnText
	}
	state := []reportRow{
		{cols: []span{{"Autopilot", th.muted}}, value: []span{{autopilot, th.plain}}},
		{cols: []span{{"Commands run", th.muted}}, value: []span{{where, th.plain}}},
	}
	groups := [][]reportRow{state,
		m.entryRows("allow", view.Allow),
		m.entryRows("deny", view.Deny),
		m.entryRows("ask", view.Ask),
		m.allowedToolRows("mcp", mcpToolNotOffered, view.MCPTools),
		m.allowedToolRows("extension", extensionNotOffered, view.ExtensionTools),
		m.sessionRows(view.Session),
	}
	var always []reportRow
	for _, text := range permission.AutopilotAlwaysAsks() {
		always = append(always, reportRow{cols: []span{{"autopilot", th.muted}}, value: []span{{text, th.plain}}})
	}
	about := permissionsAbout
	if m.run != nil {
		about = permissionsAboutBusy
	}
	m.commitReport(report{heading: "Permissions", groups: append(groups, always), closing: about})
	m.openRules(false)
}

func (m *model) entryRows(list string, entries []PermissionEntry) []reportRow {
	th := m.th
	if len(entries) == 0 {
		return []reportRow{{cols: []span{{list, th.accentRegular}}, value: []span{{permissionsNoEntry, th.muted}}}}
	}
	rows := make([]reportRow, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, reportRow{
			cols:  []span{{list, th.accentRegular}},
			value: []span{{m.reveal(e.Entry.String()), th.command}, {separator + "from " + m.source(e.Source), th.muted}},
		})
	}
	return rows
}

func (m *model) sessionRows(entries []permission.Entry) []reportRow {
	th := m.th
	if len(entries) == 0 {
		return []reportRow{{cols: []span{{"session", th.accentRegular}}, value: []span{{permissionsNoEntry, th.muted}}}}
	}
	rows := make([]reportRow, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, reportRow{
			cols:  []span{{"session", th.accentRegular}},
			value: []span{{m.reveal(e.String()), th.command}, {separator + sessionGrantNote, th.muted}},
		})
	}
	return rows
}

func (m *model) source(source string) string {
	if source == SourceBuiltIn {
		return source
	}
	return shortPath(m.reveal(source), m.home)
}

func (m *model) allowedToolRows(list, notOffered string, tools []AllowedToolState) []reportRow {
	th := m.th
	if len(tools) == 0 {
		return []reportRow{{cols: []span{{list, th.accentRegular}}, value: []span{{permissionsNoEntry, th.muted}}}}
	}
	rows := make([]reportRow, 0, len(tools))
	for _, t := range tools {
		status, style := allowedToolOK, th.success
		switch {
		case !t.Offered:
			status, style = notOffered, th.muted
		case t.Changed:
			status, style = allowedToolChanged, th.warning
		}
		rows = append(rows, reportRow{
			cols:  []span{{list, th.accentRegular}},
			value: []span{{m.reveal(t.Tool), th.command}, {separator, th.muted}, {status, style}},
		})
	}
	return rows
}
