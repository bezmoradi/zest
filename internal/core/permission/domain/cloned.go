package domain

import (
	"slices"
	"strings"
)

const (
	cloneCommand   = "clone"
	addCommand     = "add"
	separateFolder = "--separate-git-dir"
	workTreeFlag   = "--work-tree"
	bareCloneEnd   = ".git"

	workTreeVariable = "GIT_WORK_TREE"
)

var (
	bareClones    = []string{"--bare", "--mirror"}
	ghCloneGroups = []string{"gist", "repo"}

	worktreeFolders = map[string]int{addCommand: 1, "move": 2}
)

func (s Spot) checkedOutHold(sub string, own []gitOption, given gitWords, call Call) Hold {
	for _, w := range checkedOut(sub, own, given, call.Values.WorkTrees()) {
		w.Place, w.Globs = call.Place, call.Globs
		if hold := s.WriteHold(w); hold.Asks() {
			return hold
		}
	}
	return Hold{}
}

func checkedOut(sub string, own []gitOption, given gitWords, workTrees []string) []Write {
	switch {
	case sub == cloneCommand:
		var out []Write
		for _, path := range workTrees {
			out = append(out, Write{Path: path})
		}
		for _, option := range slices.Concat(own, given.given(separateFolder)) {
			if option.name == workTreeFlag || option.name == separateFolder {
				out = append(out, Write{Path: option.value})
			}
		}
		return append(out, copiedRepository(given.operands, given.has(bareClones...))...)
	case sub == "submodule" && wordAt(given.operands, 0) == addCommand:
		return copiedRepository(given.operands[1:], false)
	case sub == gitTrees:
		if at, ok := worktreeFolders[wordAt(given.operands, 0)]; ok && at < len(given.operands) {
			return []Write{{Path: given.operands[at]}}
		}
	}
	var out []Write
	for _, prefix := range gitPrefixes(sub, given) {
		out = append(out, Write{Path: prefix})
	}
	return out
}

func copiedRepository(operands []string, bare bool) []Write {
	switch len(operands) {
	case 0:
		return nil
	case 1:
		return []Write{{Path: repositoryName(operands[0], bare), Implied: true}}
	}
	return []Write{{Path: operands[1]}}
}

func repositoryName(address string, bare bool) string {
	name := strings.TrimRight(inputQuotes.Replace(Written(address)), "/")
	name = strings.TrimRight(strings.TrimSuffix(name, "/.git"), "/")
	name = name[strings.LastIndexAny(name, "/:")+1:]
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".bundle"), bareCloneEnd)
	if bare {
		name += bareCloneEnd
	}
	if strings.ContainsAny(name, expansionChars) {
		return UnreadWord(name)
	}
	return name
}

func (s Spot) gitHubCloneHold(call Call) Hold {
	given, clones := gitHubClone(call)
	if !clones {
		return Hold{}
	}
	return s.checkedOutHold(cloneCommand, nil, given, call)
}

func gitHubClone(call Call) (given gitWords, clones bool) {
	args := call.Words[1:]
	if len(args) < 2 || !slices.Contains(ghCloneGroups, args[0]) || args[1] != cloneCommand {
		return gitWords{}, false
	}
	args = slices.DeleteFunc(slices.Clone(args[2:]), func(arg string) bool { return arg == "--" })
	if call.Args.Kind != InputNone && len(call.Replaced) == 0 {
		args = append(args, AddedWord(foundPath), AddedWord(foundPath))
	}
	return readGit(cloneCommand, args), true
}

func checkedOutBy(call Call) []Write {
	switch ProgramKey(call.Words[0]) {
	case "git":
		options, at := gitOwnOptions(call.Words[1:])
		rest := call.from(at + 1).Words
		if len(rest) == 0 {
			return nil
		}
		return checkedOut(rest[0], options, readGit(rest[0], rest[1:]), call.Values.WorkTrees())
	case "gh":
		if given, clones := gitHubClone(call); clones {
			return checkedOut(cloneCommand, nil, given, call.Values.WorkTrees())
		}
	}
	return nil
}
