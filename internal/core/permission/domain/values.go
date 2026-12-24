package domain

import (
	"slices"
	"strings"
)

const heldPerStep = 8

type Values struct {
	held      map[string]Origin
	changed   map[string]bool
	workTrees []string
	inTrees   map[string]bool
	under     *Values
}

func (v *Values) Over() *Values {
	return &Values{held: map[string]Origin{}, changed: map[string]bool{}, under: v}
}

func (v *Values) Of(name string) Origin {
	for ; v != nil; v = v.under {
		if origin, ok := v.held[name]; ok {
			return origin
		}
	}
	return Origin{}
}

func (v *Values) Hold(name string, origin Origin) {
	v.held[name] = origin
}

func (v *Values) Change(name string) {
	if !Unread(name) {
		v.changed[name] = true
		return
	}
	for _, variable := range configVariables {
		v.changed[variable] = true
	}
}

func (v *Values) Assign(name, value string) {
	v.Change(name)
	if name == workTreeVariable && value != "" && !v.inTrees[value] {
		if v.inTrees == nil {
			v.inTrees = map[string]bool{}
		}
		v.inTrees[value] = true
		v.workTrees = append(v.workTrees, value)
	}
}

func (v *Values) WorkTrees() []string {
	var out []string
	for ; v != nil; v = v.under {
		out = append(out, v.workTrees...)
	}
	return out
}

func (v *Values) Remove(name string) {
	if name != zestHomeVariable {
		v.Change(name)
	}
}

func (v *Values) Changes(names ...string) bool {
	for ; v != nil; v = v.under {
		if slices.ContainsFunc(names, func(name string) bool { return v.changed[name] }) {
			return true
		}
	}
	return false
}

func (v *Values) Any(effort *Effort, counts func(name string) bool) Origin {
	var out Origin
	for ; v != nil && effort.Spend(1+len(v.held)/heldPerStep); v = v.under {
		for name, origin := range v.held {
			if counts(name) {
				out = out.Or(origin)
			}
		}
	}
	return out
}

func OpenFile(number string) string {
	return openFileValue + number
}

func IsOpenFile(name string) bool {
	return strings.HasPrefix(name, openFileValue)
}
