package domain

import "slices"

type Definitions struct {
	texts map[string][]string
	under *Definitions
}

func (d *Definitions) Over() *Definitions {
	return &Definitions{texts: map[string][]string{}, under: d}
}

func (d *Definitions) Of(name string) []string {
	var out []string
	for ; d != nil; d = d.under {
		out = slices.Concat(out, d.texts[name])
	}
	return out
}

func (d *Definitions) Add(name, text string) bool {
	if slices.Contains(d.Of(name), text) {
		return false
	}
	d.texts[name] = append(d.texts[name], text)
	return true
}
