package domain

import (
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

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

func (s Survey) GivenWriteHold(home string) string {
	names := map[string]bool{}
	for survey := range s.all() {
		maps.Copy(names, survey.GivenNames)
	}
	given := func(path string) bool { return namedByGiven(path, home, names) }
	entered := s.entersGiven(given)
	for survey := range s.all() {
		for path, place := range survey.written() {
			if given(path) || entered && place.AfterCd && !filepath.IsAbs(Written(path)) {
				return HoldOn(HoldWriteTooLong, path)
			}
		}
	}
	return ""
}

func (s Survey) entersGiven(given func(path string) bool) bool {
	return s.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool {
			return slices.Contains(folderChangers, ProgramKey(call.Words[0])) && slices.ContainsFunc(call.Words[1:], given)
		})
	})
}

func (s Survey) written() iter.Seq2[string, Place] {
	return func(yield func(string, Place) bool) {
		for _, write := range s.Writes {
			if !yield(write.Path, write.Place) {
				return
			}
		}
		for _, step := range s.Steps {
			for _, call := range step.Commands {
				for path := range changedTargets(ProgramKey(call.Words[0]), call.Words[1:]) {
					if !yield(path, call.Place) {
						return
					}
				}
			}
		}
	}
}

func namedByGiven(path, home string, names map[string]bool) bool {
	if runsProcess(path) || !slices.ContainsFunc(NamedVariables(path), func(name string) bool {
		if strings.Contains(positionalNames, name) {
			name = PositionalValues
		}
		return names[name]
	}) {
		return false
	}
	folder, name := filepath.Split(readableStart(path, home))
	if name != "" && name[0] != '.' {
		return false
	}
	return !filepath.IsAbs(folder) && strings.Trim(folder, "./") == "" || filepath.IsAbs(folder) && home != "" && within(home, folder)
}
