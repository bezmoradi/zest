package services

import (
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	notesTool         = "notes"
	notesNudgePercent = 85
)

func (rn *run) keepsNotes() bool {
	if rn.deps.Notes == nil || rn.deps.Tools == nil {
		return false
	}
	_, ok := rn.deps.Tools.Lookup(notesTool)
	return ok
}

func (rn *run) notesBlock() string {
	if !rn.keepsNotes() {
		return ""
	}
	text, err := rn.deps.Notes.Notes(rn.cfg.SessionID)
	if err != nil {
		rn.notesWarning = fmt.Sprintf("the session notes couldn't be read, so they weren't sent again: %v", err)
		return ""
	}
	return session.NotesBlock(text)
}

func (rn *run) warnNotes() error {
	if rn.notesWarning == "" {
		return nil
	}
	text := rn.notesWarning
	rn.notesWarning = ""
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: text})
}

func (rn *run) nudgeNotesIfDue() error {
	if rn.notesNudged || !rn.keepsNotes() || len(rn.messages) == 0 || rn.messages[len(rn.messages)-1].Role != conversation.RoleUser {
		return nil
	}
	trigger := rn.deps.Provider.CompactionTrigger(rn.cfg.Model)
	if trigger == 0 {
		return nil
	}
	if estimate, _ := rn.nextRequestSize(); estimate*100 < trigger*notesNudgePercent {
		return nil
	}
	if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: session.NotesNudge}); err != nil {
		return err
	}
	rn.messages = append(rn.messages, conversation.UserMessage(session.NotesNudge, nil))
	rn.notesNudged = true
	return nil
}
