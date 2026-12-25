package domain

import (
	"fmt"
	"math"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	wakeHeld         = "a watched background command has news, but no turn starts for it"
	WakeNoLongerFits = wakeHeld + ": the conversation no longer fits the model's context window. /compact makes room, and the model then gets the news; /new starts a new session."
	wakeNextTurn     = ". The next turn, such as the one your next message starts, brings the model the news."
	WakeAfterStop    = wakeHeld + " now, because the last request didn't finish" + wakeNextTurn
	WakeAfterOpening = wakeHeld + " now, because it came while the session you stopped was opening" + wakeNextTurn
	WakeAfterSwitch  = wakeHeld + " now, because it came before you switched the model" + wakeNextTurn
)

type Budget struct {
	limits       Limits
	turns        int
	toolCalls    int
	costMicroUSD int64
	refusedCall  bool
	repeated     bool
}

func NewBudget(limits Limits) *Budget {
	return &Budget{limits: limits}
}

func (b *Budget) UseLimits(limits Limits) {
	b.limits = limits
}

func (b *Budget) BeforeRequest() LimitKind {
	if b.limits.MaxTurns > 0 && b.turns >= b.limits.MaxTurns {
		return LimitTurns
	}
	return b.costHit()
}

func (b *Budget) BeforeToolCall() LimitKind {
	if b.toolCallsUsed() {
		b.refusedCall = true
		return LimitToolCalls
	}
	return b.costHit()
}

func (b *Budget) toolCallsUsed() bool {
	return b.limits.MaxToolCalls > 0 && b.toolCalls >= b.limits.MaxToolCalls
}

func (b *Budget) StopForRepeats() {
	b.repeated = true
}

func (b *Budget) beforeWake() LimitKind {
	if b.repeated {
		return LimitRepeats
	}
	if b.refusedCall && b.toolCallsUsed() {
		return LimitToolCalls
	}
	return b.BeforeRequest()
}

func (b *Budget) OverCost() bool {
	return b.costHit() != LimitNone
}

func (b *Budget) costHit() LimitKind {
	if b.limits.MaxRunCostMicroUSD > 0 && b.costMicroUSD >= b.limits.MaxRunCostMicroUSD {
		return LimitCost
	}
	return LimitNone
}

func (b *Budget) CountReply() {
	b.turns++
}

func (b *Budget) CountToolCall() {
	b.toolCalls++
}

func (b *Budget) AddCost(microUSD int64) {
	if microUSD <= 0 {
		return
	}
	if b.costMicroUSD > math.MaxInt64-microUSD {
		b.costMicroUSD = math.MaxInt64
		return
	}
	b.costMicroUSD += microUSD
}

func (b *Budget) CostMicroUSD() int64 {
	return b.costMicroUSD
}

func (b *Budget) CostLeft() int64 {
	if b.limits.MaxRunCostMicroUSD <= 0 {
		return 0
	}
	return max(b.limits.MaxRunCostMicroUSD-b.costMicroUSD, 1)
}

func (b *Budget) HelperLimits() Limits {
	return Limits{MaxTurns: b.limits.MaxTurns, MaxToolCalls: b.limits.MaxToolCalls, MaxRunCostMicroUSD: b.CostLeft()}
}

func HelperLimitName(kind LimitKind, limits Limits) string {
	switch kind {
	case LimitTurns:
		return "its limit of " + CountOf(limits.MaxTurns, "reply", "replies")
	case LimitToolCalls:
		return "its limit of " + CountOf(limits.MaxToolCalls, "tool call", "tool calls")
	case LimitCost:
		return "the run's spending limit"
	}
	return "a limit"
}

func (b *Budget) Describe(kind LimitKind) string {
	switch kind {
	case LimitTurns:
		return fmt.Sprintf("the run stopped at its limit of model replies (%s = %d)", kind, b.limits.MaxTurns)
	case LimitToolCalls:
		return fmt.Sprintf("the run stopped at its limit of tool calls (%s = %d)", kind, b.limits.MaxToolCalls)
	case LimitCost:
		return fmt.Sprintf("the run stopped at its spending limit (%s = %s); it has cost %s so far",
			kind, conversation.FormatDollars(b.limits.MaxRunCostMicroUSD), conversation.FormatDollars(b.costMicroUSD))
	default:
		return "the run stopped at a limit"
	}
}

func (b *Budget) WakeRefusal() string {
	var why string
	switch kind := b.beforeWake(); kind {
	case LimitNone:
		return ""
	case LimitTurns:
		why = fmt.Sprintf("reached its limit of model replies (%s = %d)", kind, b.limits.MaxTurns)
	case LimitToolCalls:
		why = fmt.Sprintf("reached its limit of tool calls (%s = %d)", kind, b.limits.MaxToolCalls)
	case LimitRepeats:
		why = "stopped because the model kept repeating a tool call"
	default:
		why = fmt.Sprintf("reached its spending limit (%s = %s)", kind, conversation.FormatDollars(b.limits.MaxRunCostMicroUSD))
	}
	return wakeHeld + ": since your last message, Zest has " + why + ". Your next message brings the model the news and starts a new count; /shells lists the commands."
}

func CostAfter(separator string, microUSD int64) string {
	if microUSD == 0 {
		return ""
	}
	return separator + FormatRoundedDollars(microUSD)
}

func FormatRoundedDollars(microUSD int64) string {
	cents := (microUSD + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
