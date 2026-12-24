package main

import (
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const autopilotDocsPage = "reference/commands.md#autopilot"

func permissionsView(store *userConfig, sessions *uiSessions, isolated bool) func() tui.PermissionsView {
	return func() tui.PermissionsView {
		path := store.Path()
		view := tui.PermissionsView{
			Isolate:       isolated,
			AutopilotDocs: docsAddress + autopilotDocsPage,
			Session:       sessions.sessionGrants(),
			Allow:         sourced(store.Current().Entries, path),
			Deny:          sourced(store.Denylist().Entries, path),
			Ask:           append(sourced(permission.BuiltinAsk(), tui.SourceBuiltIn), sourced(store.Asklist().Entries, path)...),
		}
		offered := sessions.mcp.fingerprints()
		for _, entry := range store.MCPTools() {
			fingerprint, ok := offered[entry.Tool]
			view.MCPTools = append(view.MCPTools, tui.AllowedToolState{Tool: entry.Tool, Offered: ok, Changed: ok && fingerprint != entry.Fingerprint})
		}
		sessions.mu.Lock()
		digests := sessions.extensions.toolDigests()
		sessions.mu.Unlock()
		for _, entry := range store.ExtensionTools() {
			digest, ok := digests[entry.Tool]
			view.ExtensionTools = append(view.ExtensionTools, tui.AllowedToolState{Tool: entry.Tool, Offered: ok, Changed: ok && digest != entry.SHA256})
		}
		return view
	}
}

func sourced(entries []permission.Entry, source string) []tui.PermissionEntry {
	out := make([]tui.PermissionEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, tui.PermissionEntry{Entry: e, Source: source})
	}
	return out
}

func (u *uiMCP) fingerprints() map[string]string {
	u.mu.Lock()
	client := u.client
	u.mu.Unlock()
	out := map[string]string{}
	if client == nil {
		return out
	}
	for _, state := range client.States() {
		for _, tool := range state.Tools {
			out[tool.Name()] = tool.Fingerprint()
		}
	}
	return out
}

func (s *uiSessions) sessionGrants() []permission.Entry {
	s.mu.Lock()
	policy := s.policy
	s.mu.Unlock()
	if policy == nil {
		return nil
	}
	return policy.SessionGrants()
}

func (s startedExtensions) toolDigests() map[string]string {
	out := map[string]string{}
	for _, o := range s.offered {
		for _, t := range o.tools {
			out[permission.ExtensionToolPrefix+o.extension.Name+"__"+t.Name] = o.extension.SHA256
		}
	}
	return out
}
