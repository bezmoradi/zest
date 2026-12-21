package notes

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name           = "notes"
	MaxChars       = 16000
	MaxAgreedChars = 16000
	maxInputBytes  = 4 * (MaxChars + MaxAgreedChars)
	schema         = `{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`
	description    = "Replaces this session's notes with `text`. The notes are your own record of the task, kept outside the conversation: Zest sends them to you again after every compaction and when the session is resumed, so what you write here survives when older messages are summarized. " +
		"Keep them current: update them when the user agrees, corrects or asks for something, when you finish a step or find a cause, and whenever Zest says the conversation will be compacted soon. " +
		"Use these headings, leaving out any that would be empty: ## Goal; ## How the user asked for the work to be done; ## Agreed; ## Replaced agreements; ## Suggested, not agreed; ## Assumed; ## Open questions; ## Done (each with its evidence, such as a command and its result); ## Next steps; ## Gotchas; ## Files that matter (paths, with the line ranges that matter). " +
		"Write each agreed entry on one line with a number of its own, starting at A1 and never reused: `- A1: ` then what was agreed, then the user's words, quoted exactly as they wrote them, never corrected for typos or speech-to-text. When your reading of the user's words is a guess, ask the user instead of recording it as agreed. " +
		"An agreed entry is never reworded or removed: when an agreement changes, add the new version under the next number and move the old line, word for word, under ## Replaced agreements as `- A1 (replaced by A4): ` followed by its old text. Zest refuses notes that leave out or reword an agreed entry, and names the entry. " +
		"Keep apart what the user asked for, what was only suggested or asked about, and what you assumed: a question or a suggestion is not an instruction, and a correction changes only what it names. " +
		"Write facts, not instructions to yourself, and no secrets. The agreed entries may take up to 16000 characters, and the rest of the notes up to 16000 more: collapse finished items to one line and drop what no longer matters."
)

type Tool struct {
	store     ports.SessionNotes
	sessionID func() string
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Text *string `json:"text"`
}

func New(store ports.SessionNotes, sessionID func() string) (*Tool, error) {
	if store == nil || sessionID == nil {
		return nil, errors.New("notes tool: store or session not configured")
	}
	return &Tool{store: store, sessionID: sessionID}, nil
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: Name, Description: description, InputSchema: []byte(schema), Role: conversation.RolePlanning}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in input
	if err := toolinput.Decode(raw, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Text == nil {
		return domain.PreparedCall{}, errors.New(`"text" is missing or null`)
	}
	agreed, err := domain.ParseAgreements(*in.Text)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	if agreed.Chars > MaxAgreedChars {
		return domain.PreparedCall{}, fmt.Errorf("the agreed entries are %d characters, over the %d-character limit for agreed entries. They can't be shortened or removed, so record no more agreements in the notes and tell the user the notes are full", agreed.Chars, MaxAgreedChars)
	}
	if n := utf8.RuneCountInString(*in.Text) - agreed.Chars; n > MaxChars {
		return domain.PreparedCall{}, fmt.Errorf("the notes are %d characters, over the %d-character limit, not counting the agreed entries: collapse finished items to one line and drop what no longer matters, then send them again", n, MaxChars)
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   Name,
		Action: permission.Action{Kind: permission.ActionNotes, Tool: Name, Notes: *in.Text},
	}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, _ domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionNotes || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("notes tool: call %s is not a notes update", call.CallID)
	}
	if ctx.Err() != nil {
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled before the notes were saved", IsError: true}, nil
	}
	previous, err := t.store.Notes(t.sessionID())
	if err != nil {
		return notSaved("the saved notes couldn't be read to check their agreed entries: " + err.Error()), nil
	}
	if err := keepsAgreements(previous, call.Action.Notes); err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: err.Error(), IsError: true}, nil
	}
	if err := t.store.SetNotes(t.sessionID(), call.Action.Notes); err != nil {
		return notSaved(err.Error()), nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: fmt.Sprintf("Saved the session notes (%d characters).", utf8.RuneCountInString(call.Action.Notes))}, nil
}

func keepsAgreements(previous, next string) error {
	before, err := domain.ParseAgreements(previous)
	if err != nil {
		return fmt.Errorf("the notes weren't saved: the saved notes' agreed entries couldn't be read: %w", err)
	}
	after, err := domain.ParseAgreements(next)
	if err != nil {
		return err
	}
	return domain.CheckAgreementsKept(before, after)
}

func notSaved(reason string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: "the notes weren't saved: " + reason, Summary: reason, IsError: true}
}
