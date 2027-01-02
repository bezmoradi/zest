package domain

import (
	"fmt"
	"slices"
	"strings"
)

const ZestsCommand = "Zest's own command"

func CommandOf(extension string) string { return "a command of the extension " + extension }

func NameOfSkill(scope string) string { return "the name of " + owned(scope) + " skill" }

func NameOfAgent(scope string) string { return "the name of " + owned(scope) + " agent" }

func owned(scope string) string {
	if scope == userScope {
		return "your"
	}
	return "this project's"
}

type BroughtNames struct {
	Commands []string
	Sign     string
}

func (b BroughtNames) Same(other BroughtNames) bool {
	return b.Sign == other.Sign && slices.Equal(slices.Sorted(slices.Values(b.Commands)), slices.Sorted(slices.Values(other.Commands)))
}

func (b BroughtNames) String() string {
	names := make([]string, 0, len(b.Commands)+1)
	for _, name := range b.Commands {
		names = append(names, "/"+name)
	}
	if b.Sign != "" {
		names = append(names, "the sign "+b.Sign)
	}
	return strings.Join(names, ", ")
}

type TakenNames struct {
	commands map[string]string
	signs    map[string]string
}

func (t *TakenNames) Take(extension string, brought BroughtNames) {
	for _, name := range brought.Commands {
		t.TakeName(name, CommandOf(extension))
	}
	if brought.Sign != "" {
		if t.signs == nil {
			t.signs = map[string]string{}
		}
		t.signs[brought.Sign] = extension
	}
}

func (t *TakenNames) TakeName(name, owner string) {
	if t.commands == nil {
		t.commands = map[string]string{}
	}
	if t.commands[name] == "" {
		t.commands[name] = owner
	}
}

func (t *TakenNames) Problem(own func(name string) bool, brought BroughtNames) string {
	for _, name := range brought.Commands {
		if own(name) {
			return fmt.Sprintf("can't bring /%s, which is %s", name, ZestsCommand)
		}
		if owner := t.commands[name]; owner != "" {
			return fmt.Sprintf("can't bring /%s, which is %s", name, owner)
		}
	}
	if extension := t.signs[brought.Sign]; extension != "" {
		return fmt.Sprintf("can't complete words after %s, which the extension %s already does", brought.Sign, extension)
	}
	return ""
}

func CommandOwner(active []ActiveExtension, name string) string {
	for _, e := range active {
		for _, c := range e.Commands {
			if c.Name == name {
				return e.Name
			}
		}
	}
	return ""
}

func (a Agents) Clashes(active []ActiveExtension) []string {
	var clashes []string
	for _, e := range a.Entries {
		if owner := CommandOwner(active, e.Name); owner != "" {
			clashes = append(clashes, fmt.Sprintf("%s: /%s is %s and doesn't start this agent; `/%s %s <task>` does", e.Name, e.Name, CommandOf(owner), AgentCommand, e.Name))
		}
	}
	return clashes
}
