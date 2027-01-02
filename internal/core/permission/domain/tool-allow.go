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

const RunsRepeat = "the last run of this was cut off, so it may happen twice; autopilot runs it all the same"

func RunsChanged(changed string) string {
	return changed + "; autopilot runs it all the same"
}

func MCPChangedNotice(c MCPCall, tool string) string {
	if c.FromEditor {
		return "the MCP tool " + tool + " isn't what Zest saved when you allowed it: the program, arguments or address of the editor's server, or the tool's description, title, annotations or schema, differ"
	}
	return "the MCP tool " + tool + " changed since you allowed it: the MCP server now gives it a different description, title, annotations or schema, or you allowed it for an editor's server of that name"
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
