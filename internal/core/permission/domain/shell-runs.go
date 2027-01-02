package domain

import (
	"path"
	"slices"
	"strings"
)

const standardInput = "stdin"

type shellRun struct {
	texts   []string
	startup string
	script  string
	at      int
	command bool
	input   bool
	tells   bool
}

func (r shellRun) readsInput() bool {
	return !r.tells && !r.command && (r.input || !namesFile(r.script))
}

func readShell(name string, args []string) shellRun {
	var r shellRun
	for ; r.at < len(args); r.at++ {
		word := args[r.at]
		if word == "--" || word == optionMark {
			r.at++
			break
		}
		if strings.HasPrefix(word, "--") {
			if r.at == 0 && slices.Contains(shellTells, word) {
				return shellRun{tells: true}
			}
			r.longOption(args)
			continue
		}
		if len(word) < 2 || word[0] != '-' && word[0] != '+' {
			break
		}
		r.letters(name, args)
	}
	if !r.command {
		r.script = wordAt(args, r.at)
	}
	return r
}

func (r *shellRun) longOption(args []string) {
	option, text, attached := strings.Cut(args[r.at], "=")
	switch {
	case slices.Contains(shellLongTexts, option) && attached:
		r.texts = append(r.texts, text)
	case slices.Contains(shellLongTexts, option):
		r.at++
		r.texts = append(r.texts, wordAt(args, r.at))
	case slices.Contains(shellStartups, args[r.at]):
		r.at++
		r.startup = wordAt(args, r.at)
	case args[r.at] == shellEmulates:
		r.at++
	}
}

func (r *shellRun) letters(name string, args []string) {
	for _, letter := range args[r.at][1:] {
		switch letter {
		case 'c':
			r.command = true
		case 's':
			r.input = true
		case 'o', 'O':
			r.at++
		case 'C':
			if name == "fish" {
				r.at++
				r.texts = append(r.texts, wordAt(args, r.at))
			}
		}
	}
}

func (u *unwrapper) shell(name string, call Call) {
	args := call.Words[1:]
	run := readShell(name, args)
	for _, text := range run.texts {
		u.script(call.script(text))
	}
	u.out.Unseen = u.out.Unseen || hidesText(run.startup)
	switch {
	case run.command:
		u.out.Unseen = u.out.Unseen || run.at >= len(args) && call.Args.unseen()
		u.script(call.script(wordAt(args, run.at)))
	case run.readsInput():
		u.out.Unseen = u.out.Unseen || call.Stdin.unseen() || Unread(run.script)
		u.script(call.script(call.Stdin.Text))
	default:
		u.out.Unseen = u.out.Unseen || Unread(run.script)
	}
}

func StartupFile(assignment string) string {
	name, file, _ := strings.Cut(Written(assignment), "=")
	switch {
	case strings.TrimLeft(name, `"'`) != shellStartup:
		return ""
	case Unread(assignment):
		return UnreadWord(file)
	}
	return file
}

func hidesText(file string) bool {
	return Unread(file) || strings.ContainsAny(file, "$`") || strings.Contains(file, "/") && !namesFile(file)
}

func namesFile(word string) bool {
	name := Written(word)
	if Unread(word) {
		if name = strings.TrimSuffix(name, `"`); !strings.Contains(name, "/") {
			return false
		}
		name = name[strings.LastIndexByte(name, '/')+1:]
		if strings.ContainsAny(name, "$`\"'(){}<>\\") {
			return false
		}
	}
	if name == "" || name == optionMark || name[0] == '+' || strings.ContainsAny(name, GlobChars) {
		return false
	}
	base := path.Base(path.Clean(FoldName(name)))
	return base != standardInput && strings.Trim(base, "0123456789") != ""
}
