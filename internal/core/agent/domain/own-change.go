package domain

import (
	"maps"
	"slices"
)

func TakeOwnKeys[K comparable, V any](inUse, before, after map[K]V, same func(a, b V) bool, takeOwn func(inUse, before, after V) V) map[K]V {
	taken := make(map[K]V, len(inUse))
	maps.Copy(taken, inUse)
	for key := range before {
		if _, stays := after[key]; !stays {
			delete(taken, key)
		}
	}
	for key, now := range after {
		if was, had := before[key]; !had || !same(was, now) {
			taken[key] = takeOwn(taken[key], was, now)
		}
	}
	return taken
}

func TakeOwnNamed[E any](inUse, before, after []E, name func(E) string, takeOwn func(inUse, before, after E) E) []E {
	at := func(list []E, wanted string) int {
		return slices.IndexFunc(list, func(e E) bool { return name(e) == wanted })
	}
	taken := slices.DeleteFunc(slices.Clone(inUse), func(e E) bool {
		return at(before, name(e)) >= 0 && at(after, name(e)) < 0
	})
	for _, now := range after {
		used, was := at(taken, name(now)), at(before, name(now))
		switch {
		case used >= 0 && was >= 0:
			taken[used] = takeOwn(taken[used], before[was], now)
		case used >= 0:
			taken[used] = now
		case was < 0:
			taken = append(taken, now)
		}
	}
	return taken
}

func TakeOwnMembers[E comparable](all, inUse, before, after []E) []E {
	return slices.DeleteFunc(slices.Clone(all), func(member E) bool {
		was, is := slices.Contains(before, member), slices.Contains(after, member)
		if was != is {
			return !is
		}
		return !slices.Contains(inUse, member)
	})
}

func TakeOwnEntries[E any](inUse, before, after []E, same func(a, b E) bool) []E {
	gone, came := entriesBeyond(before, after, same), entriesBeyond(after, before, same)
	taken := slices.Clone(inUse)
	for _, entry := range gone {
		at := entryLike(taken, entry, same)
		switch {
		case at < 0:
		case len(came) > 0:
			taken[at], came = came[0], came[1:]
		default:
			taken = slices.Delete(taken, at, at+1)
		}
	}
	for _, entry := range came {
		if entryLike(entriesBeyond(after, taken, same), entry, same) >= 0 {
			taken = append(taken, entry)
		}
	}
	return taken
}

func entriesBeyond[E any](all, others []E, same func(a, b E) bool) []E {
	left := slices.Clone(all)
	for _, entry := range others {
		if at := entryLike(left, entry, same); at >= 0 {
			left = slices.Delete(left, at, at+1)
		}
	}
	return left
}

func entryLike[E any](list []E, entry E, same func(a, b E) bool) int {
	return slices.IndexFunc(list, func(e E) bool { return same(e, entry) })
}

type OwnChangeStep int

const (
	OwnChangeSettled OwnChangeStep = iota
	OwnChangeWaitsForRun
	OwnChangeApplies
	OwnChangeStartsSession
	OwnChangeAsksForSession
)

type OwnChanges struct {
	OpenSession bool
	NewSession  bool
	Running     bool
	HasPrompt   bool
}

func (c OwnChanges) ComeBeforeNextMessage() bool {
	return c.OpenSession
}

func (c OwnChanges) Step() OwnChangeStep {
	switch {
	case !c.OpenSession && !c.NewSession:
		return OwnChangeSettled
	case c.Running:
		return OwnChangeWaitsForRun
	case c.NewSession && !c.HasPrompt:
		return OwnChangeStartsSession
	case c.OpenSession:
		return OwnChangeApplies
	}
	return OwnChangeAsksForSession
}
