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

func (s Spot) contentsHold(name string, args []string, call Call) string {
	if name != copyProgram && name != syncProgram || !slices.ContainsFunc(args, copiesFolders) {
		return ""
	}
	given := writerReadings[name][0].joinedArguments(args)
	into, sources := given.destination()
	if into == "" || Unread(into) || s.writesHold(slices.Values([]string{writtenPath{folder: into, name: hiddenNames}.joined()}), call) == "" {
		return ""
	}
	whole := name == copyProgram && slices.ContainsFunc(args, func(arg string) bool {
		return shortened(arg, noTargetFolder) || shortFlag(arg, noTargetLetter, copyValueLetter)
	})
	var kept []string
	if name == syncProgram {
		if given.has(optCheck) || given.has(optWholePaths) || onOtherMachine(into) {
			return ""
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

func (s Spot) foldersAt(source string, call Call) []string {
	return slices.DeleteFunc(call.paths(s.Root, source), func(folder string) bool {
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
