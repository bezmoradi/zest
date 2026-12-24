package domain

import (
	"slices"
	"strings"
)

const (
	MaxWays       = 8
	ScriptName    = "0"
	givensPerStep = 64
)

type Given struct {
	under *Given
	name  string
	ways  [][]string
}

func (g *Given) With(name string, ways ...[]string) *Given {
	return &Given{under: g, name: name, ways: ways}
}

func (g *Given) Of(effort *Effort, name string) [][]string {
	looked := 0
	for ; g != nil && g.name != name; g = g.under {
		looked++
	}
	if !effort.Spend(1+looked/givensPerStep) || g == nil {
		return nil
	}
	return g.ways
}

func (g *Given) Either(effort *Effort, outs ...*Given) *Given {
	var names []string
	seen := map[string]bool{}
	for _, out := range outs {
		for ; out != nil && out != g && effort.Spend(1); out = out.under {
			if !seen[out.name] {
				seen[out.name] = true
				names = append(names, out.name)
			}
		}
	}
	either := g
	for _, name := range names {
		var ways [][]string
		for _, out := range outs {
			for _, way := range out.Of(effort, name) {
				if len(ways) < MaxWays && !slices.ContainsFunc(ways, func(known []string) bool { return slices.Equal(known, way) }) {
					ways = append(ways, way)
				}
			}
		}
		either = either.With(name, ways...)
	}
	return either
}

func (c Context) binds(args []string) Context {
	if len(args) > 0 {
		c.Given = c.Given.With(ScriptName, args[:1])
		args = args[1:]
	}
	c.Given = c.Given.With(PositionalValues, args)
	return c
}

func (s Survey) GivesValues() bool {
	return s.Gives || slices.ContainsFunc(s.Steps, func(step Step) bool { return slices.ContainsFunc(step.Inner, Survey.GivesValues) })
}

func (s Survey) WaysGiven() int {
	ways := s.Ways
	for _, step := range s.Steps {
		for _, inner := range step.Inner {
			ways = max(ways, inner.WaysGiven())
		}
	}
	return ways
}

func PrintfText(words []string) (string, bool) {
	if len(words) == 0 || slices.ContainsFunc(words, Unread) {
		return "", false
	}
	pieces := strings.Split(words[0], "%s")
	if len(pieces) != len(words) || strings.ContainsAny(strings.Join(pieces, ""), `%\`) {
		return "", false
	}
	var b strings.Builder
	for i, piece := range pieces {
		b.WriteString(piece)
		if i+1 < len(words) {
			b.WriteString(words[i+1])
		}
	}
	return b.String(), true
}
