package domain

import (
	"fmt"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Unasked struct {
	Kind   permission.ActionKind
	Source permission.Source
	Count  int
}

var unaskedReasons = []struct {
	source permission.Source
	label  string
}{
	{permission.SourceAllowlist, "allowlist"},
	{permission.SourceSession, "session grant"},
	{permission.SourceAutopilot, "autopilot"},
	{permission.SourceIsolated, "--isolate"},
	{permission.SourceReview, "`/review`"},
	{permission.SourceExtensionTool, "an extension with no asking door"},
}

var unaskedKinds = []struct {
	kind      permission.ActionKind
	one, many string
}{
	{permission.ActionCommand, "command", "commands"},
	{permission.ActionEdit, "edit", "edits"},
	{permission.ActionRead, "read", "reads"},
	{permission.ActionSearch, "search", "searches"},
	{permission.ActionMCP, "MCP call", "MCP calls"},
	{permission.ActionExtension, "extension tool call", "extension tool calls"},
}

func AddUnasked(list []Unasked, kind permission.ActionKind, d permission.Decision) []Unasked {
	if !d.Allowed || !unaskedReason(d.Source) || !unaskedKind(kind) {
		return list
	}
	for i := range list {
		if list[i].Kind == kind && list[i].Source == d.Source {
			list[i].Count++
			return list
		}
	}
	return append(list, Unasked{Kind: kind, Source: d.Source, Count: 1})
}

func UnaskedLine(list []Unasked) string {
	var parts []string
	for _, k := range unaskedKinds {
		for _, r := range unaskedReasons {
			n := unaskedCount(list, k.kind, r.source)
			if n == 0 {
				continue
			}
			noun := k.many
			if n == 1 {
				noun = k.one
			}
			parts = append(parts, fmt.Sprintf("%d %s (%s)", n, noun, r.label))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "ran without asking: " + strings.Join(parts, ", ")
}

func unaskedCount(list []Unasked, kind permission.ActionKind, source permission.Source) int {
	for _, u := range list {
		if u.Kind == kind && u.Source == source {
			return u.Count
		}
	}
	return 0
}

func unaskedReason(source permission.Source) bool {
	for _, r := range unaskedReasons {
		if r.source == source {
			return true
		}
	}
	return false
}

func unaskedKind(kind permission.ActionKind) bool {
	for _, k := range unaskedKinds {
		if k.kind == kind {
			return true
		}
	}
	return false
}

func MergeUnasked(into, from []Unasked) []Unasked {
	for _, u := range from {
		found := false
		for i := range into {
			if into[i].Kind == u.Kind && into[i].Source == u.Source {
				into[i].Count += u.Count
				found = true
				break
			}
		}
		if !found {
			into = append(into, u)
		}
	}
	return into
}
