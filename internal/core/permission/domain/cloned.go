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
)

var (
	bareClones    = []string{"--bare", "--mirror"}
	ghCloneGroups = []string{"gist", "repo"}
)

func (s Spot) checkedOutHold(sub string, own []gitOption, given gitWords, call Call) string {
	for _, w := range checkedOut(sub, own, given) {
		w.Place, w.Globs = call.Place, call.Globs
		if hold := s.WriteHold(w); hold != "" {
			return hold
		}
	}
	return ""
}

func checkedOut(sub string, own []gitOption, given gitWords) []Write {
	switch {
	case sub == cloneCommand:
		var out []Write
		for _, option := range slices.Concat(own, given.given(separateFolder)) {
			if option.name == workTreeFlag || option.name == separateFolder {
				out = append(out, Write{Path: option.value})
			}
		}
		return append(out, copiedRepository(given.operands, given.has(bareClones...))...)
	case wordAt(given.operands, 0) != addCommand:
		return nil
	case sub == "submodule":
		return copiedRepository(given.operands[1:], false)
	case sub == "worktree" && len(given.operands) > 1:
		return []Write{{Path: given.operands[1]}}
	}
	return nil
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

func (s Spot) gitHubCloneHold(call Call) string {
	args := call.Words[1:]
	if len(args) < 2 || !slices.Contains(ghCloneGroups, args[0]) || args[1] != cloneCommand {
		return ""
	}
	args = slices.DeleteFunc(slices.Clone(args[2:]), func(arg string) bool { return arg == "--" })
	if call.Args.Kind != InputNone && len(call.Replaced) == 0 {
		args = append(args, AddedWord(foundPath), AddedWord(foundPath))
	}
	return s.checkedOutHold(cloneCommand, nil, readGit(cloneCommand, args), call)
}
