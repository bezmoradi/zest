package domain

import (
	"iter"
	"path/filepath"
	"slices"
	"strings"
)

type writer struct {
	Place

	links bool
}

type GivenNames map[string]bool

func (g GivenNames) Of(word string) (climbs, given bool) {
	for _, name := range NamedVariables(word) {
		if strings.Contains(positionalNames, name) {
			name = PositionalValues
		}
		climbing, found := g[name]
		climbs, given = climbs || climbing, given || found
	}
	return climbs, given
}

func Climbs(path string) bool {
	return slices.Contains(strings.Split(inputQuotes.Replace(Written(path)), "/"), "..")
}

var folderChangers = []string{"cd", "pushd"}

func (s Survey) all() iter.Seq[Survey] {
	return func(yield func(Survey) bool) {
		s.each(yield)
	}
}

func (s Survey) each(yield func(Survey) bool) bool {
	if !yield(s) {
		return false
	}
	for _, step := range s.Steps {
		for _, inner := range step.Inner {
			if !inner.each(yield) {
				return false
			}
		}
	}
	return true
}

func (s Survey) GivenWriteHold(home string) Hold {
	names := GivenNames{}
	for survey := range s.all() {
		for name, climbs := range survey.GivenNames {
			names[name] = names[name] || climbs
		}
	}
	given := func(path string) bool { return namedByGiven(path, home, names) }
	entered, inside := s.entersGiven(given), ""
	for survey := range s.all() {
		for path, place := range survey.written() {
			if given(path) {
				return HoldOn(HoldWriteTooLong, path)
			}
			if entered && place.AfterCd && path != "" && !filepath.IsAbs(Written(path)) {
				inside = path
			}
		}
	}
	if inside != "" {
		return HoldOn(HoldWriteTooLong, inside)
	}
	return s.givenLinkHold(given)
}

func (s Survey) givenLinkHold(given func(path string) bool) Hold {
	leads := map[string]string{}
	for survey := range s.all() {
		for link, target := range survey.linksMade() {
			if given(target) {
				leads[link] = target
			}
		}
	}
	if len(leads) == 0 {
		return Hold{}
	}
	for survey := range s.all() {
		for path, place := range survey.written() {
			if place.links {
				continue
			}
			for at := filepath.Clean(Written(path)); ; at = filepath.Dir(at) {
				if target, linked := leads[at]; linked {
					return HoldOn(HoldWriteTooLong, target)
				}
				if at == filepath.Dir(at) {
					break
				}
			}
		}
	}
	return Hold{}
}

func (s Survey) linksMade() iter.Seq2[string, string] {
	return func(yield func(link, target string) bool) {
		for _, step := range s.Steps {
			for _, call := range step.Commands {
				name := ProgramKey(call.Words[0])
				given, _, _ := linkArguments(name, call.Words[1:])
				folder, sources := linkedPlaces(name, given)
				for _, source := range sources {
					if folder != "" && !yield(filepath.Clean(Written(folder)), source) {
						return
					}
				}
			}
		}
	}
}

func (s Survey) entersGiven(given func(path string) bool) bool {
	return s.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool {
			return slices.Contains(folderChangers, ProgramKey(call.Words[0])) && slices.ContainsFunc(call.Words[1:], given)
		})
	})
}

func (s Survey) written() iter.Seq2[string, writer] {
	return func(yield func(string, writer) bool) {
		for _, write := range s.Writes {
			if !yield(write.Path, writer{Place: write.Place}) {
				return
			}
		}
		for _, step := range s.Steps {
			for _, call := range step.Commands {
				name, args := ProgramKey(call.Words[0]), call.Words[1:]
				_, _, links := linkArguments(name, args)
				by := writer{Place: call.Place, links: links}
				for path := range changedTargets(name, args) {
					if !yield(path, by) {
						return
					}
				}
				for _, checkout := range checkedOutBy(call) {
					if !yield(checkout.Path, by) {
						return
					}
				}
			}
		}
	}
}

func namedByGiven(path, home string, names GivenNames) bool {
	climbs, given := names.Of(path)
	if !given || runsProcess(path) {
		return false
	}
	if climbs {
		return true
	}
	folder, name := filepath.Split(readableStart(path, home))
	if name != "" && name[0] != '.' {
		return false
	}
	return !filepath.IsAbs(folder) && strings.Trim(folder, "./") == "" || filepath.IsAbs(folder) && home != "" && within(home, folder)
}
