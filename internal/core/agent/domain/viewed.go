package domain

import (
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type ViewedState string

const (
	ViewedEnded   ViewedState = "ended"
	ViewedFailed  ViewedState = "failed"
	ViewedStopped ViewedState = "stopped"
)

type viewed struct {
	kind   permission.ActionKind
	source string
	input  func(permission.Action) string
}

func viewable() []viewed {
	return []viewed{
		{permission.ActionCommand, SourceCommand, func(a permission.Action) string { return a.Command }},
		{permission.ActionRead, SourceRead, func(a permission.Action) string { return a.Read.Shown }},
		{permission.ActionSearch, SourceSearch, func(a permission.Action) string { return a.Search.Describe(a.Read.Shown) }},
		{permission.ActionMCP, SourceMCP, func(a permission.Action) string { return a.MCP.Arguments }},
		{permission.ActionExtension, "", func(a permission.Action) string { return a.Extension.Input }},
	}
}

func ViewedSource(source string) bool {
	return source != "" && slices.ContainsFunc(viewable(), func(v viewed) bool { return v.source == source })
}

func ViewedInput(a permission.Action) (string, bool) {
	all := viewable()
	at := slices.IndexFunc(all, func(v viewed) bool { return v.kind == a.Kind })
	if at < 0 || a.Background {
		return "", false
	}
	return all[at].input(a), true
}

func (o Outcome) ViewedState() (ViewedState, bool) {
	switch o.Status {
	case StatusTimedOut, StatusCancelled:
		return ViewedStopped, true
	case StatusFailed:
		return ViewedFailed, !o.NeverStarted
	case StatusCompleted:
		if o.IsError || o.Signal != "" || o.HasExitCode && o.ExitCode != 0 {
			return ViewedFailed, true
		}
		return ViewedEnded, true
	}
	return "", false
}
