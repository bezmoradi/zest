package services

import (
	"fmt"
	"slices"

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

func (rn *run) notesBlock(resent bool) string {
	if !rn.keepsNotes() {
		return ""
	}
	text, err := rn.deps.Notes.Notes(rn.cfg.SessionID)
	if err != nil {
		rn.notesWarning = fmt.Sprintf("the session notes couldn't be read, so they weren't sent again: %v", err)
		return ""
	}
	return session.NotesBlock(text, resent)
}

func (rn *run) warnNotes() error {
	if rn.notesWarning == "" {
		return nil
	}
	text := rn.notesWarning
	rn.notesWarning = ""
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: text})
}

func (rn *run) nudgeNotesIfDue() bool {
	if rn.notesNudged || !rn.keepsNotes() || !afterToolResults(rn.messages) || rn.awaitsServerTool() {
		return false
	}
	trigger := rn.deps.Provider.CompactionTrigger(rn.cfg.Model)
	if trigger == 0 {
		return false
	}
	if estimate, _ := rn.nextRequestSize(); estimate*100 < trigger*notesNudgePercent {
		return false
	}
	rn.messages = append(rn.messages, conversation.UserMessage(session.NotesNudge, nil))
	rn.notesNudged, rn.nudgePending = true, true
	return true
}

func (rn *run) settleNudge(sent bool) error {
	rn.nudgePending = false
	if !sent {
		rn.messages = rn.messages[:len(rn.messages)-1]
		rn.notesNudged = false
		return nil
	}
	return rn.record(session.Entry{Type: session.RecordUserMessage, Text: session.NotesNudge, FromZest: true})
}

func afterToolResults(messages []conversation.Message) bool {
	for _, m := range slices.Backward(messages) {
		if m.Role != conversation.RoleUser {
			return false
		}
		if slices.ContainsFunc(m.Blocks, func(b conversation.Block) bool { return b.Kind == conversation.BlockToolResult }) {
			return true
		}
	}
	return false
}
