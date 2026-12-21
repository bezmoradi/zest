package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	OriginalAsks     = "it names a filtered call's saved original, which Zest keeps for you, not for the model"
	HoldReadOriginal = autopilotAsks + OriginalAsks
)

func (s Spot) NamesOriginal(commands [][]string, call Call) bool {
	if len(s.Places.Originals) == 0 {
		return false
	}
	for _, words := range commands {
		for _, word := range words {
			if s.wordNamesOriginal(word, call.AfterCd) {
				return true
			}
		}
	}
	return false
}

func (s Spot) wordNamesOriginal(word string, afterCd bool) bool {
	parts := []string{word}
	if _, value, ok := strings.Cut(word, "="); ok {
		parts = append(parts, value)
	}
	for _, part := range parts {
		if part == "" || Unread(part) {
			continue
		}
		if slices.ContainsFunc(s.originalCandidates(part, afterCd), s.reachesOriginal) {
			return true
		}
	}
	return false
}

func (s Spot) originalCandidates(word string, afterCd bool) []string {
	var candidates []string
	switch {
	case word == "~" || strings.HasPrefix(word, "~/"):
		candidates = []string{filepath.Join(s.Places.Home, word[1:])}
	case filepath.IsAbs(word):
		candidates = []string{filepath.Clean(word)}
	default:
		candidates = []string{filepath.Join(s.Root, word)}
		if afterCd {
			for _, folder := range s.Folders {
				candidates = append(candidates, filepath.Join(folder, word))
			}
		}
	}
	if s.RealPath != nil {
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
	if !filepath.IsAbs(pattern) || !strings.ContainsAny(pattern, globChars) {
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
