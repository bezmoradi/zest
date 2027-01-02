package domain

import (
	"cmp"
	"slices"
)

type Mode string

const (
	ModeUnchanged Mode = ""
	ModeNormal    Mode = "normal"
	ModeReadOnly  Mode = "read_only"
	ModeBuilder   Mode = "builder"
)

func (m Mode) Valid() bool {
	switch m {
	case ModeUnchanged, ModeNormal, ModeReadOnly, ModeBuilder:
		return true
	}
	return false
}

type GuideSent struct {
	Skills       string
	Instructions string
}

type Told struct {
	ReadOnly bool
	Builder  bool
	Web      WebSwitch
	Date     string
	Tools    ToolChanges
	Guide    GuideSent
}

func (t Told) After(messages []Message) Told {
	for _, m := range messages {
		switch m.Mode {
		case ModeUnchanged:
		case ModeNormal:
			t.ReadOnly, t.Builder = false, false
		case ModeReadOnly:
			t.ReadOnly = true
		case ModeBuilder:
			t.ReadOnly, t.Builder = false, true
		}
		if m.Web != WebUnchanged {
			t.Web = m.Web
		}
		t.Tools = t.Tools.Then(m.Tools)
		t.Guide.Skills = cmp.Or(m.Guide.Skills, t.Guide.Skills)
		t.Guide.Instructions = cmp.Or(m.Guide.Instructions, t.Guide.Instructions)
		if m.Date != "" {
			t.Date = m.Date
		}
	}
	return t
}

func (t Told) WebOn(declared bool) bool {
	if t.Web == WebUnchanged {
		return declared
	}
	return t.Web == WebTurnedOn
}

func ModeTold(messages []Message) bool {
	return slices.ContainsFunc(messages, func(m Message) bool { return m.Mode != ModeUnchanged })
}

func DateTold(messages []Message) bool {
	return slices.ContainsFunc(messages, func(m Message) bool { return m.Date != "" })
}
