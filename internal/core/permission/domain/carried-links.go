package domain

import (
	"cmp"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const stripsFolders = "--strip-components"

type carriedFolder struct {
	from   string
	enters bool
	shared bool
	hard   bool
}

type carriedPlaces struct {
	into     map[string][]carriedFolder
	known    map[carriedPair]bool
	above    map[string]bool
	names    map[string]map[string]bool
	undone   map[carriedPair]bool
	packed   []packedMember
	unpacked []unpackedFolder
	count    int
}

type carriedPair struct {
	at     string
	folder carriedFolder
}

type packedMember struct {
	folder string
	name   string
}

type unpackedFolder struct {
	at     string
	strips int
}

type sourcePath struct {
	path    string
	written string
	used    []carriedFolder
}

func (p carriedPlaces) same(other carriedPlaces) bool {
	return p.count == other.count && len(p.packed) == len(other.packed) && len(p.unpacked) == len(other.unpacked)
}

func (s Spot) carries(at string, folder carriedFolder) {
	carried, folded := &s.made.carried, FoldName(at)
	pair := carriedPair{at: folded, folder: folder}
	if same(at, folder.from) || carried.known[pair] || !s.Effort.Spend(1) {
		return
	}
	if carried.into == nil {
		carried.into, carried.known, carried.above, carried.names = map[string][]carriedFolder{}, map[carriedPair]bool{}, map[string]bool{}, map[string]map[string]bool{}
	}
	carried.into[folded], carried.known[pair] = append(carried.into[folded], folder), true
	for above := folded; !carried.above[above]; above = filepath.Dir(above) {
		carried.above[above] = true
	}
	carried.count++
	clear(carried.names)
}

func (s Spot) notesCarried(name string, args []string, call Call) {
	s.notesArchived(name, args, call)
	folder, sources, carried := carriedBy(name, args)
	if folder == "" || len(sources) == 0 {
		return
	}
	given := writerReadings[name][0].joinedArguments(args)
	inside := landsInside(folder, sources, given)
	keeps := given.keepsPaths() || name == copyProgram && slices.ContainsFunc(args, func(arg string) bool { return shortened(arg, "--parents") })
	before := s.beforeLinking(name, args, call)
	for _, written := range s.placed([]string{folder}, call) {
		places, _ := before.reaches(written, true)
		for _, source := range sources {
			if Unread(source) || name == syncProgram && onOtherMachine(source) {
				continue
			}
			carried.enters = entersFolder(source) || namesContents(source)
			for _, from := range s.placed([]string{source}, call) {
				for _, at := range places {
					s.carriesInto(at, from, source, carried, inside, keeps, call.Globs)
				}
			}
		}
	}
}

func (s Spot) beforeCarrying(call Call) Spot {
	if s.made.carried.count == 0 {
		return s
	}
	own := s
	own.made = &madePlaces{links: s.made.links, carried: carriedPlaces{packed: s.made.carried.packed}}
	own.notesCarried(ProgramKey(call.Words[0]), call.Words[1:], call)
	own.pairsArchives()
	if own.made.carried.count == 0 {
		return s
	}
	made := *s.made
	made.carried.undone = own.made.carried.known
	s.made = &made
	return s
}

func carriedBy(name string, args []string) (folder string, sources []string, carried carriedFolder) {
	if slices.Contains(mirrorPrograms, name) {
		into, sources, mirrors := mirrored(name, writerReadings[name][0].joinedArguments(args))
		if mirrors && len(sources) == 0 {
			sources = []string{currentFolder}
		}
		if name == dittoProgram {
			sources = slices.Clone(sources)
			for i, source := range sources {
				if !Unread(source) {
					sources[i] = filepath.Join(source, currentFolder) + "/"
				}
			}
		}
		return into, sources, carriedFolder{}
	}
	if given, hard, links := linkArguments(name, args); links && name == copyProgram {
		folder, sources = given.destination()
		return folder, sources, carriedFolder{shared: true, hard: hard}
	}
	if given, moves := movedArguments(name, args); moves {
		folder, sources = given.destination()
		return folder, sources, carriedFolder{hard: name == moveProgram || name == syncProgram && hasFlag(args, 'H', "--hard-links")}
	}
	return "", nil, carriedFolder{}
}

func (s Spot) carriesInto(at, from, written string, carried carriedFolder, inside, keeps bool, globs GlobSettings) {
	if inside && strings.ContainsAny(filepath.Base(from), GlobChars) && !strings.ContainsAny(filepath.Dir(from), GlobChars) {
		carried.from, carried.enters = filepath.Dir(from), true
		s.carries(at, carried)
		return
	}
	found, _ := s.matchesMade(from, globs)
	for _, source := range found {
		carried.from = source
		if carried.enters || !inside {
			s.carries(at, carried)
		}
		if !namesContents(written) || entersFolder(written) {
			s.carries(filepath.Join(at, filepath.Base(source)), carried)
		}
	}
	if keeps {
		carried.from = from
		s.carries(filepath.Join(at, written), carried)
	}
}

func archivedMembers(name string, args []string) (members []packedMember, folder string) {
	switch {
	case slices.Contains(tarPrograms, name):
		given := tarOptions.joinedArguments(tarOptions.withDashes(args))
		if given.has(optPacks) {
			members = given.packedMembers()
			if given.has(optNamesFile) {
				members = append(members, packedMember{folder: given.last(optFolder), name: currentFolder})
			}
			return members, ""
		}
		return nil, unpackedInto(given)
	case name == zipProgram && hasFlag(args, 'y', "--symlinks"):
		given := zipOptions.joinedArguments(zipSpelledOut(args))
		for _, file := range given.operands[min(1, len(given.operands)):] {
			members = append(members, packedMember{name: file})
		}
		return members, ""
	case name == unzipProgram:
		given := unzipWrites.joinedArguments(args)
		return nil, cmp.Or(given.last(optFolder), currentFolder)
	case name == cpioProgram, name == paxProgram:
		given := writerReadings[name][0].joinedArguments(args)
		if given.has(optPacks) && !given.has(optMakes) {
			return []packedMember{{name: currentFolder}}, ""
		}
		if !given.has(optPacks) && !given.has(optPasses) {
			return nil, unpackedInto(given)
		}
	}
	return nil, ""
}

func unpackedInto(given arguments) string {
	if !given.has(optMakes) {
		return ""
	}
	folder := currentFolder
	for _, next := range given.values(optFolder) {
		folder = entered(folder, next)
	}
	return folder
}

func (s Spot) notesArchived(name string, args []string, call Call) {
	carried := &s.made.carried
	members, folder := archivedMembers(name, args)
	for _, member := range members {
		for _, at := range s.placed([]string{cmp.Or(member.folder, currentFolder)}, call) {
			member.folder = at
			if !Unread(member.name) && !slices.Contains(carried.packed, member) && s.Effort.Spend(1+len(carried.packed)/linksPerStep) {
				carried.packed = append(carried.packed, member)
			}
		}
	}
	if folder != "" {
		for _, at := range s.placed([]string{folder}, call) {
			if into := (unpackedFolder{at: at, strips: strippedFolders(args)}); !slices.Contains(carried.unpacked, into) {
				carried.unpacked = append(carried.unpacked, into)
			}
		}
	}
}

func (s Spot) pairsArchives() {
	carried := s.made.carried
	for _, into := range carried.unpacked {
		places, _ := s.reaches(into.at, true)
		for _, member := range carried.packed {
			for _, at := range places {
				if from, known := member.startsAt(into.strips); known {
					s.carries(at, carriedFolder{from: from, enters: true})
				}
			}
		}
	}
}

func strippedFolders(args []string) int {
	for i, arg := range args {
		if !shortened(arg, stripsFolders) {
			continue
		}
		_, count, joined := strings.Cut(arg, "=")
		if !joined {
			count = wordAt(args, i+1)
		}
		if strips, err := strconv.Atoi(count); err == nil && strips > 0 {
			return strips
		}
	}
	return 0
}

func (m packedMember) startsAt(strips int) (string, bool) {
	from, name := m.folder, filepath.ToSlash(m.name)
	if inner, rooted := strings.CutPrefix(name, "/"); rooted {
		from, name = "/", inner
	}
	for {
		inner, climbs := strings.CutPrefix(name, "../")
		if !climbs {
			break
		}
		from, name = filepath.Dir(from), inner
	}
	parts := strings.Split(strings.TrimRight(name, "/"), "/")
	if strips > len(parts) {
		return "", false
	}
	return filepath.Join(from, filepath.Join(parts[:strips]...)), true
}

func (f carriedFolder) linksBelow() string {
	if f.enters {
		return f.from
	}
	return filepath.Dir(f.from)
}

func (s Spot) sourcesOf(from sourcePath) []sourcePath {
	var out []sourcePath
	parts := strings.Split(from.path, string(filepath.Separator))
	for i := len(parts); i > 1; i-- {
		at := strings.Join(parts[:i], string(filepath.Separator))
		for _, carried := range s.arrivedAt(at, wordAt(parts, i)) {
			if s.made.carried.undone[carriedPair{at: FoldName(at), folder: carried}] || slices.Contains(from.used, carried) || !s.Effort.Spend(1) {
				continue
			}
			out = append(out, sourcePath{path: filepath.Join(carried.from, filepath.Join(parts[i:]...)), written: from.written, used: append(slices.Clone(from.used), carried)})
		}
	}
	return out
}

func (s Spot) matchesMade(pattern string, globs GlobSettings) (found []string, whole bool) {
	found, whole = s.matches(pattern, globs)
	return append(found, s.meetsMade(pattern, globs)...), whole
}

func (s Spot) meetsMade(pattern string, globs GlobSettings) []string {
	if !strings.ContainsAny(pattern, GlobChars) || !s.Effort.Spend(1+(len(s.made.links)+len(s.made.carried.above))/linksPerStep) {
		return nil
	}
	places := slices.Collect(maps.Keys(s.made.carried.above))
	for _, link := range s.made.links {
		places = append(places, link.at)
	}
	var out []string
	for _, place := range places {
		met, meets := meeting(strings.Split(pattern, "/"), strings.Split(place, "/"), globs)
		if at := strings.Join(met, "/"); meets && !same(at, pattern) {
			out = append(out, at)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func meeting(pattern, names []string, globs GlobSettings) (met []string, meets bool) {
	if len(pattern) == 0 || len(names) == 0 {
		return pattern, true
	}
	left := pattern[1:]
	if globs.Recursive && pattern[0] == "**" {
		if met, meets = meeting(left, names, globs); meets {
			return met, true
		}
		left = pattern
	} else if strings.HasPrefix(names[0], ".") && !strings.HasPrefix(pattern[0], ".") && !globs.Hidden || !MatchShellGlob([]rune(FoldName(pattern[0])), FoldName(names[0]), true) {
		return nil, false
	}
	met, meets = meeting(left, names[1:], globs)
	return append([]string{names[0]}, met...), meets
}

func (s Spot) arrivedAt(at, name string) []carriedFolder {
	arrived := s.made.carried.into[FoldName(at)]
	if name == "" || strings.ContainsAny(name, GlobChars) || !s.Effort.Spend(1+len(arrived)/linksPerStep) {
		return arrived
	}
	return slices.DeleteFunc(slices.Clone(arrived), func(folder carriedFolder) bool {
		return !s.mayHold(folder.from, name) && !s.arrivesIn(folder.from, name)
	})
}

func (s Spot) arrivesIn(folder, name string) bool {
	for at := folder; filepath.Dir(at) != at; {
		at = filepath.Dir(at)
		if slices.ContainsFunc(s.made.carried.into[FoldName(at)], func(source carriedFolder) bool {
			return s.mayHold(source.from, strings.Trim(strings.TrimPrefix(folder, at), "/")+"/"+name)
		}) {
			return true
		}
	}
	return false
}

func (s Spot) mayHold(folder, name string) bool {
	names, known := s.made.carried.names[folder]
	if !known {
		names = s.namesIn(folder)
		s.made.carried.names[folder] = names
	}
	first, rest, deeper := strings.Cut(name, "/")
	return names == nil || names[FoldName(first)] && (!deeper || s.mayHold(filepath.Join(folder, first), rest))
}

func (s Spot) namesIn(folder string) map[string]bool {
	changed := func(link madeLink) bool { return within(link.at, folder) || within(folder, link.at) }
	if _, linked := s.linkAt(folder); linked || s.made.carried.above[FoldName(folder)] || s.WalkFolder == nil || !s.Effort.Spend(1+len(s.made.links)/linksPerStep) || slices.ContainsFunc(s.made.links, changed) {
		return nil
	}
	names := map[string]bool{}
	whole := s.WalkFolder(folder, s.Effort, func(rel string, _ fs.DirEntry, _ func() IgnoreFinding) error {
		names[FoldName(rel)] = true
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		return fs.SkipDir
	})
	if !whole && s.Exists(folder) {
		return nil
	}
	return names
}

func (s Spot) throughCarried(path string) []string {
	if s.made.carried.count == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	left := s.sourcesOf(sourcePath{path: path, written: path})
	for len(left) > 0 {
		source := left[0]
		left = left[1:]
		at := source.path
		if seen[source.path] {
			continue
		}
		if !s.Effort.Spend(pathSteps) {
			return out
		}
		seen[source.path] = true
		found, _ := s.matchesMade(source.path, GlobSettings{})
		for _, match := range found[1:] {
			left = append(left, sourcePath{path: match, written: source.written, used: source.used})
		}
		carried := source.used[len(source.used)-1]
		if carried.shared && (!carried.hard || s.Exists != nil && s.Exists(source.path)) {
			out = append(out, source.path)
		}
		if target, linked := s.hardLinked(source.path); linked && carried.hard {
			out = append(out, target)
		}
		below := strings.TrimPrefix(source.path, carried.from)
		starts, _ := s.reaches(carried.from, carried.enters)
		reached, _ := s.reaches(source.path, true)
		for _, place := range reached {
			if slices.ContainsFunc(starts, func(start string) bool { return same(place, start+below) }) {
				source.path = place
				left = append(left, s.sourcesOf(source)...)
				continue
			}
			out = append(out, place)
		}
		if len(reached) > 1 {
			out = append(out, s.movedTargets(carried.linksBelow(), at, source.written)...)
		}
	}
	return out
}

func (s Spot) movedTargets(from, source, written string) []string {
	var out []string
	rest := ""
	for at, moved := source, written; at != from && within(at, from); at, moved = filepath.Dir(at), filepath.Dir(moved) {
		if link, linked := s.linkAt(at); linked && !link.hard && !link.absolute {
			if target, err := filepath.Rel(filepath.Dir(at), link.target); err == nil {
				out = append(out, filepath.Join(filepath.Dir(moved), target, rest))
			}
		}
		rest = filepath.Join(filepath.Base(at), rest)
	}
	return out
}
