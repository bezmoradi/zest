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

func RunsChanged(changed string) string {
	return changed + "; autopilot runs it all the same"
}

func MCPChangedNotice(tool string) string {
	return "the MCP tool " + tool + " changed since you allowed it: the MCP server now gives it a different description, title, annotations or schema"
}

type ExtensionAllowEntry struct {
	Tool   string
	SHA256 string
}

func FindExtensionAllow(entries []ExtensionAllowEntry, tool string) (ExtensionAllowEntry, bool) {
	for _, e := range entries {
		if e.Tool == tool {
			return e, true
		}
	}
	return ExtensionAllowEntry{}, false
}

func ExtensionToolNames(entries []ExtensionAllowEntry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.Tool)
	}
	return names
}

func ExtensionChangedNotice(c ExtensionCall, tool string) string {
	return "the extension " + c.Entry + " changed since you allowed " + tool + ": its module's SHA-256 isn't the one saved in " + ExtensionAllowKey
}
