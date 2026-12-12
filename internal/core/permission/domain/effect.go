package domain

import "errors"

const (
	HomeRootReason      = "the session root is your home folder or holds it, so accepted edits could change files such as ~/.gitconfig and ~/.ssh/config without asking; start Zest in a project folder"
	AcceptEditsOnNotice = "accept edits: on. Edits inside the project now apply without asking, except protected paths, and can't be undone, so commit or stash first."
)

var ErrAcceptEditsAtHome = errors.New("accept edits can't be turned on here: " + HomeRootReason)

type Offer struct {
	AlwaysAllow   bool
	AllowlistPath string
	AcceptEdits   bool
}

type EffectKind int

const (
	EffectAllowlistAdded EffectKind = iota + 1
	EffectAllowlistHad
	EffectAllowlistFailed
	EffectAcceptEditsOn
	EffectAcceptEditsFailed
	EffectAllowlistUpdated
)

type Effect struct {
	Kind  EffectKind
	Entry Entry
	Tool  string
	Path  string
	Err   error
}

const mcpAllowKey = "permissions.allow_mcp_tools"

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
	case EffectAcceptEditsOn:
		return AcceptEditsOnNotice
	case EffectAcceptEditsFailed:
		return "couldn't turn on accept edits, so only this edit applies: " + reason
	}
	return ""
}

func (e Effect) describeTool(path, reason string) string {
	switch e.Kind {
	case EffectAllowlistAdded:
		return "added " + e.Tool + " to " + mcpAllowKey + " in " + path
	case EffectAllowlistUpdated:
		return "saved the new fingerprint of " + e.Tool + " in " + mcpAllowKey + " in " + path
	case EffectAllowlistHad:
		return e.Tool + " is already in " + mcpAllowKey + " in " + path
	case EffectAllowlistFailed:
		return "couldn't save " + e.Tool + " in " + mcpAllowKey + ": " + reason + "; calling it once"
	}
	return ""
}
