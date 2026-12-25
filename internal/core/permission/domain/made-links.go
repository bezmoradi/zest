package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	linkProgram  = "ln"
	linkOnly     = "link"
	copyProgram  = "cp"
	maxMadeSteps = 40
	linksPerStep = 8
)

type madeLink struct {
	at     string
	target string
	hard   bool
}

type madePlaces struct {
	links   []madeLink
	folders map[string]bool
	gone    map[string]bool
}

type linking struct {
	places    []string
	sources   []string
	hard      bool
	inside    bool
	replaces  bool
	keepsLink bool
}

func (m *madePlaces) leads(path string, hard bool) (string, bool) {
	for _, link := range slices.Backward(m.links) {
		if link.hard != hard {
			continue
		}
		if path == link.at {
			return link.target, true
		}
		if below, ok := strings.CutPrefix(path, link.at+string(filepath.Separator)); ok {
			return filepath.Join(link.target, below), true
		}
	}
	return "", false
}

func (s Spot) RealPath(path string) (string, bool) {
	if len(s.made.links) == 0 {
		return s.onDisk(path)
	}
	followed := false
	for range maxMadeSteps {
		if !s.Effort.Spend(1 + len(s.made.links)/linksPerStep) {
			return path, followed
		}
		if next, leads := s.made.leads(path, false); leads {
			path, followed = next, true
			continue
		}
		real, ok := s.onDisk(path)
		if !ok || real == path {
			return path, ok || followed
		}
		path = real
	}
	return path, followed
}

func (s Spot) hardLinked(path string) (string, bool) {
	if !s.Effort.Spend(1 + len(s.made.links)/linksPerStep) {
		return "", false
	}
	target, leads := s.made.leads(path, true)
	return target, leads && s.Exists != nil && s.Exists(target)
}

func (s Spot) LinksMade() int {
	return len(s.made.links)
}

func (s Spot) WithFirstLinks(count int) Spot {
	s.made = &madePlaces{links: s.made.links[:count]}
	return s
}

func (s Spot) Notes(step Step) {
	for _, command := range step.Commands {
		if !s.Effort.Spend(len(command.Words)) {
			return
		}
		name, args := ProgramKey(command.Words[0]), command.Words[1:]
		switch {
		case name == "mkdir":
			for _, path := range s.placed(operands(args), command) {
				s.notesFolder(path)
			}
		case deletesOnly(name, args):
			s.notesGone(operands(args), command)
		case name == "mv":
			_, sources := moveOptions.joinedArguments(args).destination()
			s.notesGone(sources, command)
		default:
			if l, links := s.linking(name, args, command); links {
				s.made.links = append(s.made.links, s.linksOf(l, command)...)
			}
		}
	}
}

func (s Spot) placed(words []string, call Call) []string {
	var out []string
	for _, word := range words {
		if !Unread(word) && s.Effort.Spend(call.steps(word)) {
			out = append(out, call.paths(s.Root, word)...)
		}
	}
	return out
}

func (p Place) steps(path string) int {
	return (pathSteps + len(path)/pathBytesPerStep) * (1 + len(p.Folders))
}

func (s Spot) notesFolder(path string) {
	for !s.made.folders[path] && path != filepath.Dir(path) && !same(path, s.Root) {
		s.made.folders[path] = true
		path = filepath.Dir(path)
	}
}

func (s Spot) notesGone(words []string, call Call) {
	for _, path := range s.placed(words, call) {
		s.made.gone[path] = true
		delete(s.made.folders, path)
	}
}

func (s Spot) linking(name string, args []string, call Call) (linking, bool) {
	var given arguments
	var out linking
	switch {
	case name == linkProgram:
		given = moveOptions.joinedArguments(args)
		out.hard = !hasFlag(args, 's', "--symbolic")
	case name == linkOnly && len(operands(args)) == 2:
		given, out.hard = arguments{operands: operands(args)}, true
	case name == copyProgram && hasFlag(args, 'l', "--link"):
		given, out.hard = copyOptions.joinedArguments(args), true
	case name == copyProgram && hasFlag(args, 's', "--symbolic-link"):
		given = copyOptions.joinedArguments(args)
	default:
		return linking{}, false
	}
	folder, sources := given.destination()
	if folder == "" && name == linkProgram {
		folder, sources = currentFolder, given.operands
	}
	if folder == "" || Unread(folder) {
		return linking{}, false
	}
	out.places = s.placed([]string{folder}, call)
	out.sources = slices.DeleteFunc(slices.Clone(sources), func(source string) bool {
		return Unread(source) || strings.ContainsAny(source, GlobChars) || strings.Contains(source, foundPath)
	})
	out.inside = given.has(optTarget) || len(sources) > 1 || entersFolder(folder) || folder == currentFolder
	out.replaces = hasFlag(args, 'f', "--force")
	out.keepsLink = name == linkOnly || hasFlag(args, 'n', "--no-dereference") || name == linkProgram && hasFlag(args, 'h', "") || hasFlag(args, 'T', "--no-target-directory")
	return out, true
}

func hasFlag(args []string, letter byte, long string) bool {
	return slices.ContainsFunc(args, func(arg string) bool {
		return shortFlag(arg, letter, "St") || long != "" && shortened(arg, long)
	})
}

func (s Spot) linksOf(l linking, call Call) []madeLink {
	var out []madeLink
	for _, place := range l.places {
		inside := l.inside || s.isFolderNow(place, l.keepsLink)
		for _, source := range l.sources {
			at := place
			if inside {
				at = filepath.Join(place, filepath.Base(source))
			}
			if !l.replaces && s.existsNow(at) {
				continue
			}
			for _, target := range s.targetsOfLink(source, at, l.hard, call) {
				out = append(out, madeLink{at: at, target: target, hard: l.hard})
				if real := s.deleted(at, at); real != at {
					out = append(out, madeLink{at: real, target: target, hard: l.hard})
				}
			}
		}
	}
	return out
}

func (s Spot) targetsOfLink(source, at string, hard bool, call Call) []string {
	switch {
	case hard:
		return call.paths(s.Root, source)
	case filepath.IsAbs(source):
		return []string{filepath.Clean(source)}
	}
	return []string{filepath.Join(filepath.Dir(s.deleted(at, at)), source)}
}

func (s Spot) isFolderNow(path string, keepsLink bool) bool {
	if s.made.folders[path] {
		return true
	}
	if _, linked := s.made.leads(path, false); s.made.gone[path] && !linked || s.IsFolder == nil {
		return false
	}
	if keepsLink {
		return s.IsFolder(path)
	}
	real, ok := s.RealPath(path)
	return ok && s.IsFolder(real)
}

func (s Spot) existsNow(path string) bool {
	if slices.ContainsFunc(s.made.links, func(link madeLink) bool { return link.at == path }) {
		return true
	}
	return !s.made.gone[path] && s.Exists != nil && s.Exists(path)
}

func (s Spot) replacingLinks(name string, args []string, call Call) Spot {
	l, links := s.linking(name, args, call)
	if !links || len(s.made.links) == 0 {
		return s
	}
	var targets []string
	for _, source := range l.sources {
		targets = append(targets, call.paths(s.Root, source)...)
	}
	kept := slices.DeleteFunc(slices.Clone(s.made.links), func(link madeLink) bool {
		return slices.Contains(l.places, link.at) && (l.keepsLink || slices.Contains(targets, link.target) || s.IsFolder == nil || !s.IsFolder(link.target))
	})
	s.made = &madePlaces{links: kept, folders: s.made.folders, gone: s.made.gone}
	return s
}
