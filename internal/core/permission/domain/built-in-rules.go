package domain

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

var builtInRules = append(slices.Clone(builtinAsk), askedEntry{entry: PrefixEntry(zestProgram, extensionGroup), reason: changesExtensions})

type BuiltInRule struct {
	Entry         Entry
	Kind          asks.Kind
	OnAllow       bool
	AllowedBy     []Entry
	DeniedBy      []Entry
	AllowedInPart []Entry
	DeniedInPart  []Entry
	OnAsk         []Entry
	AutopilotRuns bool
}

func (b BuiltInRule) Asks() bool {
	return !b.OnAllow && len(b.AllowedBy) == 0
}

func (r Rules) BuiltIn() []BuiltInRule {
	out := make([]BuiltInRule, 0, len(builtInRules))
	for _, asked := range builtInRules {
		b := BuiltInRule{Entry: asked.entry, Kind: asked.reason.Kind()}
		for _, e := range r.Allow {
			switch {
			case e.Equal(b.Entry):
				b.OnAllow = true
			case e.Prefix && e.Matches(b.Entry.Words):
				b.AllowedBy = append(b.AllowedBy, e)
			case e.letsRun(b.Entry):
				b.AllowedInPart = append(b.AllowedInPart, e)
			}
		}
		for _, e := range r.Deny {
			switch {
			case e.catchesAll(b.Entry):
				b.DeniedBy = append(b.DeniedBy, e)
			case b.Entry.catches(e.Words):
				b.DeniedInPart = append(b.DeniedInPart, e)
			}
		}
		askedAnyway := false
		for _, e := range r.Ask {
			all := e.catchesAll(b.Entry)
			askedAnyway = askedAnyway || all
			if all || b.Entry.catches(e.Words) {
				b.OnAsk = append(b.OnAsk, e)
			}
		}
		b.AutopilotRuns = !askedAnyway && !r.Kinds.Has(b.Kind)
		out = append(out, b)
	}
	return out
}

func (e Entry) catches(words []string) bool {
	_, caught := matchCalls([]Entry{e}, [][]string{words})
	return caught
}

func (e Entry) catchesAll(asked Entry) bool {
	return e.Prefix && e.catches(asked.Words)
}

func (e Entry) letsRun(asked Entry) bool {
	if e.covered([]Entry{asked}) != "" {
		return true
	}
	return slices.ContainsFunc(commandsIn(e.Words), func(words []string) bool {
		return asked.catches(words) && AlwaysAsksWhy([][]string{words}, Asklist{}) != ""
	})
}
