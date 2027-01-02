package domain

import "slices"

const (
	InterruptedText    = "Not run (interrupted): the session ended before this call was decided or started, so it never ran."
	outcomeUnknownText = "Outcome unknown: Zest stopped while this action was running, so its result wasn't recorded. It may have run completely, partly or not at all; check its effects before you run it again."
	editNotAppliedText = "Not run (interrupted): Zest stopped before it wrote this edit, so the file is unchanged."
	editAppliedText    = "Applied: Zest stopped right after it wrote this edit, before it recorded the result; the file holds the edited text."
	editChangedDetail  = "The file now holds neither the text from before the edit nor the edited text, so something else changed it; read it before you edit it again."
	editUnreadDetail   = "Zest couldn't read the file to check whether the edit was written."
	notRunInterrupted  = "interrupted"
)

type Verdict int

const (
	VerdictNeverRan Verdict = iota + 1
	VerdictCheckProcess
	VerdictUnknown
	VerdictCheckFile
)

func Classify(p PendingCall) Verdict {
	switch p.State {
	case StateToolLaunched:
		return VerdictCheckProcess
	case StateEditWriting:
		return VerdictCheckFile
	case StateToolStarted:
		if p.HasAction && p.Action.Kind == ActionShell && p.Action.Operation == ShellStop {
			return VerdictUnknown
		}
		if p.HasAction && slices.Contains([]string{ActionCommand, ActionEdit, ActionSkill, ActionRead, ActionSearch, ActionExplore, ActionShell, ActionQuestion}, p.Action.Kind) {
			return VerdictNeverRan
		}
		return VerdictUnknown
	}
	return VerdictNeverRan
}

func NeverRanResult(p PendingCall) Result {
	if p.State == StateToolStarted && p.HasAction && p.Action.Kind == ActionEdit {
		return Result{Status: ResultNotRun, NotRun: notRunInterrupted, Content: editNotAppliedText, IsError: true}
	}
	return InterruptedResult()
}

func InterruptedResult() Result {
	return Result{Status: ResultNotRun, NotRun: notRunInterrupted, Content: InterruptedText, IsError: true}
}

func EditResult(p PendingCall, exists bool, sha256 string, readErr error) Result {
	switch {
	case readErr != nil || !p.HasAction || p.Action.Path == "":
		return OutcomeUnknownResult(editUnreadDetail)
	case exists && sha256 == p.Hashes.After:
		return Result{Status: ResultCompleted, Content: editAppliedText}
	case !exists && p.Hashes.Before == "", exists && p.Hashes.Before != "" && sha256 == p.Hashes.Before:
		return Result{Status: ResultNotRun, NotRun: notRunInterrupted, Content: editNotAppliedText, IsError: true}
	}
	return OutcomeUnknownResult(editChangedDetail)
}

func OutcomeUnknownResult(detail string) Result {
	text := outcomeUnknownText
	if detail != "" {
		text += " " + detail
	}
	return Result{Status: ResultOutcomeUnknown, Content: text, IsError: true}
}

func RecoveryEntry(p PendingCall, rec Recovery) Entry {
	rec.State = p.State
	if rec.Launch == (Launch{}) {
		rec.Launch = p.Launch
	}
	return Entry{Type: RecordRecovery, CallID: p.Call.ID, ParentCallID: p.ParentCallID, Agent: p.Agent, Recovery: rec}
}

func SamePending(last *Recovery, next Recovery) bool {
	return last != nil && last.Pending && next.Pending && last.Identity == next.Identity && last.Launch == next.Launch
}

func SameAction(a, b Action) bool {
	if a.Kind != b.Kind || a.Tool != b.Tool {
		return false
	}
	switch a.Kind {
	case ActionCommand:
		return a.Command == b.Command
	case ActionEdit:
		return a.Path == b.Path && a.OldText == b.OldText && a.NewText == b.NewText
	case ActionMCP, ActionExtension:
		return a.Server == b.Server && a.Name == b.Name && a.Args == b.Args
	}
	return false
}

func MayHaveRun(a Action, status ResultStatus) bool {
	switch status {
	case ResultOutcomeUnknown:
		return true
	case ResultTimedOut, ResultCancelled:
		return a.Kind == ActionMCP
	}
	return false
}

func unsureActions(entries []Entry) []Action {
	var unsure []Action
	requested := map[string]Action{}
	for _, e := range entries {
		status := ResultStatus("")
		switch {
		case e.Type == RecordToolRequested:
			requested[e.CallID] = e.Action
		case e.Type == RecordToolCompleted:
			status = e.Result.Status
		case e.Type == RecordRecovery && !e.Recovery.Pending:
			status = e.Recovery.Result.Status
		}
		if a, ok := requested[e.CallID]; ok && MayHaveRun(a, status) {
			unsure = append(unsure, a)
		}
	}
	return unsure
}

type RunningCall struct {
	CallID       string
	ParentCallID string
	Agent        string
	Action       Action
	Launch       Launch
	Identity     string
}
