package domain

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const rulesMayCover = "one of your ask or deny rules may cover it"

func (s Survey) TooNested() bool {
	for one := range s.all() {
		if one.TooDeep {
			return true
		}
	}
	return false
}

func (s Survey) CoveringRuleHold(rules []Entry, spot Spot, command string) Hold {
	if len(rules) == 0 {
		return Hold{}
	}
	covered := Hold{kindless: rulesMayCover, subject: shortSubject(command)}
	if s.unreadAnywhere() || spot.ranOut() {
		return covered
	}
	spot.Kinds = asks.All()
	if s.Any(func(step Step) bool { return spot.hidesScript(step) }) {
		return covered
	}
	found := Hold{}
	s.Any(func(step Step) bool {
		at := slices.IndexFunc(step.Commands, func(call Call) bool {
			_, covers := matchCalls(rules, [][]string{call.Words})
			return covers || slices.ContainsFunc(rules, func(rule Entry) bool { return rule.mayCover(call) })
		})
		if at >= 0 {
			found = Hold{kindless: rulesMayCover, subject: shortSubject(step.Commands[at].shown(step.Commands[at].Words))}
		}
		return found.Asks()
	})
	return found
}

func (s Spot) hidesScript(step Step) bool {
	s.scripts = step.surveys()
	return slices.ContainsFunc(step.Scripts, func(script Script) bool { return script.Unread }) || slices.ContainsFunc(step.Commands, func(call Call) bool {
		name := ProgramKey(call.Words[0])
		return slices.Contains(slices.Concat(shells, sourcers), name) && s.commandHold(name, call).Asks()
	})
}
