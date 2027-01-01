package domain

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

const (
	linkProgram    = "ln"
	linkOnly       = "link"
	copyProgram    = "cp"
	installProgram = "install"
	unzipProgram   = "unzip"
	installValues  = "BDfghmNoTt"
	copyValues     = "St"
	maxMadeSteps   = 40
	linksPerStep   = 8
)

type madeLink struct {
	at     string
	folded string
	target string
	hard   bool

	absolute bool
}

type possibleLink struct {
	at     string
	itself bool
}

type madePlaces struct {
	links    []madeLink
	possible []possibleLink
	copied   copiedPlaces
	carried  carriedPlaces
	unplaced bool
	inTemp   bool
	altered  bool
	cut      bool
}

type copiedPlaces struct {
	known    map[string]bool
	holding  map[string][]string
	unlisted []string
}

func newLink(at, target string, hard bool) madeLink {
	return madeLink{at: at, folded: FoldName(at), target: target, hard: hard}
}

func (l madeLink) leads(path, folded string, enters bool) (string, bool) {
	if folded == l.folded {
		return l.target, enters
	}
	if !strings.HasPrefix(folded, l.folded+string(filepath.Separator)) {
		return "", false
	}
	parts := strings.Split(path, string(filepath.Separator))
	names := strings.Count(l.at, string(filepath.Separator)) + 1
	return filepath.Join(l.target, filepath.Join(parts[min(names, len(parts)):]...)), true
}

func (m *madePlaces) leads(path string, hard bool) (string, bool) {
	folded := FoldName(path)
	for _, link := range slices.Backward(m.links) {
		if target, leads := link.leads(path, folded, true); leads && link.hard == hard {
			return target, true
		}
	}
	return "", false
}

func (m *madePlaces) same(other madePlaces, copied int) bool {
	return m.carried.same(other.carried) && len(m.links)+len(m.possible)+len(m.copied.known) == len(other.links)+len(other.possible)+copied && m.unplaced == other.unplaced && m.inTemp == other.inTemp && m.altered == other.altered
}

func (s Spot) RealPath(path string) (string, bool) {
	followed := false
	for range maxMadeSteps {
		if len(s.made.links) == 0 {
			break
		}
		if !s.Effort.Spend(1 + len(s.made.links)/linksPerStep) {
			return path, followed
		}
		if next, led := s.made.leads(path, false); led {
			path, followed = next, true
			continue
		}
		real, ok := s.onDisk(path)
		if !ok || real == path {
			return path, ok || followed
		}
		path = real
	}
	if followed {
		return path, true
	}
	return s.onDisk(path)
}

func (s Spot) reaches(path string, enters bool) (places []string, whole bool) {
	places = []string{path}
	add := func(place string) {
		if !slices.Contains(places, place) {
			places = append(places, place)
		}
	}
	for i := 0; i < len(places); i++ {
		if len(places) > maxMadeSteps || !s.Effort.Spend(1+len(s.made.links)/linksPerStep) {
			return places, false
		}
		add(s.realPlace(places[i], enters))
		folded := FoldName(places[i])
		for _, link := range s.made.links {
			if target, leads := link.leads(places[i], folded, enters); leads && !link.hard {
				add(target)
			}
		}
	}
	return places, true
}

func (s Spot) realPlace(path string, enters bool) string {
	if s.onDisk == nil {
		return path
	}
	if enters {
		if real, ok := s.onDisk(path); ok {
			return real
		}
		return path
	}
	parent, ok := s.onDisk(filepath.Dir(path))
	if !ok {
		return path
	}
	return filepath.Join(parent, filepath.Base(path))
}

func (s Spot) hardLinked(path string) (string, bool) {
	if !s.Effort.Spend(1 + len(s.made.links)/linksPerStep) {
		return "", false
	}
	target, leads := s.made.leads(path, true)
	return target, leads && s.Exists != nil && s.Exists(target)
}

func (s Spot) NotesLinks() {
	s.Effort = s.Effort.Fresh()
	for range maxMadeSteps {
		before, copied := *s.made, len(s.made.copied.known)
		for survey := range s.Whole.all() {
			for _, step := range survey.Steps {
				for _, command := range step.Commands {
					if !s.Effort.Spend(1 + len(command.Words)) {
						break
					}
					s.notes(s.ofGit(command.naming()))
				}
			}
		}
		s.pairsArchives()
		clear(s.made.carried.names)
		if s.Effort.Spent() {
			break
		}
		if s.made.same(before, copied) {
			return
		}
	}
	s.made.cut = true
}

func (s Spot) ranOut() bool {
	return s.Effort.Spent() || s.made.cut
}

func (s Spot) UnfinishedHold() Hold {
	if !s.ranOut() {
		return Hold{}
	}
	return s.TooLongHold()
}

func (c Call) naming() Call {
	if len(c.Temporary)+len(c.Temps) == 0 {
		return c
	}
	c.Words = slices.Clone(c.Words)
	for i, word := range c.Words {
		if path, found := c.Temporary[word]; found {
			c.Words[i] = path
		} else if temp, own := c.Temps[word]; own {
			c.Words[i] = temp.place()
		}
	}
	return c
}

func (s Spot) ofGit(c Call) Call {
	if ProgramKey(c.Words[0]) != "git" {
		return c
	}
	options, at := gitOwnOptions(c.Words[1:])
	folders, known := gitFolders(options, c.Settled, s.paths(c.Place, ""))
	if wordAt(c.Words, at+1) != moveProgram || !known {
		return c
	}
	if len(options) > 0 {
		c.Place = Place{AfterCd: true, Folders: folders, Astray: c.Astray, Lost: c.Lost, Guessed: c.Guessed}
	}
	return c.from(at + 1)
}

func (s Spot) notes(call Call) {
	name := ProgramKey(call.Words[0])
	for _, typed := range s.typedOut(name, call) {
		s.notesBy(name, typed.Words[1:], typed)
		s.notesCarried(name, typed.Words[1:], typed)
	}
}

func (s Spot) notesBy(name string, args []string, call Call) {
	for _, link := range s.linksBy(name, args, call) {
		s.adds(link)
	}
	given, hard, links := linkArguments(name, args)
	_, archives := switchArchivers[name]
	switch {
	case links:
		s.notesMade(name, given, hard, call)
	case name == "git":
		s.notesGit(args, call)
	case name == gitHubProgram:
		s.made.inTemp = s.made.inTemp || slices.Contains(args, "clone") || slices.Contains(args, "checkout")
	case archives, name == unzipProgram, slices.Contains(tarPrograms, name), slices.Contains(mirrorPrograms, name):
		s.made.inTemp = s.made.inTemp || hasFlag(args, 'P', "--absolute-names")
		for _, path := range writtenPaths(name, args) {
			s.notesTree(path.joined(), call)
		}
	default:
		s.notesMoved(name, args, call)
	}
}

func (s Spot) adds(link madeLink) {
	places, _ := s.reaches(link.at, false)
	for _, at := range places {
		if made := newLink(at, link.target, link.hard); !slices.Contains(s.made.links, made) && s.Effort.Spend(1+len(s.made.links)/linksPerStep) {
			s.made.links = append(s.made.links, made)
		}
	}
}

func (s Spot) mayLink(place string, itself bool) {
	places, _ := s.reaches(place, false)
	for _, at := range places {
		s.suspects(possibleLink{at: at, itself: itself})
	}
}

func (s Spot) mayArrive(place, written string, itself, keepsName bool) {
	if itself || !keepsName || unclear(written) || namesContents(written) {
		s.mayLink(place, itself)
		return
	}
	s.mayLink(filepath.Join(place, filepath.Base(written)), true)
}

func namesContents(written string) bool {
	return entersFolder(written) || written == currentFolder || filepath.Base(written) == ".."
}

func (s Spot) suspects(link possibleLink) {
	if !slices.Contains(s.made.possible, link) && s.Effort.Spend(1+len(s.made.possible)/linksPerStep) {
		s.made.possible = append(s.made.possible, link)
	}
}

func (s Spot) notesTree(folder string, call Call) {
	s.made.inTemp = s.made.inTemp || call.hides(folder)
	for _, place := range s.placed([]string{folder}, call) {
		s.mayHoldLinks(place)
	}
}

func (s Spot) mayHoldLinks(place string) {
	places, _ := s.reaches(place, true)
	for _, at := range places {
		if s.inTemp(at) || holdsTemp(at) {
			s.suspects(possibleLink{at: at})
		}
	}
}

func (s Spot) notesMade(name string, given arguments, hard bool, call Call) {
	folder, sources := linkedPlaces(name, given)
	fed := call.Args.Kind != InputNone
	if folder == "" && !fed {
		return
	}
	if folder == "" || call.hides(folder) {
		s.made.unplaced, s.made.inTemp = s.made.unplaced || !hard, true
	}
	if !fed && !slices.ContainsFunc(sources, unclear) {
		return
	}
	for _, place := range s.placed([]string{folder}, call) {
		s.mayLink(place, !landsInside(folder, sources, given))
	}
}

func (s Spot) notesMoved(name string, args []string, call Call) {
	given, moves := movedArguments(name, args)
	folder, sources := given.destination()
	fed := call.Args.Kind != InputNone
	if !moves || folder == "" && !fed {
		return
	}
	if fed {
		sources = append(slices.Clone(sources), AddedWord(foundPath))
	}
	if folder == "" || call.hides(folder) {
		s.made.inTemp = true
		s.made.unplaced = s.made.unplaced || slices.ContainsFunc(s.placed(sources, call), func(source string) bool {
			_, linked := s.linkAt(source)
			return linked || s.mayBeLink(source)
		})
	}
	itself := !landsInside(folder, sources, given)
	keepsName := name == moveProgram || name == copyProgram && !slices.ContainsFunc(args, func(arg string) bool { return shortened(arg, "--parents") })
	for _, place := range s.placed([]string{folder}, call) {
		for _, source := range sources {
			if !s.Effort.Spend(1) {
				return
			}
			if Unread(source) || strings.Contains(source, foundPath) {
				s.mayLink(place, itself)
			}
			for _, from := range s.placed([]string{source}, call) {
				s.notesCopy(from, source, place, itself, keepsName, call)
			}
		}
	}
}

func (s Spot) notesCopy(from, written, place string, itself, keepsName bool, call Call) {
	found, whole := s.matches(from, call.Globs)
	_, linked := s.linkAt(from)
	folder := s.IsFolder != nil && s.IsFolder(from)
	switch {
	case !whole, s.mayBeLink(from), folder && s.made.altered:
		s.mayArrive(place, written, itself, keepsName)
	case linked, strings.ContainsAny(from, GlobChars):
		s.mayHoldLinks(place)
	case s.Exists == nil || !s.Exists(from):
		if places, _ := s.reaches(place, false); slices.ContainsFunc(places, s.inTemp) {
			s.mayArrive(place, written, itself, keepsName)
		}
	case folder && !itself && !namesContents(written):
		s.mayHoldLinks(filepath.Join(place, filepath.Base(from)))
	case folder:
		s.mayHoldLinks(place)
	}
	for _, source := range found {
		s.notesCopied(source)
	}
}

func (s Spot) notesCopied(source string) {
	copied, folded := &s.made.copied, FoldName(source)
	if copied.known[folded] || !s.Effort.Spend(1) {
		return
	}
	if copied.known == nil {
		copied.known, copied.holding = map[string]bool{}, map[string][]string{}
	}
	copied.known[folded] = true
	folder := s.IsFolder == nil || s.IsFolder(source)
	_, linked := s.linkAt(source)
	if !folder && !linked {
		return
	}
	var names []string
	whole := folder && !linked && s.WalkFolder != nil && s.WalkFolder(source, s.Effort, func(rel string, _ fs.DirEntry, _ func() IgnoreFinding) error {
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		names = append(names, FoldName(rel))
		return fs.SkipDir
	})
	if !whole {
		copied.unlisted = append(copied.unlisted, source)
		return
	}
	for _, name := range names {
		copied.holding[name] = append(copied.holding[name], source)
	}
}

func keepsTree(option gitOption) bool {
	section, _, _ := strings.Cut(strings.ToLower(option.value), ".")
	return option.name == gitSettingFlag && !option.missing && !Unread(option.value) && !slices.Contains(gitMovesTree, section)
}

func (s Spot) notesGit(args []string, call Call) {
	options, at := gitOwnOptions(args)
	sub, rest := wordAt(args, at), args[min(at+1, len(args)):]
	if sub == "" || slices.Contains(gitKeepsFiles, sub) {
		return
	}
	options = slices.DeleteFunc(options, keepsTree)
	folders, known := gitFolders(options, call.Settled, s.paths(call.Place, ""))
	if !known || Unread(sub) || call.hides("") {
		s.made.inTemp = true
		return
	}
	if sub == "init" {
		return
	}
	for _, prefix := range gitPrefixes(sub, readGit(sub, rest)) {
		s.notesTree(prefix, call)
	}
	if !slices.Contains(gitMakesTrees, sub) {
		s.made.altered = true
		s.made.inTemp = s.made.inTemp || slices.ContainsFunc(folders, func(folder string) bool { return s.inTemp(s.realPlace(folder, true)) })
		return
	}
	call.Place = Place{AfterCd: true, Folders: folders}
	operands := readGit(sub, rest).operands
	if len(operands) < 2 {
		operands = append(operands, currentFolder)
	}
	for _, operand := range operands {
		s.notesTree(operand, call)
	}
}

func (s Spot) linksBy(name string, args []string, call Call) []madeLink {
	given, hard, links := linkArguments(name, args)
	folder, sources := linkedPlaces(name, given)
	moves := false
	if !links {
		given, moves = movedArguments(name, args)
		folder, sources = given.destination()
	}
	if folder == "" || unclear(folder) || !links && !moves {
		return nil
	}
	var out []madeLink
	inside, keeps := landsInside(folder, sources, given), links && keepsLink(name, args)
	for _, place := range s.placed([]string{folder}, call) {
		for _, source := range sources {
			if !s.Effort.Spend(1) {
				return out
			}
			if unclear(source) || moves && entersFolder(source) {
				continue
			}
			spots := []string{filepath.Join(place, filepath.Base(source))}
			if !inside {
				spots = append(spots, place)
			}
			if keeps {
				spots = spots[len(spots)-1:]
			}
			for _, at := range spots {
				if links {
					for _, target := range s.targetsOfLink(source, at, hard, call) {
						made := newLink(at, target, hard)
						made.absolute = filepath.IsAbs(source)
						out = append(out, made)
					}
				}
				if !moves && !hard {
					continue
				}
				for _, from := range s.placed([]string{source}, call) {
					if link, linked := s.linkAt(from); linked && (!link.hard || name == moveProgram) {
						made := newLink(at, link.target, link.hard)
						made.absolute = link.absolute
						out = append(out, made)
					}
				}
			}
		}
	}
	return out
}

func movedArguments(name string, args []string) (given arguments, moves bool) {
	switch {
	case name == moveProgram:
		return moveOptions.joinedArguments(args), true
	case name == copyProgram && copiesLinks(args):
		return copyOptions.joinedArguments(args), true
	case name == syncProgram && !hasFlag(args, 'L', "--copy-links"):
		return rsyncOptions.joinedArguments(args), true
	}
	return arguments{}, false
}

func landsInside(folder string, sources []string, given arguments) bool {
	return given.has(optTarget) || len(sources) > 1 || entersFolder(folder) || folder == currentFolder
}

func keepsLink(name string, args []string) bool {
	return name == linkOnly || hasFlag(args, 'n', "--no-dereference") || name == linkProgram && hasFlag(args, 'h', "") || hasFlag(args, 'T', "--no-target-directory")
}

func copiesLinks(args []string) bool {
	keeps, follows, given := false, false, false
	for _, arg := range args {
		switch {
		case arg == "--":
			return keeps && !follows
		case !strings.HasPrefix(arg, loneDash):
			given = true
		case shortened(arg, "--dereference"):
			follows = !given
		case shortened(arg, "--no-dereference"), shortened(arg, "--archive"):
			keeps, follows = true, false
		case shortened(arg, "--recursive"):
			keeps = true
		case !strings.HasPrefix(arg, "--"):
			for _, letter := range opening(arg)[1:] {
				if strings.ContainsRune(copyValues, letter) {
					break
				}
				switch letter {
				case 'L':
					follows = !given
				case 'H':
					follows = false
				case 'P', 'a', 'd':
					keeps, follows = true, false
				case 'R', 'r':
					keeps = true
				}
			}
		}
	}
	return keeps && !follows
}

func (c Call) hides(place string) bool {
	unsure := c.Astray || c.Lost || c.Guessed
	return c.Args.Kind != InputNone || c.Found || unclear(place) || c.AfterCd && unsure && !filepath.IsAbs(place)
}

func unclear(word string) bool {
	return Unread(word) || strings.ContainsAny(word, GlobChars) || strings.Contains(word, foundPath)
}

func (s Spot) linkAt(path string) (madeLink, bool) {
	folded := FoldName(path)
	for _, link := range slices.Backward(s.made.links) {
		if link.folded == folded {
			return link, true
		}
	}
	if s.onDisk == nil {
		return madeLink{}, false
	}
	real, ok := s.onDisk(path)
	return newLink(path, real, false), ok && real != s.realPlace(path, false)
}

func (s Spot) mayLeadAway(path string, enters bool) bool {
	folder := path
	if root, inside := s.projectOf(path); !enters && (!inside || !same(path, root)) {
		folder = filepath.Dir(path)
	}
	for ; ; folder = filepath.Dir(folder) {
		root, inside := s.projectOf(folder)
		if inside && same(folder, root) || !inside && !s.inTemp(folder) {
			return false
		}
		if s.made.cut || s.made.unplaced || s.made.inTemp && !inside || !s.Effort.Spend(pathSteps+len(s.made.possible)+len(s.made.links)) || s.mayBeLink(folder) {
			return true
		}
	}
}

func MayLeadAway(hold Hold) bool {
	return hold.reason == HoldDeleteMadeLink || hold.reason == moveHolds[HoldDeleteMadeLink]
}

func (s Spot) patternMeetsLink(path string) bool {
	at := strings.IndexAny(path, GlobChars)
	if at < 0 {
		return false
	}
	start := FoldName(path[:at])
	return slices.ContainsFunc(s.made.links, func(link madeLink) bool { return strings.HasPrefix(link.folded, start) }) ||
		slices.ContainsFunc(s.made.possible, func(link possibleLink) bool { return strings.HasPrefix(FoldName(link.at), start) })
}

func (s Spot) mayBeLink(path string) bool {
	return s.patternMeetsLink(path) || s.copiesLinkTo(path) || slices.ContainsFunc(s.made.possible, func(link possibleLink) bool {
		return within(path, link.at) && (link.itself || !same(path, link.at))
	})
}

func (s Spot) copiesLinkTo(path string) bool {
	copied, folded := s.made.copied, FoldName(path)
	if len(copied.known) == 0 {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := range parts {
		below := string(filepath.Separator) + filepath.Join(parts[i:]...)
		if !s.Effort.Spend(1 + len(s.made.links)/linksPerStep) {
			return true
		}
		if slices.ContainsFunc(s.made.links, func(link madeLink) bool {
			source, ends := strings.CutSuffix(link.folded, FoldName(below))
			return ends && copied.known[source] && link.folded != folded
		}) {
			return true
		}
		for _, source := range slices.Concat(copied.holding[FoldName(parts[i])], copied.unlisted) {
			if !s.Effort.Spend(pathSteps) {
				return true
			}
			if _, linked := s.linkAt(source + below); linked && source+below != path {
				return true
			}
		}
	}
	return false
}

func (s Spot) inTemp(path string) bool {
	if _, inside := s.projectOf(path); inside {
		return false
	}
	return inOwnTemp(path) && strings.Contains(path[len(ownTempPlace):], "/") || s.inTempFolder(path) || s.inUserTemp(path)
}

func (s Spot) inTempFolder(path string) bool {
	return slices.ContainsFunc(tempFolders, func(folder string) bool { return s.inside(path, folder) && !same(path, folder) })
}

func holdsTemp(folder string) bool {
	return UserTempFolder(folder) || inOwnTemp(folder) || slices.ContainsFunc(tempFolders, func(temp string) bool { return within(temp, folder) })
}

func (s Spot) placed(words []string, call Call) []string {
	var out []string
	for _, word := range words {
		if !Unread(word) && s.Effort.Spend(call.steps(word)) {
			out = append(out, s.paths(call.Place, word)...)
		}
	}
	return out
}

func (p Place) steps(path string) int {
	return (pathSteps + len(path)/pathBytesPerStep) * (1 + len(p.Folders))
}

func MakesLinks(words []string) bool {
	_, _, links := linkArguments(ProgramKey(words[0]), words[1:])
	return links
}

func linkArguments(name string, args []string) (given arguments, hard, links bool) {
	switch {
	case name == linkProgram:
		return moveOptions.joinedArguments(args), !hasFlag(args, 's', "--symbolic"), true
	case name == linkOnly && len(operands(args)) == 2:
		return arguments{operands: operands(args)}, true, true
	case name == installProgram && slices.ContainsFunc(args, func(arg string) bool { return shortFlag(arg, 'l', installValues) }):
		return installOptions.joinedArguments(args), false, true
	case name == copyProgram && hasFlag(args, 'l', "--link"):
		return copyOptions.joinedArguments(args), true, true
	case name == copyProgram && hasFlag(args, 's', "--symbolic-link"):
		return copyOptions.joinedArguments(args), false, true
	}
	return arguments{}, false, false
}

func linkedPlaces(name string, given arguments) (folder string, sources []string) {
	folder, sources = given.destination()
	if folder == "" && name == linkProgram && len(given.operands) > 0 {
		return currentFolder, given.operands
	}
	return folder, sources
}

func hasFlag(args []string, letter byte, long string) bool {
	return slices.ContainsFunc(args, func(arg string) bool {
		return shortFlag(arg, letter, copyValues) || long != "" && shortened(arg, long)
	})
}

func (s Spot) targetsOfLink(source, at string, hard bool, call Call) []string {
	switch {
	case hard:
		return s.paths(call.Place, source)
	case filepath.IsAbs(source):
		return []string{filepath.Clean(source)}
	}
	return []string{filepath.Join(filepath.Dir(s.realPlace(at, false)), source)}
}

func (s Spot) replacingLinks(name string, args []string, call Call) Spot {
	return s.beforeCarrying(call).beforeLinking(name, args, call)
}

func (s Spot) beforeLinking(name string, args []string, call Call) Spot {
	if len(s.made.links) == 0 {
		return s
	}
	own := s.linksBy(name, args, call)
	given, _, links := linkArguments(name, args)
	folder, _ := linkedPlaces(name, given)
	var places []string
	if links && folder != "" {
		places = s.placed([]string{folder}, call)
	}
	made := *s.made
	made.links = slices.DeleteFunc(slices.Clone(s.made.links), func(link madeLink) bool {
		if slices.ContainsFunc(own, func(mine madeLink) bool {
			return mine.target == link.target && s.realPlace(mine.at, false) == s.realPlace(link.at, false)
		}) {
			return true
		}
		return slices.Contains(places, link.at) && (keepsLink(name, args) || s.IsFolder == nil || !s.IsFolder(link.target))
	})
	made.carried.names = map[string]map[string]bool{}
	s.made = &made
	return s
}
