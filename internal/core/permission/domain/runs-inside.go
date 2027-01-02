package domain

import (
	"slices"
)

const desktopProgram = "gio"

func (u *unwrapper) find(call Call, start int) {
	words := call.Words
	for i := 1; i < len(words) && u.effort.Spend(1); i++ {
		if !slices.Contains(findRunsCommand, words[i]) {
			continue
		}
		from := i + 1
		i = execEnd(words, from)
		call.Words = words[from:i]
		u.command(call, start+from)
	}
}

func execEnd(words []string, start int) int {
	end := start
	for end < len(words) && !execCloses(words, start, end) {
		end++
	}
	return end
}

func execCloses(words []string, start, i int) bool {
	return words[i] == runEnds || words[i] == "+" && i > start && words[i-1] == foundPath
}

func (u *unwrapper) git(call Call, start int) {
	at := 1 + afterGitOptions(call.Words[1:])
	sub, rest := wordAt(call.Words, at), call.from(at+1).Words
	switch sub {
	case "":
		u.open = true
	case "config":
		u.open = u.open || opensGitConfig(rest)
	case "bisect":
		if len(rest) == 0 || rest[0] == "run" {
			u.open = true
			u.command(call.from(at+2), start+at+2)
		}
	case "rebase":
		u.open = true
		for _, option := range readGit(sub, rest).given("-x", "--exec") {
			u.script(call.script(option.value))
		}
	case "submodule":
		u.submodule(call, rest)
	}
}

func (u *unwrapper) submodule(call Call, rest []string) {
	rest = afterForeachOptions(rest)
	if len(rest) > 0 && rest[0] != "foreach" {
		return
	}
	u.open = true
	if len(rest) == 0 {
		return
	}
	if rest = afterForeachOptions(rest[1:]); len(rest) == 0 || !u.pays(rest) {
		return
	}
	script := call.script(rest[0])
	if len(rest) > 1 {
		script.Text += " " + shown(rest[1:])
	}
	if call.Args.Given && len(call.Replaced) == 0 {
		script.Text += ` "$@"`
	}
	u.script(script)
}

func afterForeachOptions(words []string) []string {
	for len(words) > 0 && slices.Contains(foreachOptions, words[0]) {
		words = words[1:]
	}
	return words
}

func desktopCommand(words []string) string {
	if ProgramKey(words[0]) != desktopProgram {
		return ""
	}
	return desktopVerbs[wordAt(words, 1)]
}

func (c Call) onDesktop() Call {
	c.Words = append([]string{desktopCommand(c.Words)}, c.Words[2:]...)
	return c
}

func (u *unwrapper) fd(call Call, start int) {
	if !u.pays(call.Words) {
		return
	}
	words := call.Words
	for i := 1; i < len(words) && words[i] != "--"; {
		if len(words[i]) < 2 || words[i][0] != '-' {
			i++
			continue
		}
		found, width := fdOptions.read(words, i)
		for _, option := range found {
			if option.kind != optRuns {
				continue
			}
			call.Words = []string{option.value}
			if width > 1 {
				end := i + 1
				for end < len(words) && words[end] != runEnds {
					end++
				}
				call.Words, width = words[min(i+1, len(words)):end], end+1-i
			}
			u.command(call, start+i+1)
		}
		i += width
	}
}
