package domain

import (
	"slices"
	"strings"
)

type gitRunner struct {
	always bool
	verbs  []string
	letter rune
	long   string
}

const gitOutputOption = "--output-directory"

var (
	gitRunners = map[string]gitRunner{
		"bisect":        {verbs: []string{"run"}},
		"clone":         {letter: 'u', long: "--upload-pack"},
		"difftool":      {letter: 'x', long: "--extcmd"},
		"fetch":         {long: "--upload-pack"},
		"filter-branch": {always: true},
		"grep":          {letter: 'O', long: "--open-files-in-pager"},
		"ls-remote":     {long: "--upload-pack"},
		"pull":          {long: "--upload-pack"},
		"rebase":        {letter: 'x', long: "--exec"},
		"submodule":     {verbs: []string{"foreach"}},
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

func (r gitRunner) runs(args []string) bool {
	return r.always || slices.ContainsFunc(args, func(a string) bool {
		return slices.Contains(r.verbs, a) || r.letter != 0 && shortFlag(a, r.letter) || r.long != "" && shortened(a, r.long)
	})
}

func gitOutputs(sub string, args []string) []string {
	var out []string
	for i, a := range args {
		switch {
		case shortened(a, gitOutputOption):
			if _, value, attached := strings.Cut(a, "="); attached {
				out = append(out, value)
				continue
			}
			out = append(out, wordAt(args, i+1))
		case slices.Contains(gitOutputLetters, sub) && a == "-o":
			out = append(out, wordAt(args, i+1))
		case slices.Contains(gitOutputLetters, sub) && strings.HasPrefix(a, "-o"):
			out = append(out, a[len("-o"):])
		}
	}
	return out
}

func gitSettingHold(setting string) string {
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
	return HoldOn(HoldGitProgram, shown([]string{"git", gitSettingFlag, setting}))
}
