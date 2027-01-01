package domain

type Limits struct {
	MaxTurns           int
	MaxToolCalls       int
	MaxRunCostMicroUSD int64
}

type EndReason int

const (
	EndFinished EndReason = iota + 1
	EndLimit
	EndOutputLimit
	EndRefused
	EndContextLimit
	EndResponseInterrupted
	EndUnexpectedStop
	EndError
	EndCancelled
	EndCompactionFailed
)

type LimitKind string

const (
	LimitNone      LimitKind = ""
	LimitTurns     LimitKind = "max_turns"
	LimitToolCalls LimitKind = "max_tool_calls"
	LimitCost      LimitKind = "max_run_cost_usd"
	LimitRepeats   LimitKind = "repeated_tool_call"
)

const (
	ExitSuccess     = 0
	ExitError       = 1
	ExitUsage       = 2
	ExitNoApproval  = 3
	ExitLimit       = 4
	ExitCannotGoOn  = 5
	ExitSerious     = 6
	ExitInterrupted = 130
)

type RunEnd struct {
	Reason           EndReason
	Limit            LimitKind
	Message          string
	Own              []string
	NoChannelDenials int
	SeriousFindings  int
	Unasked          []Unasked
	CheckFiles       CheckFiles
	ExitCode         int
	Resendable       bool
	Unsaved          string
	ModelNotFound    bool
}

func (e RunEnd) Cause() string {
	switch {
	case e.Reason == EndResponseInterrupted:
		return "the provider broke off its answer (" + e.Message + ")"
	case e.Message == "":
		return e.Reason.String()
	}
	return e.Message
}

func CancelledEnd() RunEnd {
	end := RunEnd{Reason: EndCancelled, Message: "cancelled"}
	end.ExitCode = ExitCodeFor(end)
	return end
}

func (e RunEnd) CanResend() bool {
	return e.Resendable || Retryable(e.Reason.String())
}

var endReasonNames = map[EndReason]string{
	EndFinished:            "finished",
	EndLimit:               "limit",
	EndOutputLimit:         "output_limit",
	EndRefused:             "refused",
	EndContextLimit:        "context_limit",
	EndResponseInterrupted: "response_interrupted",
	EndUnexpectedStop:      "unexpected_stop",
	EndError:               "error",
	EndCancelled:           "cancelled",
	EndCompactionFailed:    "compaction_failed",
}

func (r EndReason) String() string {
	if name, ok := endReasonNames[r]; ok {
		return name
	}
	return "unknown"
}
