package domain

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	OriginalAsks = "it names a filtered call's saved original, which Zest keeps for you, not for the model"
)

var (
	HoldReadOriginal = asks.ProtectedFiles.Reason(OriginalAsks)
)

func (s Spot) NamesOriginal(commands []Call) bool {
	if len(s.Places.Originals) == 0 {
		return false
	}
	for _, command := range commands {
		place := command.Key()
		for _, word := range command.Words {
			known := placedWord{word: word, place: place}
			if s.unnamed[known] && s.Effort.Spend(1) {
				continue
			}
			if !s.Effort.Spend(pathSteps * (1 + len(command.Folders))) {
				return false
			}
			if s.wordNamesOriginal(word, command.Place) {
				return true
			}
			s.unnamed[known] = true
		}
	}
	return false
}

func (s Spot) wordNamesOriginal(word string, place Place) bool {
	parts := []string{word}
	if _, value, ok := strings.Cut(word, "="); ok {
		parts = append(parts, value)
	}
	for _, part := range parts {
		if part == "" || Unread(part) {
			continue
		}
		if slices.ContainsFunc(s.originalCandidates(part, place), s.reachesOriginal) {
			return true
		}
	}
	return false
}

func (s Spot) originalCandidates(word string, place Place) []string {
	var candidates []string
	switch {
	case word == "~" || strings.HasPrefix(word, "~/"):
		candidates = []string{filepath.Join(s.Places.Home, word[1:])}
	default:
		candidates = s.paths(place, word)
	}
	if s.onDisk != nil {
		for _, path := range candidates {
			if real, ok := s.RealPath(path); ok && real != path {
				candidates = append(candidates, real)
			}
		}
	}
	return candidates
}

func (s Spot) reachesOriginal(path string) bool {
	for _, dir := range s.Places.Originals {
		if slices.ContainsFunc(s.spellings(dir), func(d string) bool { return within(path, d) || globReaches(path, d) }) {
			return true
		}
	}
	return false
}

func globReaches(pattern, dir string) bool {
	if !filepath.IsAbs(pattern) || !strings.ContainsAny(pattern, GlobChars) {
		return false
	}
	patternParts := strings.Split(filepath.ToSlash(filepath.Clean(pattern)), "/")
	dirParts := strings.Split(filepath.ToSlash(filepath.Clean(dir)), "/")
	if len(patternParts) < len(dirParts) {
		return false
	}
	for i, part := range dirParts {
		if matched, err := filepath.Match(FoldName(patternParts[i]), FoldName(part)); err != nil || !matched {
			return false
		}
	}
	return true
}
