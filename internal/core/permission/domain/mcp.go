package domain

type MCPAllowEntry struct {
	Tool        string
	Fingerprint string
}

func FindMCPAllow(entries []MCPAllowEntry, tool string) (MCPAllowEntry, bool) {
	for _, e := range entries {
		if e.Tool == tool {
			return e, true
		}
	}
	return MCPAllowEntry{}, false
}

func MCPToolNames(entries []MCPAllowEntry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.Tool)
	}
	return names
}

func MCPChangedNotice(tool string) string {
	return tool + " changed since you allowed it: the MCP server now gives it a different description, title, annotations or schema, so it asks again"
}
