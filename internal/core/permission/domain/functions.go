package domain

import "slices"

type Functions struct {
	name     string
	body     string
	replaces bool
	under    *Functions
}

func (f *Functions) Define(name, body string) *Functions {
	return &Functions{name: name, body: body, replaces: true, under: f}
}

func (f *Functions) OrDefine(name, body string) *Functions {
	if slices.Contains(f.Bodies(name), body) {
		return f
	}
	return &Functions{name: name, body: body, under: f}
}

func (f *Functions) Bodies(name string) []string {
	bodies, _ := f.Find(name)
	return bodies
}

func (f *Functions) Find(name string) (bodies []string, always bool) {
	for ; f != nil; f = f.under {
		if f.name != name {
			continue
		}
		bodies = append(bodies, f.body)
		if f.replaces {
			return bodies, true
		}
	}
	return bodies, false
}
