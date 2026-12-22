package domain

import "strings"

const heldPerStep = 8

type Values struct {
	held  map[string]Origin
	under *Values
}

func (v *Values) Over() *Values {
	return &Values{held: map[string]Origin{}, under: v}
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
