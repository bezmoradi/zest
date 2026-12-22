package domain

import (
	"slices"
	"strings"
)

type gitRunner struct {
	always  bool
	options []string
	verb    string
}

const gitOutputOption = "--output-directory"

var (
	gitRunners = map[string]gitRunner{
		"bisect":        {verb: "run"},
		"clone":         {options: []string{"-u", "--upload-pack"}},
		"difftool":      {options: []string{"-x", "--extcmd"}},
		"fetch":         {options: []string{"--upload-pack"}},
		"filter-branch": {always: true},
		"grep":          {options: []string{"-O", "--open-files-in-pager"}},
		"ls-remote":     {options: []string{"--upload-pack"}},
		"pull":          {options: []string{"--upload-pack"}},
		"rebase":        {options: []string{"-x", "--exec"}},
		"submodule":     {verb: "foreach"},
	}
	gitOutputLetters = []string{"archive", "format-patch"}

	gitProgramKeys = []string{
		"core.alternaterefscommand", "core.askpass", "core.editor", "core.fsmonitor", "core.gitproxy", "core.hookspath", "core.pager", "core.sshcommand", "diff.external", "include.path",
		"interactive.difffilter", "sequence.editor", "uploadpack.packobjectshook",
	}
	gitProgramSections = []string{"alias", "includeif", "pager"}
	gitProgramNames    = []string{"clean", "cmd", "command", "driver", "helper", "process", "program", "smudge", "textconv"}
	gitPlainPrograms   = []string{"", "/dev/null", ":", "0", "cat", "false", "less", "true"}
)

func (r gitRunner) runs(given gitWords) bool {
	return r.always || given.has(r.options...) || r.verb != "" && slices.Contains(given.operands, r.verb)
}

func gitOutputs(sub string, given gitWords) []string {
	names := []string{gitOutputOption}
	if slices.Contains(gitOutputLetters, sub) {
		names = append(names, "-o")
	}
	var out []string
	for _, option := range given.given(names...) {
		out = append(out, option.value)
	}
	return out
}

func gitSettingHold(option gitOption) string {
	setting := option.value
	key, value, _ := strings.Cut(strings.TrimLeft(Written(setting), `"'`), "=")
	if key == "" || Unread(setting) && strings.ContainsAny(key, "$`{") {
		return HoldOn(HoldGitUnread, setting)
	}
	key = strings.ToLower(key)
	section, _, _ := strings.Cut(key, ".")
	name := key[strings.LastIndexByte(key, '.')+1:]
	if !slices.Contains(gitProgramKeys, key) && !slices.Contains(gitProgramSections, section) && !slices.Contains(gitProgramNames, name) || slices.Contains(gitPlainPrograms, value) {
		return ""
	}
	return HoldOn(HoldGitProgram, "git "+shown(option.words))
}
