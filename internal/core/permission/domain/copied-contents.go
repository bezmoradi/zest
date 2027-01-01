package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	syncProgram     = "rsync"
	hiddenNames     = ".*"
	hiddenButGit    = ".[!g]*"
	cvsExclude      = "--cvs-exclude"
	noTargetFolder  = "--no-target-directory"
	noTargetLetter  = 'T'
	cvsLetter       = 'C'
	copyValueLetter = "St"
)

func (s Spot) contentsHold(name string, args []string, call Call) Hold {
	if slices.Contains(mirrorPrograms, name) {
		return s.mirroredContentsHold(name, args, call)
	}
	if name != copyProgram && name != syncProgram || !slices.ContainsFunc(args, copiesFolders) {
		return Hold{}
	}
	given := writerReadings[name][0].joinedArguments(args)
	into, sources := given.destination()
	if into == "" || Unread(into) || !s.writesHold(slices.Values([]string{writtenPath{folder: into, name: hiddenNames}.joined()}), call).Asks() {
		return Hold{}
	}
	whole := name == copyProgram && slices.ContainsFunc(args, func(arg string) bool {
		return shortened(arg, noTargetFolder) || shortFlag(arg, noTargetLetter, copyValueLetter)
	})
	var kept []string
	if name == syncProgram {
		if given.has(optCheck) || given.keepsPaths() || onOtherMachine(into) {
			return Hold{}
		}
		kept = s.excludedFromSync(args, call)
		if slices.ContainsFunc(args, func(arg string) bool { return arg == cvsExclude || shortFlag(arg, cvsLetter, rsyncValues) }) {
			kept = append(kept, gitFolderName)
		}
	}
	var written []string
	for _, source := range sources {
		if Unread(source) || !whole && !entersFolder(source) && !slices.Contains([]string{".", ".."}, filepath.Base(source)) || name == syncProgram && onOtherMachine(source) {
			continue
		}
		for _, hidden := range s.hiddenIn(source, kept, call) {
			written = append(written, writtenPath{folder: into, name: hidden}.joined())
		}
	}
	return s.writesHold(slices.Values(written), call)
}

func (s Spot) mirroredContentsHold(name string, args []string, call Call) Hold {
	into, sources, mirrors := mirrored(name, writerReadings[name][0].joinedArguments(args))
	if !mirrors || into == "" || Unread(into) || !s.writesHold(slices.Values([]string{writtenPath{folder: into, name: hiddenNames}.joined()}), call).Asks() {
		return Hold{}
	}
	var written []string
	for _, source := range sources {
		if Unread(source) || name == paxProgram && filepath.Clean(source) != currentFolder || s.isFile(source, call) {
			continue
		}
		for _, hidden := range s.hiddenIn(source, nil, call) {
			written = append(written, writtenPath{folder: into, name: hidden}.joined())
		}
	}
	return s.writesHold(slices.Values(written), call)
}

func (s Spot) isFile(path string, call Call) bool {
	places := s.paths(call.Place, path)
	return s.Exists != nil && len(s.foldersAt(path, call)) == 0 && !slices.ContainsFunc(places, func(place string) bool { return !s.Exists(place) })
}

func (s Spot) foldersAt(source string, call Call) []string {
	return slices.DeleteFunc(s.paths(call.Place, source), func(folder string) bool {
		if s.IsFolder == nil || strings.ContainsAny(folder, GlobChars) {
			return s.IsFolder == nil
		}
		real, ok := s.RealPath(folder)
		return !ok || !s.IsFolder(real)
	})
}

func (s Spot) hiddenIn(source string, kept []string, call Call) []string {
	var out []string
	folders := s.foldersAt(source, call)
	if call.AfterCd && len(folders) > 1 && !filepath.IsAbs(source) {
		folders = folders[1:]
	}
	for _, folder := range folders {
		found, whole := s.matches(filepath.Join(folder, hiddenNames), call.Globs)
		if !whole || !s.Effort.Spend(len(found)*(1+len(kept))) {
			return []string{hiddenNames}
		}
		for _, path := range found[1:] {
			if hidden := filepath.Base(path); !excludes(kept, hidden, s.IsFolder(path)) {
				out = append(out, hidden)
			}
		}
	}
	switch {
	case len(folders) > 0:
		return out
	case excludes(kept, gitFolderName, true):
		return []string{hiddenButGit}
	}
	return []string{hiddenNames}
}
