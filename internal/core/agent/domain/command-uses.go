package domain

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

const (
	commandUseKept    = 30 * 24 * time.Hour
	mostUsedAtLeast   = 3
	mostUsedListedMax = 3
)

type CommandUses map[string][]time.Time

func (u CommandUses) With(name string, at time.Time) CommandUses {
	kept := u.since(at.Add(-commandUseKept))
	kept[name] = append(kept[name], at)
	return kept
}

func (u CommandUses) MostUsed(now time.Time, exists func(name string) bool) []string {
	recent := u.since(now.Add(-commandUseKept))
	maps.DeleteFunc(recent, func(name string, times []time.Time) bool { return len(times) < mostUsedAtLeast || !exists(name) })
	names := slices.SortedFunc(maps.Keys(recent), func(a, b string) int {
		return cmp.Or(
			cmp.Compare(len(recent[b]), len(recent[a])),
			slices.MaxFunc(recent[b], time.Time.Compare).Compare(slices.MaxFunc(recent[a], time.Time.Compare)),
			cmp.Compare(a, b),
		)
	})
	return names[:min(len(names), mostUsedListedMax)]
}

func (u CommandUses) since(oldest time.Time) CommandUses {
	kept := CommandUses{}
	for name, times := range u {
		for _, at := range times {
			if at.After(oldest) {
				kept[name] = append(kept[name], at)
			}
		}
	}
	return kept
}
