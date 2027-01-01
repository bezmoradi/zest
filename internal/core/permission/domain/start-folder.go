package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

func (s Spot) fromStart(paths []string, call Call) []string {
	if !s.startsIn(call) {
		return paths
	}
	out := slices.Clone(paths)
	for i, path := range out {
		if !filepath.IsAbs(path) && !unclear(path) && !climbs(path) {
			out[i] = strings.TrimSuffix(s.Whole.Start, "/") + "/" + path
		}
	}
	return out
}

func (s Spot) startsIn(call Call) bool {
	start := s.Whole.Start
	if start == "" || s.IsFolder == nil || !s.IsFolder(start) || !slices.Equal(call.Folders, []string{start}) {
		return false
	}
	if _, inside := s.projectOf(s.realPlace(start, true)); !inside {
		return false
	}
	elsewhere := call.Found || call.Depth > 0 && !s.Whole.ExitTrap || call.Args.Kind != InputNone || len(call.Wrapper) > 0 || call.Astray || call.Lost || call.Guessed
	return !elsewhere && !s.Whole.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(command Call) bool { return slices.Contains(sourcers, ProgramKey(command.Words[0])) })
	})
}
