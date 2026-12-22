package domain

import "slices"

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

type Told struct {
	ReadOnly bool
	Builder  bool
	Web      WebSwitch
	Date     string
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
