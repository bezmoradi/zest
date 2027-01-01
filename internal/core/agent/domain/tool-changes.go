package domain

import (
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func ToolsChanged(before []conversation.ToolSpec, c conversation.ToolChanges) string {
	var added, changed []string
	for _, t := range c.Added {
		at := slices.IndexFunc(before, func(old conversation.ToolSpec) bool { return old.Name == t.Name })
		switch {
		case at < 0:
			added = append(added, t.Name)
		case !before[at].SameDefinition(t):
			changed = append(changed, t.Name)
		}
	}
	gone := slices.DeleteFunc(slices.Clone(c.Removed), func(name string) bool {
		return !slices.ContainsFunc(before, func(old conversation.ToolSpec) bool { return old.Name == name })
	})
	var texts []string
	if parts := changeParts(added, changed, gone); parts != "" {
		texts = append(texts, "Your tools changed before this message: "+parts+
			". Use each as your tool list describes it now, also where your instructions at the start say something else; a call to one that is gone is refused.")
	}
	now := servers(c.On(before))
	if parts := changeParts(serversChanged(servers(before), now)); parts != "" && len(now) > 0 {
		texts = append(texts, "The MCP servers behind the toolbox changed before this message: "+parts+
			". Search or open a tool again before you call it.")
	}
	return strings.Join(texts, "\n")
}

func changeParts(added, changed, gone []string) string {
	var parts []string
	for _, kind := range []struct {
		label string
		names []string
	}{{"new: ", added}, {"changed: ", changed}, {"gone: ", gone}} {
		if len(kind.names) > 0 {
			parts = append(parts, kind.label+strings.Join(kind.names, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func servers(tools []conversation.ToolSpec) []conversation.ToolServer {
	var all []conversation.ToolServer
	for _, t := range tools {
		all = append(all, t.Servers...)
	}
	return all
}

func serversChanged(before, now []conversation.ToolServer) (added, changed, gone []string) {
	for _, s := range now {
		at := serverAt(before, s.Name)
		switch {
		case at < 0:
			added = append(added, s.Name)
		case before[at] != s:
			changed = append(changed, s.Name)
		}
	}
	for _, s := range before {
		if serverAt(now, s.Name) < 0 {
			gone = append(gone, s.Name)
		}
	}
	return added, changed, gone
}

func serverAt(all []conversation.ToolServer, name string) int {
	return slices.IndexFunc(all, func(s conversation.ToolServer) bool { return s.Name == name })
}
