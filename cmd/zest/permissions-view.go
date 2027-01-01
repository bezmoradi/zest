package main

import (
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func permissionsView(store *userConfig, sessions *uiSessions, isolated bool) func() tui.PermissionsView {
	return func() tui.PermissionsView {
		view := tui.PermissionsView{
			Isolate: isolated,
			Asks:    store.AskKinds(),
			Session: sessions.sessionGrants(),
			Allow:   store.Current().Entries,
			Deny:    store.Denylist().Entries,
			Ask:     store.Asklist().Entries,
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
