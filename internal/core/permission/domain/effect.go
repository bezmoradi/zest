package domain

import (
	"errors"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const AutopilotOnNotice = "autopilot is on"

const HomeRootReason = "this folder is your home folder or holds it, so every file in it counts as inside the project and Zest couldn't ask before deleting one; start Zest in a project folder, or run `zest permissions off delete-outside` to allow it"

var ErrAutopilotAtHome = errors.New("autopilot can't be turned on here: " + HomeRootReason)

type Offer struct {
	AlwaysAllow   bool
	AllowlistPath string
	Entries       []Entry
	AllowSession  bool
	StopAsking    asks.Kind
}

type EffectKind int

const (
	EffectAllowlistAdded EffectKind = iota + 1
	EffectAllowlistHad
	EffectAllowlistFailed
	EffectAllowlistUpdated
	EffectSessionGranted
	EffectAskingStopped
	EffectAskingGoesOn
)

type Effect struct {
	Kind    EffectKind
	Entry   Entry
	Tool    string
	Asking  asks.Kind
	List    ToolList
	Path    string
	Err     error
	Warning string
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

func (e Effect) Saved() bool {
	return e.Kind == EffectAllowlistAdded || e.Kind == EffectAllowlistUpdated || e.Kind == EffectAskingStopped
}

func (e Effect) TakenBackWith() string {
	switch {
	case !e.Saved():
		return ""
	case e.Kind == EffectAskingStopped:
		return "`zest permissions on " + e.Asking.Name() + "` takes it back"
	case e.Tool != "":
		return "`zest config remove " + e.List.Key + "` takes it back"
	}
	return "`zest permissions remove allow` takes it back"
}

func (e Effect) Describe(path, reason string) string {
	if e.Tool != "" {
		return e.describeTool(path, reason)
	}
	switch e.Kind {
	case EffectAllowlistAdded:
		return "added " + e.Entry.Typed() + " to the allowlist in " + path
	case EffectAllowlistHad:
		return e.Entry.Typed() + " is already in the allowlist in " + path
	case EffectAllowlistFailed:
		return "couldn't add to the allowlist: " + reason + "; running it once"
	case EffectSessionGranted:
		return "allowed " + e.Entry.Typed() + " for the rest of this session"
	case EffectAskingStopped:
		return "autopilot no longer asks about " + e.Asking.Label() + ", in " + path
	case EffectAskingGoesOn:
		return "couldn't stop autopilot asking about " + e.Asking.Label() + ": " + reason + "; allowing it once"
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
