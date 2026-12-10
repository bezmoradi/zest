package domain

const (
	InterruptedText    = "Not run (interrupted): the session ended before this call was decided or started, so it never ran."
	outcomeUnknownText = "Outcome unknown: Zest stopped while this action was running, so its result wasn't recorded. It may have run completely, partly or not at all; check its effects before you run it again."
)

type Verdict int

const (
	VerdictNeverRan Verdict = iota + 1
	VerdictCheckProcess
	VerdictUnknown
)

func Classify(p PendingCall) Verdict {
	switch p.State {
	case StateToolLaunched:
		return VerdictCheckProcess
	case StateToolStarted:
		if p.HasAction && p.Action.Kind == ActionCommand {
			return VerdictNeverRan
		}
		return VerdictUnknown
	}
	return VerdictNeverRan
}

func InterruptedResult() Result {
	return Result{Status: ResultNotRun, NotRun: "interrupted", Content: InterruptedText, IsError: true}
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
	return Entry{Type: RecordRecovery, CallID: p.Call.ID, Recovery: rec}
}

func SamePending(last *Recovery, next Recovery) bool {
	return last != nil && last.Pending && next.Pending && last.Identity == next.Identity && last.Launch == next.Launch
}

func SameAction(a, b Action) bool {
	return a.Kind == b.Kind && a.Tool == b.Tool && a.Command == b.Command
}

type RunningCall struct {
	CallID   string
	Action   Action
	Launch   Launch
	Identity string
}
