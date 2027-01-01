package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	excludeOption     = "--exclude"
	excludeFromOption = "--exclude-from"
	anyFolderAbove    = "**/"
)

type sync struct {
	taken   []string
	emptied []emptiedFolder
	kept    []string
}

type emptiedFolder struct {
	path  string
	above string
}

func (s Spot) synced(args []string, call Call) sync {
	given := rsyncOptions.joinedArguments(args)
	folder, sources := given.destination()
	out := sync{kept: s.excludedFromSync(args, call)}
	if given.has(optSources) {
		out.taken = sources
	}
	if !given.has(optExtras) || folder == "" || onOtherMachine(folder) {
		return out
	}
	if path, inTemp := call.Temporary[folder]; inTemp {
		folder = path
	}
	if !Unread(folder) && !entersFolder(folder) {
		folder += "/"
	}
	for _, source := range sources {
		if emptied := emptiedBy(source, folder, given); !slices.Contains(out.emptied, emptied) {
			out.emptied = append(out.emptied, emptied)
		}
	}
	return out
}

func emptiedBy(source, folder string, given arguments) emptiedFolder {
	name := path.Base(filepath.ToSlash(source))
	if Unread(folder) || Unread(source) || onOtherMachine(source) || entersFolder(source) || name == "." || name == ".." || given.keepsPaths() {
		return emptiedFolder{path: folder}
	}
	return emptiedFolder{path: folder + name, above: name + "/"}
}

func (y sync) deletes() []string {
	out := slices.Clone(y.taken)
	for _, folder := range y.emptied {
		out = append(out, folder.path)
	}
	return out
}

func (s Spot) excludedFromSync(args []string, call Call) []string {
	var out []string
	var words []string
	for _, arg := range args {
		words = append(words, braceChoices(arg)...)
	}
	for i, arg := range words {
		option, value, attached := strings.Cut(arg, "=")
		if !attached {
			value = wordAt(words, i+1)
		}
		switch {
		case option == "--delete-excluded", strings.HasPrefix(option, "--include"), option == "--filter", shortFlag(arg, 'f', rsyncValues), shortFlag(arg, 'F', rsyncValues):
			return nil
		case option == excludeOption:
			out = append(out, value)
		case option == excludeFromOption:
			listed, ok := s.excludesIn(value, call)
			if !ok {
				return nil
			}
			out = append(out, listed...)
		}
	}
	return out
}

func (s Spot) excludesIn(file string, call Call) (patterns []string, ok bool) {
	if s.ReadText == nil || Unread(file) || file == loneDash || call.AfterCd && !filepath.IsAbs(file) {
		return nil, false
	}
	text, ok := s.ReadText(s.absolute(file))
	if !ok || !s.Effort.Spend(1+len(text)/pathBytesPerStep) {
		return nil, false
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "", line[0] == '#', line[0] == ';':
		case line[0] == '!', strings.HasPrefix(line, "+ "):
			return nil, false
		default:
			patterns = append(patterns, strings.TrimPrefix(line, "- "))
		}
	}
	return patterns, true
}

func excludes(patterns []string, rel string, folder bool) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		pattern, onlyFolders := strings.CutSuffix(pattern, "/")
		if onlyFolders && !folder {
			return false
		}
		if below, deep := strings.CutPrefix(pattern, anyFolderAbove); deep && strings.Contains(rel, "/") {
			pattern = below
		}
		if strings.Contains(pattern, "/") {
			return strings.TrimPrefix(pattern, "/") == rel
		}
		return namedExactly(pattern, path.Base(rel)) == surely
	})
}

func (s Spot) syncedHold(args []string, call Call) Hold {
	if syncPreviews(args) {
		return Hold{}
	}
	sync := s.synced(args, call)
	inside := func(above string) func(string) deletesInside {
		return func(string) deletesInside {
			return func(rel string, entry fs.DirEntry) (deleted, pruned bool) {
				spared := s.Effort.Spend(1+len(sync.kept)/matchSteps) && excludes(sync.kept, above+rel, entry.IsDir())
				return !spared, spared
			}
		}
	}
	if hold := s.onlyRepositories().ignoredHold(sync.taken, call, inside("")); hold.Asks() {
		return hold
	}
	for _, folder := range sync.emptied {
		if hold := s.ignoredHold([]string{folder.path}, call, inside(folder.above)); hold.Asks() {
			return hold
		}
	}
	return Hold{}
}
