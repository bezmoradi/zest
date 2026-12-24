package domain

import "errors"

const AutopilotOnEffect = "Commands and edits now run without asking, except the few autopilot still asks for; /undo takes back only their file changes in the project, so commit first."

const AutopilotOnNotice = "autopilot: on. " + AutopilotOnEffect

const HomeRootReason = "the session root is your home folder or holds it, so autopilot could change files such as ~/.gitconfig and ~/.ssh/config without asking; start Zest in a project folder"

var ErrAutopilotAtHome = errors.New("autopilot can't be turned on here: " + HomeRootReason)

type Offer struct {
	AlwaysAllow   bool
	AllowlistPath string
	Entries       []Entry
	AllowSession  bool
}

type EffectKind int

const (
	EffectAllowlistAdded EffectKind = iota + 1
	EffectAllowlistHad
	EffectAllowlistFailed
	EffectAllowlistUpdated
	EffectSessionGranted
)

type Effect struct {
	Kind  EffectKind
	Entry Entry
	Tool  string
	List  ToolList
	Path  string
	Err   error
}

type ToolList struct {
	Key    string
	Digest string
}

const (
	MCPAllowKey       = "permissions.allow_mcp_tools"
	ExtensionAllowKey = "permissions.allow_extension_tools"
)

var (
	MCPToolList       = ToolList{Key: MCPAllowKey, Digest: "fingerprint"}
	ExtensionToolList = ToolList{Key: ExtensionAllowKey, Digest: "SHA-256"}
)

func (e Effect) TakenBackWith() string {
	switch {
	case e.Kind != EffectAllowlistAdded && e.Kind != EffectAllowlistUpdated:
		return ""
	case e.Tool != "":
		return "zest config remove " + e.List.Key + " takes it back"
	}
	return "zest permissions remove allow takes it back"
}

func (e Effect) Describe(path, reason string) string {
	if e.Tool != "" {
		return e.describeTool(path, reason)
	}
	switch e.Kind {
	case EffectAllowlistAdded:
		return "added " + e.Entry.String() + " to the allowlist in " + path
	case EffectAllowlistHad:
		return e.Entry.String() + " is already in the allowlist in " + path
	case EffectAllowlistFailed:
		return "couldn't add to the allowlist: " + reason + "; running it once"
	case EffectSessionGranted:
		return "allowed " + e.Entry.String() + " for the rest of this session"
	}
	return ""
}

func (e Effect) describeTool(path, reason string) string {
	switch e.Kind {
	case EffectAllowlistAdded:
		return "added " + e.Tool + " to " + e.List.Key + " in " + path
	case EffectAllowlistUpdated:
		return "saved the new " + e.List.Digest + " of " + e.Tool + " in " + e.List.Key + " in " + path
	case EffectAllowlistHad:
		return e.Tool + " is already in " + e.List.Key + " in " + path
	case EffectAllowlistFailed:
		return "couldn't save " + e.Tool + " in " + e.List.Key + ": " + reason + "; calling it once"
	}
	return ""
}
