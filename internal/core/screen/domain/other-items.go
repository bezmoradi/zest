package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	besideOthers   = "folder"
	othersShare    = 3
	maxOtherItems  = 16
	maxOtherForms  = 8
	maxOtherChars  = 200
	maxOtherName   = 32
	otherNameShape = "1 to 32 lowercase letters, digits and hyphens, starting with a letter"
	otherNameMark  = "/"
)

const (
	MaxScriptOutputBytes = 64 << 10
	ScriptsIsolateNotice = "[[ui.items]] are off under `--isolate`, where every answer would need a container of its own"
)

type ScriptRun struct {
	Cancelled bool
	Signal    string
	ExitCode  int
	Printed   string
	Said      string
}

type Missing struct {
	Name   string
	Hidden bool
}

type Question struct {
	Session  string
	Root     string
	ReadOnly bool
	Status   Status
}

func StatusForOthers(s Status) Status {
	s.Builder = Builder{}
	return s
}

type NamedText struct {
	Item string
	Text ShortText
}

type Reply struct {
	Texts       []NamedText
	NetworkUses int
}

type OtherKind string

const (
	OtherScript OtherKind = "script"
	OtherPanel  OtherKind = "panel"
	OtherView   OtherKind = "view"
	OtherAnswer OtherKind = "answer"

	OtherCommands    OtherKind = "command"
	OtherCompletions OtherKind = "completion"
)

type OtherRuns struct {
	Name        string
	Kind        OtherKind
	Runs        int
	NetworkUses int
	Stopped     bool
	Why         string
}

func CheckScriptName(name string, items []Item) error {
	if err := checkOtherName(name); err != nil {
		return err
	}
	if saysHowFree(name) {
		return fmt.Errorf("the name %q says how freely Zest may act; pick another name", name)
	}
	if slices.ContainsFunc(items, func(i Item) bool { return i.Name == name }) {
		return fmt.Errorf("the name %q belongs to one of Zest's own items (%s); pick another name", name, strings.Join(ItemNames(items), ", "))
	}
	if slices.Contains(slices.Concat(hideable(), fixedReports()), name) {
		return fmt.Errorf("the name %q belongs to a part of Zest's own screen; pick another name", name)
	}
	return nil
}

func CheckPanelItems(names []string) error {
	if len(names) < 1 || len(names) > maxOtherItems {
		return fmt.Errorf("describe declares %d items of a panel; it may declare 1 to %d", len(names), maxOtherItems)
	}
	for at, name := range names {
		if err := checkOtherName(name); err != nil {
			return fmt.Errorf("describe's panel: %w", err)
		}
		if slices.Contains(names[:at], name) {
			return fmt.Errorf("describe names the item %s twice", name)
		}
	}
	return nil
}

func checkOtherName(name string) error {
	if !validOtherName(name) {
		return fmt.Errorf("the item's name %q must be %s", name, otherNameShape)
	}
	return nil
}

func validOtherName(name string) bool {
	valid := name != "" && len(name) <= maxOtherName && name[0] >= 'a' && name[0] <= 'z'
	for _, r := range name {
		valid = valid && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
	}
	return valid
}

func nameable(name string) bool {
	extension, item, others := strings.Cut(name, otherNameMark)
	return checkOtherName(extension) == nil && (!others || checkOtherName(item) == nil)
}

func PanelItemName(extension, item string) string {
	return extension + otherNameMark + item
}

func firstLine(text string) ShortText {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.ReplaceAll(line, "\r", "")
	line = strings.TrimSpace(strings.ToValidUTF8(line, string(utf8.RuneError)))
	if line == "" {
		return ShortText{}
	}
	if runes := []rune(line); len(runes) > maxOtherChars {
		line = string(runes[:maxOtherChars])
	}
	return ShortText{Forms: []Form{{Text: line, Role: Muted, MayCut: true}}}
}

func (k OtherKind) Runs(isolated bool) bool {
	return !isolated || !slices.Contains([]OtherKind{OtherScript, OtherCommands, OtherCompletions}, k)
}

func ScriptReply(item string, run ScriptRun) (Reply, error) {
	switch {
	case run.Cancelled:
		return Reply{}, errors.New("it was stopped")
	case run.Signal != "":
		return Reply{}, fmt.Errorf("it ended with %s", run.Signal)
	case run.ExitCode != 0 && run.Said == "":
		return Reply{}, fmt.Errorf("it ended with exit code %d", run.ExitCode)
	case run.ExitCode != 0:
		return Reply{}, fmt.Errorf("it ended with exit code %d: %s", run.ExitCode, run.Said)
	}
	return Reply{Texts: []NamedText{{Item: item, Text: firstLine(run.Printed)}}}, nil
}

func (r Reply) Checked(items []string) (map[string]ShortText, error) {
	texts := make(map[string]ShortText, len(r.Texts))
	for _, given := range r.Texts {
		if !slices.Contains(items, given.Item) {
			return nil, fmt.Errorf("it answered for %q, which is none of its items", given.Item)
		}
		if _, twice := texts[given.Item]; twice {
			return nil, fmt.Errorf("it answered twice for %s", given.Item)
		}
		if err := checkOtherText(given.Text); err != nil {
			which := "its text"
			if strings.Contains(given.Item, otherNameMark) {
				which += " for " + given.Item
			}
			return nil, fmt.Errorf("%s: %w", which, err)
		}
		texts[given.Item] = given.Text
	}
	return texts, nil
}

func checkOtherText(text ShortText) error {
	if len(text.Forms) > maxOtherForms {
		return fmt.Errorf("it has %d forms, and at most %d are allowed", len(text.Forms), maxOtherForms)
	}
	for _, form := range text.Forms {
		if err := checkOtherForm(form); err != nil {
			return err
		}
	}
	return nil
}

func checkOtherForm(form Form) error {
	switch {
	case !slices.Contains(otherRoles(), form.Role):
		return fmt.Errorf("no role is called %q; the roles are %s", form.Role, listed(otherRoles()))
	case !utf8.ValidString(form.Text):
		return errors.New("it isn't UTF-8")
	case strings.ContainsAny(form.Text, "\r\n"):
		return errors.New("it isn't one line")
	case utf8.RuneCountInString(form.Text) > maxOtherChars:
		return fmt.Errorf("it has more than %d characters", maxOtherChars)
	}
	return nil
}

func otherRoles() []Role {
	return []Role{Plain, Muted, Active, Good, Warning}
}

func (l Layout) With(others []string) Layout {
	unnamed := slices.DeleteFunc(slices.Clone(others), func(name string) bool {
		return stands(l.Rows, name) || slices.Contains(l.Hidden, name)
	})
	if len(unnamed) == 0 {
		return l
	}
	l.Rows, l.Low = l.Rows.with(unnamed), l.Low.with(unnamed)
	return l
}

func (r Rows) with(others []string) Rows {
	above, below := slices.Clone(r.Above), slices.Clone(r.Below)
	for _, lines := range [][]Line{below, above} {
		for at := range lines {
			if side, found := lines[at].sideOf(besideOthers); found {
				lines[at].add(side, others, slices.Index(*lines[at].side(side), besideOthers)+1)
				return Rows{Above: above, Below: below}
			}
		}
	}
	if len(below) == 0 {
		below = []Line{{Rule: true}}
	}
	below[0].add(Left, others, 0)
	return Rows{Above: above, Below: below}
}

func (l *Line) add(side Side, others []string, at int) {
	names := l.side(side)
	*names = slices.Insert(slices.Clone(*names), at, others...)
	first := make([]Step, 0, 2*len(others))
	for _, name := range others {
		first = append(first, Step{Item: name, Share: othersShare})
	}
	for _, name := range slices.Backward(others) {
		first = append(first, Step{Item: name})
	}
	l.GivesWay = slices.Concat(first, l.GivesWay)
}

func (l Layout) Missing(items []Item, others, off []string) []Missing {
	missing := func(name string) bool {
		isOff := slices.ContainsFunc(off, func(o string) bool {
			return name == o || strings.HasSuffix(o, otherNameMark) && strings.HasPrefix(name, o)
		})
		return !isOff && !slices.Contains(others, name) && !slices.Contains(ItemNames(items), name)
	}
	var found []Missing
	for _, line := range slices.Concat(l.Rows.Above, l.Rows.Below) {
		for _, name := range line.Names() {
			if missing(name) {
				found = append(found, Missing{Name: name})
			}
		}
	}
	for _, name := range l.hiddenItems() {
		if missing(name) {
			found = append(found, Missing{Name: name, Hidden: true})
		}
	}
	return found
}

func (l Layout) hiddenItems() []string {
	return slices.DeleteFunc(slices.Clone(l.Hidden), func(name string) bool { return slices.Contains(hideable(), name) })
}
