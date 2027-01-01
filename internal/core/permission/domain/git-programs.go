package domain

import (
	"regexp"
	"slices"
	"strings"
)

type gitRunner struct {
	always  bool
	options []string
}

const (
	gitOutputOption = "--output-directory"
	gitFolderOption = "--directory"
	bareLess        = `(?:cat|less(?: -[EFIJKMNQRSXeimqsw]+)*)`
	bareDelta       = `delta(?: (?:--dark|--light|--line-numbers|--navigate|--paging=never|--side-by-side|-n|-s))*`
)

var (
	gitRunners = map[string]gitRunner{
		"clone":         {options: []string{"-u", "--upload-pack"}},
		"difftool":      {options: []string{"-x", "--extcmd"}},
		"fetch":         {options: []string{"--upload-pack"}},
		"filter-branch": {always: true},
		"grep":          {options: []string{"-O", "--open-files-in-pager"}},
		"ls-remote":     {options: []string{"--upload-pack"}},
		"pull":          {options: []string{"--upload-pack"}},
	}
	gitChecksPatch   = []string{"--check", "--numstat", "--stat", "--summary"}
	gitOutputLetters = []string{"archive", "format-patch"}

	gitProgramKeys = []string{
		"core.alternaterefscommand", "core.askpass", "core.editor", "core.fsmonitor", "core.gitproxy", gitHooksKey, "core.pager", "core.sshcommand", "diff.external", "include.path",
		"interactive.difffilter", "sequence.editor", "uploadpack.packobjectshook",
	}
	gitProgramSections = []string{"alias", "includeif", gitPagerSection}
	gitProgramNames    = []string{"clean", "cmd", "command", "driver", gitHelperName, "process", "program", "smudge", "textconv"}
	gitConfigSafe      = []string{"advice", "branch", "color", "column", "commit", "fetch", "pull", "push", "rerere", "status", "user"}
	gitPlainSections   = []string{"http", "url"}
	gitPlainPrograms   = []string{"", "/dev/null", ":", "0", "cat", "false", "less", "true"}
	gitPlainHelpers    = []string{"cache", "osxkeychain", "store"}
	gitPlainPagers     = regexp.MustCompile(`^(?:` + bareLess + `|` + bareDelta + `)$`)
)

const (
	gitPagerSection      = "pager"
	gitPagerKey          = "core.pager"
	gitCredentialSection = "credential"
	gitHelperName        = "helper"
)

func (r gitRunner) runs(given gitWords) bool {
	return r.always || given.has(r.options...)
}

func gitOutputs(sub string, given gitWords) []string {
	names := []string{gitOutputOption}
	if slices.Contains(gitOutputLetters, sub) {
		names = append(names, "-o")
	}
	if sub == "apply" && given.has("--unsafe-paths") && !onlyChecksPatch(given) {
		names = append(names, gitFolderOption)
	}
	var out []string
	for _, option := range given.given(names...) {
		out = append(out, option.value)
	}
	if sub == gitMergesFile && !given.has("-p", "--stdout") && len(given.operands) > 0 {
		out = append(out, given.operands[0])
	}
	return out
}

func onlyChecksPatch(given gitWords) bool {
	return given.keeps("--cached") || !given.has("--apply") && slices.ContainsFunc(gitChecksPatch, func(check string) bool { return given.keeps(check) })
}

func opensGitConfig(args []string) bool {
	given := readGit("config", args)
	keys := given.operands
	writes, named := gitConfigVerbs[wordAt(keys, 0)]
	switch {
	case named && !writes, !named && given.has(gitConfigReads...) && !given.has(gitConfigWrites...):
		return false
	case named:
		keys = keys[1:]
	}
	section, _, dotted := strings.Cut(strings.ToLower(wordAt(keys, 0)), ".")
	return !dotted || !slices.Contains(gitConfigSafe, section)
}

func (s Spot) gitSettingHold(option gitOption) Hold {
	setting := option.value
	key, value, _ := strings.Cut(opening(setting), "=")
	key = strings.ToLower(key)
	section, _, _ := strings.Cut(key, ".")
	if slices.Contains(gitPlainSections, section) {
		return Hold{}
	}
	if key == "" || Unread(setting) && strings.ContainsAny(key, "$`{") {
		if hold := s.hold(HoldGitUnread, setting); hold.Asks() {
			return hold
		}
	}
	name := key[strings.LastIndexByte(key, '.')+1:]
	if !slices.Contains(gitProgramKeys, key) && !slices.Contains(gitProgramSections, section) && !slices.Contains(gitProgramNames, name) {
		return Hold{}
	}
	pager := key == gitPagerKey || section == gitPagerSection
	helper := section == gitCredentialSection && name == gitHelperName
	plain := slices.Contains(gitPlainPrograms, value) || pager && gitPlainPagers.MatchString(value) || helper && slices.Contains(gitPlainHelpers, value)
	if plain && option.name != gitSettingFromEnv {
		return Hold{}
	}
	return s.hold(HoldGitProgram, "git "+shown(option.words))
}
