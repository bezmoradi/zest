package domain

import (
	"fmt"
	"sync"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	wakeHeld         = "a watched background command has news, but no turn starts for it"
	WakeNoLongerFits = wakeHeld + ": the conversation no longer fits the model's context window. `/compact` makes room, and the model then gets the news; `/new` starts a new session."
	wakeNextTurn     = ". The next turn, such as the one your next message starts, brings the model the news."
	WakeAfterStop    = wakeHeld + " now, because the last request didn't finish" + wakeNextTurn
	WakeAfterOpening = wakeHeld + " now, because it came while the session you stopped was opening" + wakeNextTurn
	WakeAfterSwitch  = wakeHeld + " now, because it came before you switched the model" + wakeNextTurn
)

type Budget struct {
	mu          sync.Mutex
	limits      Limits
	turns       int
	toolCalls   int
	spent       conversation.Spent
	refusedCall bool
	repeated    bool
}

func NewBudget(limits Limits) *Budget {
	return &Budget{limits: limits}
}

func (b *Budget) UseLimits(limits Limits) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.limits = limits
}

func (b *Budget) BeforeRequest() LimitKind {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.requestHit()
}

func (b *Budget) requestHit() LimitKind {
	if b.limits.MaxTurns > 0 && b.turns >= b.limits.MaxTurns {
		return LimitTurns
	}
	return b.costHit()
}

func (b *Budget) BeforeToolCall() LimitKind {
	b.mu.Lock()
	defer b.mu.Unlock()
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
	b.mu.Lock()
	defer b.mu.Unlock()
	b.repeated = true
}

func (b *Budget) beforeWake() LimitKind {
	if b.repeated {
		return LimitRepeats
	}
	if b.refusedCall && b.toolCallsUsed() {
		return LimitToolCalls
	}
	return b.requestHit()
}

func (b *Budget) OverCost() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.costHit() != LimitNone
}

func (b *Budget) costHit() LimitKind {
	if b.limitsCost() && b.spent.MicroUSD >= b.limits.MaxRunCostMicroUSD {
		return LimitCost
	}
	return LimitNone
}

func (b *Budget) CountReply() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.turns++
}

func (b *Budget) CountToolCall() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.toolCalls++
}

func (b *Budget) AddCost(u conversation.Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.spent = b.spent.Add(u.Spent())
}

func (b *Budget) Spent() conversation.Spent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spent
}

func (b *Budget) LimitsCost() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.limitsCost()
}

func (b *Budget) limitsCost() bool {
	return b.limits.MaxRunCostMicroUSD > 0
}

func (b *Budget) CostLeft() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.costLeft()
}

func (b *Budget) costLeft() int64 {
	if !b.limitsCost() {
		return 0
	}
	return max(b.limits.MaxRunCostMicroUSD-b.spent.MicroUSD, 1)
}

func (b *Budget) HelperLimits() Limits {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Limits{MaxTurns: b.limits.MaxTurns, MaxToolCalls: b.limits.MaxToolCalls, MaxRunCostMicroUSD: b.costLeft()}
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
	b.mu.Lock()
	defer b.mu.Unlock()
	switch kind {
	case LimitTurns:
		return fmt.Sprintf("the run stopped at its limit of model replies (%s = %d)", kind, b.limits.MaxTurns)
	case LimitToolCalls:
		return fmt.Sprintf("the run stopped at its limit of tool calls (%s = %d)", kind, b.limits.MaxToolCalls)
	case LimitCost:
		return fmt.Sprintf("the run stopped at its spending limit (%s = %s); it has cost %s so far",
			kind, conversation.FormatDollars(b.limits.MaxRunCostMicroUSD), b.spent.Text(conversation.FormatDollars))
	default:
		return "the run stopped at a limit"
	}
}

func (b *Budget) WakeRefusal() string {
	why := b.used()
	if why == "" {
		return ""
	}
	return wakeHeld + ": since your last message, Zest has " + why + ". Your next message brings the model the news and starts a new count; `/shells` lists the commands."
}

func (b *Budget) ReportRefusal() string {
	why := b.used()
	if why == "" {
		return ""
	}
	return ReportWaits + ": since your last message, Zest has " + why
}

func (b *Budget) used() string {
	b.mu.Lock()
	defer b.mu.Unlock()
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
	return why
}

func CostAfter(separator string, spent conversation.Spent) string {
	if spent.MicroUSD == 0 {
		return ""
	}
	return separator + spent.Text(FormatRoundedDollars)
}

func FormatRoundedDollars(microUSD int64) string {
	cents := (microUSD + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
