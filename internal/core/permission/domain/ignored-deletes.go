package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const HoldDeleteIgnored = autopilotAsks + "it deletes what git ignores, which /undo can't bring back"

var rebuiltFolders = []string{
	"node_modules", "bower_components", "dist", "build", "out", "target", "coverage", "htmlcov",
	".next", ".nuxt", ".output", ".svelte-kit", ".turbo", ".vite", ".parcel-cache", ".cache", ".angular", ".nyc_output",
	"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".venv", "venv",
	".gradle", ".terraform", ".dart_tool", "DerivedData",
}

func (s Spot) ignoredHold(paths []string) string {
	if s.Ignored == nil || len(paths) == 0 || s.Ignored(s.Root) {
		return ""
	}
	for _, written := range paths {
		if Unread(written) {
			continue
		}
		path := filepath.Clean(written)
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.Root, path)
		}
		if rebuilt(s.Root, path) {
			continue
		}
		for _, target := range matches(path) {
			if !s.Effort.Spend(deleteSteps) {
				return HoldExhausted
			}
			reached := s.deleted(target, written)
			if root, inside := s.projectOf(reached); inside && !same(root, reached) && !rebuilt(root, reached) && s.Ignored(reached) {
				return HoldOn(HoldDeleteIgnored, Tilde(written, s.Places.Home))
			}
		}
	}
	return ""
}

func matches(path string) []string {
	if !strings.ContainsAny(path, globChars) {
		return []string{path}
	}
	found, err := filepath.Glob(path)
	if err != nil || len(found) == 0 {
		return []string{path}
	}
	if strings.HasPrefix(filepath.Base(path), ".") {
		return found
	}
	return slices.DeleteFunc(found, func(f string) bool { return strings.HasPrefix(filepath.Base(f), ".") })
}

func rebuilt(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(part string) bool { return slices.Contains(rebuiltFolders, part) })
}
