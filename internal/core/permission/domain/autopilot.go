package domain

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const (
	autopilotAsks       = "autopilot asks: "
	HoldUnreadable      = autopilotAsks + "can't read this command clearly"
	holdUnclearWord     = autopilotAsks + "can't work out the word %s"
	HoldUnclear         = autopilotAsks + "can't work out a word in this command"
	HoldDeleteOutside   = autopilotAsks + "it deletes something outside the project"
	HoldSecretWord      = autopilotAsks + "it names a secret-looking file"
	HoldOwnFiles        = autopilotAsks + "it names Zest's own files"
	HoldWriteSensitive  = autopilotAsks + "it writes to a sensitive place outside the project"
	HoldWriteProtected  = autopilotAsks + "it writes to a protected path"
	HoldPassesSensitive = autopilotAsks + "it gives a sensitive place outside the project to a program Zest doesn't know, which may write to it"
	HoldLink            = autopilotAsks + "it makes a link to a sensitive place, a hard link to a file outside the project, or a link to a protected path"
	HoldDeleteUnseen    = autopilotAsks + "it deletes files whose names come from output Zest can't see"
	HoldEditProtected   = autopilotAsks + "an edit of a protected path"
	HoldReadSecret      = autopilotAsks + "a secret-looking file"
	askListFromSettings = " is on your ask list (permissions.ask)"
	alwaysAsks          = " always asks"
)

var HoldNesting = autopilotAsks + "it has " + DenyNestingDetail

func HoldUnclearWord(word string) string {
	if word == "" {
		return HoldUnclear
	}
	if line, _, more := strings.Cut(word, "\n"); more {
		word = line + "…"
	}
	return fmt.Sprintf(holdUnclearWord, shortKey(word))
}

var builtinAsk = []Entry{PrefixEntry("sudo"), PrefixEntry("doas"), PrefixEntry("git", "push")}

type Asklist struct {
	Entries []Entry
}

const (
	HoldGitReset           = autopilotAsks + "git reset --hard throws away uncommitted work"
	HoldGitClean           = autopilotAsks + "git clean deletes untracked files"
	HoldGitBranch          = autopilotAsks + "it deletes a git branch"
	HoldGitRebase          = autopilotAsks + "git rebase rewrites history"
	HoldGitRewrite         = autopilotAsks + "it rewrites git history"
	HoldGitResetKeep       = autopilotAsks + "git reset --merge or --keep can throw away uncommitted work"
	HoldGitBranchOverwrite = autopilotAsks + "it overwrites a git branch"
	HoldGitDiscard         = autopilotAsks + "it throws away uncommitted git changes"
	HoldGitStash           = autopilotAsks + "it deletes a git stash"
	HoldGitTag             = autopilotAsks + "it deletes or replaces a git tag"
	HoldGitAmend           = autopilotAsks + "git commit --amend rewrites history"
	HoldGitUnknown         = autopilotAsks + "a git alias or a git command Zest doesn't know"
	HoldGitPull            = autopilotAsks + "git pull can rebase, which rewrites history, unless it says --no-rebase"
	HoldGitNested          = autopilotAsks + "git runs another command inside it, which Zest can't check"
)

func HoldBuiltin(calls [][]string) string {
	if e, ok := matchCalls(builtinAsk, calls); ok {
		return autopilotAsks + strings.Join(e.Words, " ") + alwaysAsks
	}
	for _, words := range calls {
		if hold := holdGit(words); hold != "" {
			return hold
		}
	}
	return ""
}

func AlwaysAsksWhy(calls [][]string, ask Asklist) string {
	if e, ok := matchCalls(builtinAsk, calls); ok {
		return strings.Join(e.Words, " ") + alwaysAsks
	}
	if e, ok := matchCalls(ask.Entries, calls); ok {
		return e.String() + askListFromSettings
	}
	return ""
}

func (e Entry) coversAlwaysAsk(ask Asklist) bool {
	if e.Prefix && LeavesCommandOpen(e.Words) {
		return true
	}
	folded := Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	return slices.ContainsFunc(slices.Concat(builtinAsk, ask.Entries), func(a Entry) bool {
		return folded.Matches(withFoldedProgram(a.Words))
	})
}

func holdGit(words []string) string {
	folded := withFoldedProgram(words)
	if len(folded) == 0 || folded[0] != "git" {
		return ""
	}
	switch gitConfigHold(words[1:]) {
	case gitSetsAlias:
		return HoldGitUnknown
	case gitSetsProgram:
		return HoldGitNested
	}
	if len(folded) < 2 {
		return ""
	}
	command, args := folded[1], options(folded[2:])
	if !slices.Contains(gitCommands, command) {
		return HoldGitUnknown
	}
	return holdGitCommand(command, args, folded[2:])
}

func holdGitCommand(command string, args, all []string) string {
	switch command {
	case "reset":
		return holdGitReset(args)
	case "clean":
		return HoldGitClean
	case "branch":
		return holdGitBranch(args)
	case "rebase":
		return HoldGitRebase
	case "filter-branch", "filter-repo", "update-ref":
		return HoldGitRewrite
	case "reflog":
		if len(all) > 0 && (all[0] == "expire" || all[0] == "delete") {
			return HoldGitRewrite
		}
	case "checkout":
		return holdGitCheckout(args, all)
	case "pull":
		return holdGitPull(args)
	case "restore":
		staged := hasShort(args, 'S') || hasLong(args, "--staged")
		worktree := hasShort(args, 'W') || hasLong(args, "--worktree")
		if worktree || !staged {
			return HoldGitDiscard
		}
	case "switch":
		if hasShort(args, 'f') || hasLong(args, "--force") || hasLong(args, "--discard-changes") {
			return HoldGitDiscard
		}
		if hasShort(args, 'C') || hasLong(args, "--force-create") {
			return HoldGitBranchOverwrite
		}
	case "stash":
		if len(all) > 0 && (all[0] == "drop" || all[0] == "clear") {
			return HoldGitStash
		}
	case "tag":
		if hasShort(args, 'd') || hasShort(args, 'f') || hasLong(args, "--delete") || hasLong(args, "--force") {
			return HoldGitTag
		}
	case "commit":
		if hasLong(args, "--amend") {
			return HoldGitAmend
		}
	case "rm", "mv", "checkout-index":
		if forced(args) {
			return HoldGitDiscard
		}
	case "read-tree":
		if hasShort(args, 'u') || hasLong(args, "--reset") {
			return HoldGitDiscard
		}
	case "merge", "cherry-pick", "revert", "am":
		if hasLong(args, "--abort") || hasLong(args, "--quit") {
			return HoldGitDiscard
		}
	case "worktree":
		if firstWord(all) == "remove" && forced(args) {
			return HoldGitDiscard
		}
	case "submodule":
		return holdGitSubmodule(args, all)
	case "config":
		return holdGitConfig(all)
	case "grep":
		if hasShort(args, 'O') || hasLong(args, "--open-files-in-pager") {
			return HoldGitNested
		}
	case "bisect":
		if firstWord(all) == "run" {
			return HoldGitNested
		}
	case "difftool":
		if hasShort(args, 'x') || hasLong(args, "--extcmd") {
			return HoldGitNested
		}
	case "for-each-repo":
		return HoldGitNested
	}
	return ""
}

func holdGitSubmodule(args, all []string) string {
	switch firstWord(all) {
	case "foreach":
		return HoldGitNested
	case "deinit":
		if forced(args) {
			return HoldGitDiscard
		}
	}
	return ""
}

func forced(args []string) bool {
	return hasShort(args, 'f') || hasLong(args, "--force")
}

func firstWord(all []string) string {
	for _, arg := range all {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

func holdGitCheckout(args, all []string) string {
	switch {
	case slices.Contains(all, "--"), hasShort(args, 'f'), hasLong(args, "--force"), hasShort(args, 'p'), hasLong(args, "--patch"),
		hasLong(args, "--pathspec-from-file"), hasLong(args, "--ours"), hasLong(args, "--theirs"):
		return HoldGitDiscard
	case hasShort(args, 'B'):
		return HoldGitBranchOverwrite
	case hasShort(args, 'b'), hasLong(args, "--orphan"), hasShort(args, 't'), hasLong(args, "--track"):
		return ""
	case slices.ContainsFunc(all, func(arg string) bool { return !strings.HasPrefix(arg, "-") }):
		return HoldGitDiscard
	}
	return ""
}

var (
	gitPullShortValues = "oXsj"
	gitPullLongValues  = []string{
		"--server-option", "--strategy", "--strategy-option", "--upload-pack", "--depth", "--deepen",
		"--shallow-since", "--shallow-exclude", "--negotiation-tip", "--refmap", "--jobs", "--cleanup",
	}
)

func holdGitPull(args []string) string {
	hold := HoldGitPull
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case strings.HasPrefix(arg, "--"):
			if !strings.Contains(arg, "=") && slices.ContainsFunc(gitPullLongValues, func(name string) bool { return longOption(arg, name) }) {
				i++
				continue
			}
			if longOption(arg, "--no-rebase") {
				hold = ""
			} else if longOption(arg, "--rebase") {
				hold = HoldGitRebase
				if _, value, set := strings.Cut(arg, "="); set && slices.Contains(gitFalse, strings.ToLower(value)) {
					hold = ""
				}
			}
		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			flags := arg[1:]
			if at := strings.IndexAny(flags, gitPullShortValues); at >= 0 {
				if at == len(flags)-1 {
					i++
				}
				flags = flags[:at]
			}
			if strings.ContainsRune(flags, 'r') {
				hold = HoldGitRebase
			}
		}
	}
	return hold
}

func holdGitReset(args []string) string {
	switch {
	case hasLong(args, "--hard"):
		return HoldGitReset
	case hasLong(args, "--merge"), hasLong(args, "--keep"):
		return HoldGitResetKeep
	}
	return ""
}

func holdGitBranch(args []string) string {
	switch {
	case hasShort(args, 'd'), hasShort(args, 'D'), hasLong(args, "--delete"):
		return HoldGitBranch
	case hasShort(args, 'f'), hasShort(args, 'M'), hasShort(args, 'C'), hasLong(args, "--force"):
		return HoldGitBranchOverwrite
	}
	return ""
}

type gitSetting int

const (
	gitSetsNothing gitSetting = iota
	gitSetsAlias
	gitSetsProgram
)

var gitProgramKeys = []string{
	"core.pager", "core.sshcommand", "core.fsmonitor", "core.hookspath", "core.editor", "core.askpass", "core.gitproxy",
	"core.alternaterefscommand", "sequence.editor", "diff.external", "diff.*.textconv", "diff.*.command", "merge.*.driver",
	"filter.*.clean", "filter.*.smudge", "filter.*.process", "credential.helper", "credential.*.helper", "gpg.program", "gpg.*.program",
	"pager.*", "interactive.difffilter", "uploadpack.packobjectshook", "remote.*.uploadpack", "remote.*.receivepack",
	"mergetool.*.cmd", "difftool.*.cmd", "web.browser", "browser.*.cmd", "browser.*.path", "man.*.cmd", "man.*.path",
	"include.path", "includeif.*.path", "init.templatedir", "submodule.*.update", "protocol.allow", "protocol.*.allow",
	"ssh.variant", "sendemail.*", "core.worktree", "safe.bareRepository", "receive.procreceiverefs",
}

func gitConfigHold(words []string) gitSetting {
	setting := gitSetsNothing
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		option, value, attached := strings.Cut(words[0], "=")
		words = words[1:]
		if !attached && slices.Contains(gitOptionsWithValue, option) && len(words) > 0 {
			value, words = words[0], words[1:]
		}
		if option != "-c" && option != "--config-env" {
			continue
		}
		key, setTo, hasValue := strings.Cut(value, "=")
		key = strings.ToLower(key)
		if option == "--config-env" {
			setTo, hasValue = "", false
		}
		switch {
		case value == "":
			setting = max(setting, gitSetsProgram)
		case strings.HasPrefix(key, "alias."):
			setting = max(setting, gitSetsAlias)
		case commandLineSettingRuns(key, setTo, hasValue):
			setting = max(setting, gitSetsProgram)
		}
	}
	return setting
}

func runsProgram(key string) bool {
	have := strings.Split(strings.ToLower(key), ".")
	return slices.ContainsFunc(gitProgramKeys, func(pattern string) bool {
		want := strings.Split(strings.ToLower(pattern), ".")
		if len(have) < len(want) {
			return false
		}
		first, last := want[0], want[len(want)-1]
		return first == have[0] && (last == "*" || last == have[len(have)-1])
	})
}

var (
	gitPagerKeys      = []string{"core.pager", "pager.*"}
	gitConfigReads    = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool", "--list", "-l"}
	gitConfigValues   = []string{"-f", "--file", "--blob", "--type", "--default", "--comment", "--value"}
	gitConfigReadSubs = []string{"get", "list"}
	gitConfigOtherSub = []string{"unset", "rename-section", "remove-section", "edit"}
)

func pagerKey(key string) bool {
	parts := strings.Split(key, ".")
	return slices.ContainsFunc(gitPagerKeys, func(pattern string) bool {
		want := strings.Split(pattern, ".")
		return len(parts) >= 2 && want[0] == parts[0] && (want[1] == "*" || want[1] == parts[len(parts)-1])
	})
}

func commandLineSettingRuns(key, value string, hasValue bool) bool {
	switch {
	case pagerKey(key):
		return false
	case key == "credential.helper" && hasValue && value == "":
		return false
	}
	return runsProgram(key)
}

func GitConfigWrites(all []string) bool {
	var operands []string
	for i := 0; i < len(all); i++ {
		word := all[i]
		option, _, attached := strings.Cut(word, "=")
		switch {
		case slices.Contains(gitConfigReads, option):
			return false
		case slices.Contains(gitConfigValues, option) && !attached:
			i++
		case strings.HasPrefix(word, "-"):
		default:
			operands = append(operands, word)
		}
	}
	switch {
	case len(operands) == 0:
		return slices.Contains(all, "--edit") || slices.Contains(all, "-e")
	case slices.Contains(gitConfigReadSubs, operands[0]):
		return false
	case operands[0] == "set", slices.Contains(gitConfigOtherSub, operands[0]):
		return true
	}
	return len(operands) > 1 || slices.ContainsFunc(all, func(w string) bool {
		return w == "--unset" || w == "--unset-all" || w == "--add" || w == "--replace-all" || w == "--rename-section" || w == "--remove-section"
	})
}

func GitConfigKey(all []string) string {
	var operands []string
	for i := 0; i < len(all); i++ {
		option, _, attached := strings.Cut(all[i], "=")
		switch {
		case slices.Contains(gitConfigValues, option) && !attached:
			i++
		case strings.HasPrefix(all[i], "-"):
		default:
			operands = append(operands, all[i])
		}
	}
	if len(operands) > 0 && (operands[0] == "set" || operands[0] == "unset") {
		operands = operands[1:]
	}
	if len(operands) == 0 {
		return ""
	}
	return strings.ToLower(operands[0])
}

func holdGitConfig(all []string) string {
	if !GitConfigWrites(all) {
		return ""
	}
	key := GitConfigKey(all)
	if key == "" || strings.HasPrefix(key, "alias.") || runsProgram(key) {
		return HoldGitNested
	}
	return ""
}

func options(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i]
	}
	return args
}

var gitFalse = []string{"false", "no", "off", "0"}

func hasLong(args []string, name string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return longOption(arg, name) })
}

func longOption(arg, name string) bool {
	option, _, _ := strings.Cut(arg, "=")
	return len(option) > len("--") && strings.HasPrefix(name, option)
}

func hasShort(args []string, flag rune) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return shortFlag(arg, flag) })
}

func shortFlag(arg string, flag rune) bool {
	return len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.ContainsRune(arg[1:], flag)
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

func BuiltinAsk() []Entry {
	return slices.Clone(builtinAsk)
}

func AutopilotAlwaysAsks() []string {
	out := make([]string, 0, len(builtinAsk)+20)
	for _, e := range builtinAsk {
		out = append(out, autopilotAsks+strings.Join(e.Words, " ")+alwaysAsks)
	}
	return append(out,
		HoldSecretWord, HoldReadSecret, HoldOwnFiles, HoldEditProtected, HoldWriteProtected, HoldWriteSensitive, HoldPassesSensitive, HoldLink,
		HoldDeleteOutside, HoldDeleteUnseen,
		HoldGitReset, HoldGitResetKeep, HoldGitClean, HoldGitBranch, HoldGitBranchOverwrite, HoldGitRebase, HoldGitRewrite,
		HoldGitDiscard, HoldGitStash, HoldGitTag, HoldGitAmend, HoldGitPull, HoldGitUnknown, HoldGitNested,
		HoldUnreadable, HoldUnclear, HoldNesting, AsksReviewer, AsksRepeat,
	)
}

var gitProgramVariables = []string{
	"GIT_SSH_COMMAND", "GIT_SSH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_ASKPASS", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
	"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_EXEC_PATH", "GIT_PROXY_COMMAND", "GIT_CONFIG", "GIT_CONFIG_GLOBAL",
	"GIT_CONFIG_SYSTEM", "GIT_TEMPLATE_DIR",
}

func GitProgramVariable(name string) bool {
	return slices.Contains(gitProgramVariables, name) || strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
}
