package domain

import "fmt"

type NotesDoubt int

const (
	NotesCertain NotesDoubt = iota
	NotesCutOff
	NotesChangedOutside
)

type ForkedNotes struct {
	Text  string
	Doubt NotesDoubt
}

type savedNotes struct {
	text    string
	cutOff  string
	unknown bool
}

func (s savedNotes) matches(file string) bool {
	return file == s.text || s.unknown && file == s.cutOff
}

func NotesAt(entries []Entry, at int64, agent, file string, read func(input []byte) (string, error)) (ForkedNotes, error) {
	var now, before savedNotes
	changedLater := false
	inputs, requested := map[string][]byte{}, map[string]string{}
	for _, e := range entries {
		if e.Agent != agent || agent == "" && e.ParentCallID != "" {
			continue
		}
		switch e.Type {
		case RecordAssistantMessage:
			for _, c := range e.Assistant.Message.ToolCalls() {
				inputs[c.ID] = c.Input
			}
		case RecordToolRequested:
			delete(requested, e.CallID)
			if e.Action.Kind != ActionNotes {
				continue
			}
			text, err := read(inputs[e.CallID])
			if err != nil {
				return ForkedNotes{}, fmt.Errorf("record %d: reading the notes of call %s: %w", e.Seq, e.CallID, err)
			}
			requested[e.CallID] = text
		case RecordToolCompleted, RecordRecovery:
			text, ok := requested[e.CallID]
			if !ok {
				continue
			}
			switch {
			case e.completes():
				now = savedNotes{text: text}
			case e.Type == RecordRecovery && e.Recovery.Result.Status == ResultOutcomeUnknown:
				now.cutOff, now.unknown = text, true
			default:
				continue
			}
			if e.Seq < at {
				before = now
			} else {
				changedLater = true
			}
		}
	}
	notes := ForkedNotes{Text: before.text}
	switch {
	case !now.matches(file):
		notes.Doubt = NotesChangedOutside
	case before.unknown && !changedLater:
		notes.Text = file
	case before.unknown:
		notes.Doubt = NotesCutOff
	}
	return notes, nil
}
