package domain

import (
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const maxRuleLines = 5

type Rules struct {
	Kinds          asks.Set
	Allow          []Entry
	Deny           []Entry
	Ask            []Entry
	MCPTools       []string
	ExtensionTools []string
}

type Known struct {
	Rules Rules
	Seen  bool
	Lost  bool
}

type RuleChanges struct {
	loosened  []string
	tightened []string
}

type listedRule struct {
	name    string
	listed  string
	loosens bool
}

func (r Rules) listed() []listedRule {
	var out []listedRule
	add := func(entries []Entry, list string, loosens bool) {
		for _, e := range entries {
			out = append(out, listedRule{name: e.Typed(), listed: list, loosens: loosens})
		}
	}
	add(r.Allow, "your allow list", true)
	add(r.Deny, "your deny list", false)
	add(r.Ask, "your ask list", false)
	for _, tool := range r.MCPTools {
		out = append(out, listedRule{name: tool, listed: "the MCP tools you always allow", loosens: true})
	}
	for _, tool := range r.ExtensionTools {
		out = append(out, listedRule{name: tool, listed: "the extension tools you always allow", loosens: true})
	}
	return out
}

func (r Rules) ChangedTo(now Rules) RuleChanges {
	var out RuleChanges
	add := func(loosens bool, text string) {
		if loosens {
			out.loosened = append(out.loosened, text)
		} else {
			out.tightened = append(out.tightened, text)
		}
	}
	for _, kind := range asks.All() {
		switch asked, asksNow := r.Kinds.Has(kind), now.Kinds.Has(kind); {
		case asked && !asksNow:
			add(true, "autopilot no longer asks about "+kind.Label())
		case !asked && asksNow:
			add(false, "autopilot asks about "+kind.Label())
		}
	}
	before, after := r.listed(), now.listed()
	for _, rule := range missingFrom(before, after) {
		add(rule.loosens, "`"+shortSubject(rule.name)+"` was added to "+rule.listed)
	}
	for _, rule := range missingFrom(after, before) {
		add(!rule.loosens, "`"+shortSubject(rule.name)+"` was removed from "+rule.listed)
	}
	return out
}

func (c RuleChanges) None() bool {
	return len(c.loosened)+len(c.tightened) == 0
}

func (c RuleChanges) Lines(ending, seeAll string) []string {
	all := slices.Concat(c.loosened, c.tightened)
	named := all[:min(len(all), maxRuleLines)]
	out := make([]string, len(named), maxRuleLines+1)
	for i, text := range named {
		out[i] = text + " (" + ending + ")"
	}
	switch more := len(all) - len(named); more {
	case 0:
		return out
	case 1:
		return append(out, "and 1 more change to your permission rules; see "+seeAll)
	default:
		return append(out, fmt.Sprintf("and %d more changes to your permission rules; see %s", more, seeAll))
	}
}

func (k Known) News(now Rules, ending, seeAll string) []string {
	switch {
	case k.Seen:
		return k.Rules.ChangedTo(now).Lines(ending, seeAll)
	case k.Lost:
		return []string{"your permission rules now: " + now.counted(seeAll)}
	case len(now.listed()) == 0 && slices.Equal(now.Kinds, asks.Defaults()):
		return nil
	}
	return []string{"first session with this config file: " + now.counted(seeAll)}
}

func (r Rules) counted(seeAll string) string {
	tools := ""
	if n := len(r.MCPTools) + len(r.ExtensionTools); n > 0 {
		tools = fmt.Sprintf("; %d always allowed tools", n)
		if n == 1 {
			tools = "; 1 always allowed tool"
		}
	}
	return fmt.Sprintf("autopilot asks about %d of %d kinds; %d allow, %d ask and %d deny rules%s; see %s",
		len(r.Kinds), len(asks.All()), len(r.Allow), len(r.Ask), len(r.Deny), tools, seeAll)
}

func missingFrom(old, now []listedRule) []listedRule {
	var out []listedRule
	for _, rule := range now {
		if !slices.Contains(old, rule) && !slices.Contains(out, rule) {
			out = append(out, rule)
		}
	}
	return out
}
