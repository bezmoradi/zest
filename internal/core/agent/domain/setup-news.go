package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxNamedSetupChanges = 5
	maxSetupNameShown    = 60
)

type SetupKind string

const (
	SetupSkill        SetupKind = "skill"
	SetupInstructions SetupKind = "instruction files"
	SetupAgent        SetupKind = "agent"
	SetupCommandTool  SetupKind = "command tool"
	SetupHook         SetupKind = "hook"
	SetupExtension    SetupKind = "extension"
	SetupMCPServer    SetupKind = "MCP server"
	SetupSetting      SetupKind = "setting"
)

type SetupTiming int

const (
	SetupNotOnReload SetupTiming = iota
	SetupOnReload
	SetupWhenSaved
	SetupAtOnce
)

type SetupState int

const (
	SetupOn SetupState = iota
	SetupOff
	SetupFixedByFlag
	SetupKeptForSession
	SetupLeftOutByMode
	SetupToldApart
)

type SetupPart struct {
	Kind    SetupKind
	Name    string
	Key     string
	Content string
	When    SetupTiming
	State   SetupState
}

type SetupApplies struct {
	One     string
	Several string
}

type setupSubject struct {
	kind SetupKind
	name string
	key  string
}

type setupChangeKind int

const (
	setupAdded setupChangeKind = iota
	setupChanged
	setupGone
)

type setupChange struct {
	setupSubject
	change  setupChangeKind
	content string
}

type SetupChanges []setupChange

type SetupNews struct {
	inUse []SetupPart
	seen  []SetupPart
}

func (s Skills) SetupParts() []SetupPart {
	parts := make([]SetupPart, len(s.Entries))
	for i, e := range s.Entries {
		parts[i] = SetupPart{Kind: SetupSkill, Name: e.Name, Content: fmt.Sprintf("%q %q %t", e.Folder, e.Description, e.CommandOnly), When: SetupOnReload}
	}
	return parts
}

func (a Agents) SetupParts() []SetupPart {
	parts := make([]SetupPart, len(a.Entries))
	for i, e := range a.Entries {
		parts[i] = SetupPart{Kind: SetupAgent, Name: e.Name, Content: fmt.Sprintf("%q %q", e.Scope, e.Description), When: SetupOnReload}
	}
	return parts
}

func InstructionParts(block string) []SetupPart {
	if block == "" {
		return nil
	}
	return []SetupPart{{Kind: SetupInstructions, Content: block, When: SetupOnReload}}
}

func HookParts(hooks []Hook) []SetupPart {
	parts := make([]SetupPart, len(hooks))
	for i, h := range hooks {
		parts[i] = SetupPart{Kind: SetupHook, Name: string(h.Event), Content: fmt.Sprintf("%#v", h), When: SetupOnReload}
	}
	return parts
}

func (n *SetupNews) Uses(now []SetupPart) []SetupKind {
	inUse := n.usable(now)
	var changed []SetupKind
	for _, c := range setupChanges(n.inUse, inUse) {
		if !slices.Contains(changed, c.kind) {
			changed = append(changed, c.kind)
		}
	}
	n.inUse, n.seen = inUse, inUse
	return changed
}

func (n *SetupNews) usable(now []SetupPart) []SetupPart {
	inUse := thoseOn(now)
	for _, old := range n.inUse {
		if part, found := partOf(old.subject(), inUse); found && part.When == SetupNotOnReload || !found && old.Kind == SetupSetting {
			inUse = withContents(old.subject(), inUse, n.inUse)
		}
	}
	return inUse
}

func (n *SetupNews) UsesOwn(now []SetupPart) {
	inUse := n.usable(now)
	for _, c := range setupChanges(n.inUse, inUse) {
		if c.kind.inFolder() {
			n.seen = withContents(c.setupSubject, n.seen, inUse)
		}
	}
	n.inUse = inUse
}

func (n *SetupNews) UsesSettings(now []SetupPart) {
	for _, part := range now {
		if part.When == SetupAtOnce {
			n.inUse = withContents(part.subject(), n.inUse, now)
		}
	}
}

func (n *SetupNews) Saved(before, after []SetupPart) {
	before, after = thoseOn(before), thoseOn(after)
	for _, c := range setupChanges(before, after) {
		of := c.setupSubject
		switch {
		case of.kind == SetupHook:
			n.seen = withSavedHooks(of, n.seen, before, after)
			continue
		case of.kind != SetupSetting && !slices.Equal(contentsOf(n.seen)[of], contentsOf(before)[of]):
			continue
		}
		n.seen = withContents(of, n.seen, after)
		if part, found := partOf(of, after); found && part.When >= SetupWhenSaved {
			n.inUse = withContents(of, n.inUse, after)
		}
	}
}

func (n *SetupNews) Since(now []SetupPart) SetupChanges {
	told, changes := setupChanges(n.inUse, n.seen), setupChanges(n.inUse, thoseOn(now))
	seen := thoseOn(now)
	for _, old := range n.seen {
		if part, found := partOf(old.subject(), now); found && !part.waits() || !found && old.Kind == SetupSetting {
			seen = withContents(old.subject(), seen, n.seen)
		}
	}
	n.seen = seen
	return slices.DeleteFunc(without(changes, told), func(c setupChange) bool {
		part, found := partOf(c.setupSubject, now)
		return found && !part.waits()
	})
}

func (c SetupChanges) Line(file, folders SetupApplies) string {
	if len(c) == 0 {
		return ""
	}
	sorted := make(SetupChanges, len(c))
	applies := folders
	for i, change := range c {
		sorted[i] = setupChange{setupSubject: change.setupSubject, change: change.change}
		if !change.kind.inFolder() {
			applies = file
		}
	}
	slices.SortStableFunc(sorted, func(a, b setupChange) int { return cmp.Compare(a.change, b.change) })
	sorted = slices.Compact(sorted)
	named := sorted[:min(len(sorted), maxNamedSetupChanges)]
	names := map[setupChangeKind][]string{}
	for _, change := range named {
		names[change.change] = append(names[change.change], change.shown())
	}
	line := changeParts(names[setupAdded], names[setupChanged], names[setupGone])
	if more := len(sorted) - len(named); more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	if len(sorted) > 1 {
		return line + " · " + applies.Several
	}
	return line + " · " + applies.One
}

func (k SetupKind) inFolder() bool {
	return k == SetupSkill || k == SetupAgent || k == SetupInstructions
}

func (s setupSubject) shown() string {
	return strings.TrimSpace(string(s.kind) + " " + cutTo(s.name, maxSetupNameShown))
}

func cutTo(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most]) + "…"
}

func setupChanges(before, now []SetupPart) SetupChanges {
	was, is := contentsOf(before), contentsOf(now)
	var out SetupChanges
	seen := map[setupSubject]bool{}
	for _, part := range slices.Concat(now, before) {
		of := part.subject()
		if seen[of] {
			continue
		}
		seen[of] = true
		notInBoth := len(was[of]) == 0 || len(is[of]) == 0
		if slices.Equal(was[of], is[of]) || notInBoth && of.kind == SetupSetting {
			continue
		}
		left, came := without(was[of], is[of]), without(is[of], was[of])
		if len(left)+len(came) == 0 {
			out = append(out, setupChange{of, setupChanged, strings.Join(is[of], "\n")})
		}
		changed := min(len(left), len(came))
		for i, content := range came {
			change := setupAdded
			if i < changed {
				change = setupChanged
			}
			out = append(out, setupChange{of, change, content})
		}
		for _, content := range left[changed:] {
			out = append(out, setupChange{of, setupGone, content})
		}
	}
	return out
}

func (p SetupPart) waits() bool {
	return p.When != SetupNotOnReload && (p.State == SetupOn || p.State == SetupOff)
}

func (p SetupPart) subject() setupSubject {
	return setupSubject{kind: p.Kind, name: p.Name, key: p.Key}
}

func thoseOn(parts []SetupPart) []SetupPart {
	return slices.DeleteFunc(slices.Clone(parts), func(p SetupPart) bool { return p.State == SetupOff })
}

func partOf(of setupSubject, parts []SetupPart) (SetupPart, bool) {
	at := slices.IndexFunc(parts, func(p SetupPart) bool { return p.subject() == of })
	if at < 0 {
		return SetupPart{}, false
	}
	return parts[at], true
}

func contentsOf(parts []SetupPart) map[setupSubject][]string {
	contents := map[setupSubject][]string{}
	for _, p := range parts {
		contents[p.subject()] = append(contents[p.subject()], p.Content)
	}
	return contents
}

func without[S ~[]E, E comparable](all, taken S) S {
	left := slices.Clone(all)
	for _, item := range taken {
		if at := slices.Index(left, item); at >= 0 {
			left = slices.Delete(left, at, at+1)
		}
	}
	return left
}

func withContents(of setupSubject, parts, from []SetupPart) []SetupPart {
	isOther := func(p SetupPart) bool { return p.subject() != of }
	kept := slices.DeleteFunc(slices.Clone(parts), func(p SetupPart) bool { return !isOther(p) })
	return slices.Concat(kept, slices.DeleteFunc(slices.Clone(from), isOther))
}

func withSavedHooks(of setupSubject, seen, before, after []SetupPart) []SetupPart {
	isOther := func(p SetupPart) bool { return p.subject() != of }
	was, is := slices.DeleteFunc(slices.Clone(before), isOther), slices.DeleteFunc(slices.Clone(after), isOther)
	return slices.Concat(without(seen, without(was, is)), without(is, was))
}
