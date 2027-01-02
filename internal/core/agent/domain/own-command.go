package domain

import (
	"strings"
	"time"
)

const (
	OwnCommandMark     = "!"
	privateCommandMark = "!!"

	NoTimeLimit time.Duration = 0

	SharedCommandWaits = "the model gets this with your next message"
	privateCommandKept = "private: the model doesn't see this, and Zest doesn't save it"
)

type OwnCommand struct {
	Command string
	Private bool
}

func ParseOwnCommand(typed string) (OwnCommand, bool) {
	typed = strings.TrimSpace(typed)
	if command, ok := strings.CutPrefix(typed, privateCommandMark); ok {
		return OwnCommand{Command: strings.TrimSpace(command), Private: true}, true
	}
	command, ok := strings.CutPrefix(typed, OwnCommandMark)
	return OwnCommand{Command: strings.TrimSpace(command)}, ok
}

func PrivateCommand(typed string) bool {
	command, ok := ParseOwnCommand(typed)
	return ok && command.Private
}

func WithoutLatePrivate(stood, now string) (string, bool) {
	if own, ok := ParseOwnCommand(now); ok && own.Private && (strings.TrimSpace(stood) == "" || PrivateCommand(stood)) {
		return now, false
	}
	before, after := []rune(stood), []rune(now)
	from := 0
	for from < min(len(before), len(after)) && before[from] == after[from] {
		from++
	}
	until := len(after)
	for kept := len(before); kept > from && until > from && before[kept-1] == after[until-1]; kept-- {
		until--
	}
	for at := from; at < until; at++ {
		if at > 0 && after[at-1] != '\n' {
			continue
		}
		line, _, _ := strings.Cut(string(after[at:]), "\n")
		if PrivateCommand(line) {
			return strings.TrimRight(string(after[:at]), "\n") + string(after[until:]), true
		}
	}
	return now, false
}

func (c OwnCommand) mark() string {
	if c.Private {
		return privateCommandMark
	}
	return OwnCommandMark
}

func (c OwnCommand) Typed() string {
	return c.mark() + c.Command
}

func (c OwnCommand) Label() string {
	if c.Private {
		return "your own private command: the model never sees it, and Zest doesn't save it"
	}
	return "your own command: the model gets it and its output with your next message"
}

func (c OwnCommand) Missing() string {
	return "type a command after `" + c.mark() + "`, such as `" + c.mark() + "git status`"
}

func (c OwnCommand) After() string {
	if c.Private {
		return privateCommandKept
	}
	return SharedCommandWaits
}
