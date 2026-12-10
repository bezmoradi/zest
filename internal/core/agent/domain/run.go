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
)

type LimitKind string

const (
	LimitNone      LimitKind = ""
	LimitTurns     LimitKind = "max_turns"
	LimitToolCalls LimitKind = "max_tool_calls"
	LimitCost      LimitKind = "max_run_cost_usd"
)

const (
	ExitSuccess     = 0
	ExitError       = 1
	ExitUsage       = 2
	ExitNoApproval  = 3
	ExitLimit       = 4
	ExitCannotGoOn  = 5
	ExitInterrupted = 130
)

type RunEnd struct {
	Reason           EndReason
	Limit            LimitKind
	Message          string
	NoChannelDenials int
	ExitCode         int
}
