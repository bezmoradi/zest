package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	autopilotAsks       = "autopilot still asks before "
	HoldUnreadable      = autopilotAsks + "a command Zest can't read clearly"
	HoldUnclearWord     = autopilotAsks + "a command with a word Zest can't work out, such as $(…) or a variable it doesn't know"
	HoldDeleteOutside   = autopilotAsks + "a delete outside the project"
	HoldSecretWord      = autopilotAsks + "a command that names a secret-looking file"
	HoldOwnFiles        = autopilotAsks + "a command that names Zest's own files"
	HoldEditOutside     = autopilotAsks + "an edit outside the project"
	HoldEditProtected   = autopilotAsks + "an edit of a protected path"
	HoldReadSecret      = autopilotAsks + "reading a secret-looking file"
	askListFromSettings = " from permissions.ask"
)

var HoldNesting = autopilotAsks + "a command with " + DenyNestingDetail

var builtinAsk = []Entry{PrefixEntry("sudo"), PrefixEntry("doas"), PrefixEntry("git", "push")}

type Asklist struct {
	Entries []Entry
}

const (
	HoldGitReset   = autopilotAsks + "git reset --hard, which throws away uncommitted work"
	HoldGitClean   = autopilotAsks + "git clean, which deletes untracked files"
	HoldGitBranch  = autopilotAsks + "deleting a git branch"
	HoldGitRebase  = autopilotAsks + "git rebase, which rewrites history"
	HoldGitRewrite = autopilotAsks + "rewriting git history"
)

func HoldBuiltin(calls [][]string) string {
	if e, ok := matchCalls(builtinAsk, calls); ok {
		return autopilotAsks + e.String()
	}
	for _, words := range calls {
		if hold := holdGit(withFoldedProgram(words)); hold != "" {
			return hold
		}
	}
	return ""
}

func holdGit(words []string) string {
	if len(words) < 2 || words[0] != "git" {
		return ""
	}
	args := words[2:]
	switch words[1] {
	case "reset":
		if slices.Contains(args, "--hard") {
			return HoldGitReset
		}
	case "clean":
		return HoldGitClean
	case "branch":
		if slices.ContainsFunc(args, deletesBranch) {
			return HoldGitBranch
		}
	case "rebase":
		return HoldGitRebase
	case "filter-branch", "filter-repo":
		return HoldGitRewrite
	}
	return ""
}

func deletesBranch(arg string) bool {
	if arg == "--delete" || strings.HasPrefix(arg, "--delete=") {
		return true
	}
	return len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.ContainsAny(arg[1:], "dD")
}

func (a Asklist) Hold(calls [][]string) string {
	if e, ok := matchCalls(a.Entries, calls); ok {
		return autopilotAsks + e.String() + askListFromSettings
	}
	return ""
}

func HoldPath(path string, own []string) string {
	if SecretName(path) {
		return HoldSecretWord
	}
	for _, folder := range own {
		if within(path, folder) {
			return HoldOwnFiles
		}
	}
	return ""
}

func AutopilotHold(detail string) (string, bool) {
	for part := range strings.SplitSeq(detail, "; ") {
		if strings.HasPrefix(part, autopilotAsks) {
			return part, true
		}
	}
	return "", false
}

func within(path, folder string) bool {
	rel, err := filepath.Rel(FoldName(filepath.Clean(folder)), FoldName(filepath.Clean(path)))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
