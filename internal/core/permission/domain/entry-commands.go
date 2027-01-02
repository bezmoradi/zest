package domain

import (
	"slices"
	"strings"
)

var beforeCommand = []string{"!", "coproc"}

func commandsIn(words []string) [][]string {
	reached := Reach(nil, Call{Words: words})
	out := reached.Words()
	for _, command := range reached.Words() {
		if !slices.Contains(followsNone, ProgramKey(command[0])) {
			continue
		}
		for i := 1; i < len(command); i++ {
			out = append(out, command[i:])
		}
	}
	for _, script := range reached.Scripts {
		out = append(out, commandsIn(firstCommand(script.Text))...)
	}
	return out
}

func firstCommand(text string) []string {
	words := strings.Fields(text)
	for len(words) > 0 && (strings.Contains(words[0], "=") || slices.Contains(beforeCommand, words[0])) {
		words = words[1:]
	}
	return words
}
