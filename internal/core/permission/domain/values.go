package domain

import (
	"slices"
	"strings"
)

const heldPerStep = 8

type assignment struct{ name, value string }

type Values struct {
	held      map[string]Origin
	changed   map[string]bool
	workTrees []string
	assigned  []assignment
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
	v.ChangeUnnamed()
	for _, variable := range configVariables {
		v.changed[variable] = true
	}
}

func (v *Values) ChangeUnnamed() {
	v.changed[unreadMark] = true
}

func (v *Values) Assign(name, value string) {
	v.Change(name)
	if value != "" && name == strings.ToUpper(name) {
		v.assigned = append(v.assigned, assignment{name, value})
	}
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

func (v *Values) Assigned(names ...string) []string {
	var out []string
	for ; v != nil; v = v.under {
		for _, a := range v.assigned {
			if len(names) == 0 || slices.Contains(names, a.name) {
				out = append(out, a.value)
			}
		}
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

func (v *Values) ChangesAny(counts func(name string) bool) bool {
	for ; v != nil; v = v.under {
		for name := range v.changed {
			if counts(name) {
				return true
			}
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
