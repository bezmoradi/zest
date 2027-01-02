package parts

import (
	"strconv"
	"strings"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	shownFolders = 3
	outerFolders = "…/"
	defaultForm  = "default"
	effortForm   = "effort"
	stepForm     = "step"
	shortStep    = 20
	between      = " · "
)

func Items() []screen.Item {
	return []screen.Item{
		{Name: "folder", Draw: folder},
		{Name: "model", Forms: []string{defaultForm, effortForm}, Draw: model},
		{Name: "context", Draw: context},
		{Name: "cost", Draw: cost},
		{Name: "shells", Draw: shells},
		{Name: "draft", Draw: draft},
		{Name: "builder", Forms: []string{stepForm}, Draw: builder},
		{Name: "builder-keys", Draw: builderKeys},
	}
}

func folder(s screen.Status) screen.ShortText {
	label := s.Folder
	names := strings.FieldsFunc(label, func(r rune) bool { return r == '/' })
	if len(names) > shownFolders+1 {
		label = outerFolders + strings.Join(names[len(names)-shownFolders:], "/")
	}
	forms := []screen.Form{{Text: label, Role: screen.Muted}}
	_, inner, nested := strings.Cut(strings.TrimPrefix(label, outerFolders), "/")
	for nested {
		forms = append(forms, screen.Form{Text: outerFolders + inner, Role: screen.Muted})
		_, inner, nested = strings.Cut(inner, "/")
	}
	name := label[strings.LastIndex(label, "/")+1:]
	return screen.ShortText{Forms: append(forms, screen.Form{Text: name, Role: screen.Muted, MayCut: true})}
}

func model(s screen.Status) screen.ShortText {
	var forms []screen.Form
	switch {
	case s.Effort != "":
		forms = append(forms, screen.Form{Name: effortForm, Text: s.Model + " (" + s.Effort + ")", Role: screen.Active})
	case s.HasEffortLevels:
		forms = append(forms, screen.Form{Name: defaultForm, Text: s.Model + " (default)", Role: screen.Active})
	}
	return screen.ShortText{Forms: append(forms, screen.Form{Text: s.Model, Role: screen.Active})}
}

func context(s screen.Status) screen.ShortText {
	if !s.Context.Shown {
		return screen.ShortText{}
	}
	role := screen.Muted
	if s.Context.NearlyFull {
		role = screen.Warning
	}
	return only(strconv.FormatInt(s.Context.Percent, 10)+"% context", role)
}

func cost(s screen.Status) screen.ShortText {
	switch {
	case s.Cost.Unknown:
		return only(s.Cost.Plan, screen.Muted)
	case s.Cost.Limit != "":
		return only("run "+s.Cost.Run+" of "+s.Cost.Limit, screen.Muted)
	}
	return only(s.Cost.Session, screen.Muted)
}

func shells(s screen.Status) screen.ShortText {
	switch s.Shells {
	case 0:
		return screen.ShortText{}
	case 1:
		return only("1 shell", screen.Plain)
	}
	return only(strconv.Itoa(s.Shells)+" shells", screen.Plain)
}

func draft(s screen.Status) screen.ShortText {
	if !s.DraftKept {
		return screen.ShortText{}
	}
	return only("draft kept", screen.Active)
}

func builder(s screen.Status) screen.ShortText {
	b := s.Builder
	if b.State == "" {
		return screen.ShortText{}
	}
	var forms []screen.Form
	add := func(name, step string, facts ...string) {
		text := strings.Join(append([]string{"⊞ builder" + step}, nonEmpty(facts)...), between)
		if len(forms) == 0 || forms[len(forms)-1].Text != text {
			forms = append(forms, screen.Form{Name: name, Text: text, Role: screen.Active})
		}
	}
	for _, size := range []int{len(b.State), 40, 30} {
		if len([]rune(b.State)) > shortStep {
			add(stepForm, ": "+shortened(b.State, size), b.Took, b.Cost)
		}
	}
	add("", ": "+shortened(b.State, shortStep), b.Took, b.Cost)
	for _, size := range []int{shortStep, 15, 10} {
		add("", ": "+shortened(b.State, size), b.Took)
	}
	add("", "", b.Took)
	return screen.ShortText{Forms: forms}
}

func shortened(text string, size int) string {
	letters := []rune(text)
	if len(letters) <= size {
		return text
	}
	return strings.TrimRight(string(letters[:size-1]), " ") + "…"
}

func nonEmpty(texts []string) []string {
	var out []string
	for _, text := range texts {
		if text != "" {
			out = append(out, text)
		}
	}
	return out
}

func builderKeys(s screen.Status) screen.ShortText {
	b, waiting := s.Builder, ""
	switch b.Corrections {
	case 0:
	case 1:
		waiting = "1 correction waiting"
	default:
		waiting = strconv.Itoa(b.Corrections) + " corrections waiting"
	}
	var forms []screen.Form
	for _, texts := range [][]string{{waiting, b.Keys}, {waiting, b.FewerKeys}, {b.FewerKeys}, {waiting}} {
		if text := strings.Join(nonEmpty(texts), between); text != "" {
			forms = append(forms, screen.Form{Text: text, Role: screen.Muted})
		}
	}
	return screen.ShortText{Forms: forms}
}

func only(text string, role screen.Role) screen.ShortText {
	return screen.ShortText{Forms: []screen.Form{{Text: text, Role: role}}}
}
