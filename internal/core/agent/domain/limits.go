package domain

import (
	"fmt"
	"math"
)

type Budget struct {
	limits       Limits
	turns        int
	toolCalls    int
	costMicroUSD int64
}

func NewBudget(limits Limits) *Budget {
	return &Budget{limits: limits}
}

func (b *Budget) BeforeRequest() LimitKind {
	if b.limits.MaxTurns > 0 && b.turns >= b.limits.MaxTurns {
		return LimitTurns
	}
	return b.costHit()
}

func (b *Budget) BeforeToolCall() LimitKind {
	if b.limits.MaxToolCalls > 0 && b.toolCalls >= b.limits.MaxToolCalls {
		return LimitToolCalls
	}
	return b.costHit()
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

func (b *Budget) Describe(kind LimitKind) string {
	switch kind {
	case LimitTurns:
		return fmt.Sprintf("the run stopped at its limit of model replies (%s = %d)", kind, b.limits.MaxTurns)
	case LimitToolCalls:
		return fmt.Sprintf("the run stopped at its limit of tool calls (%s = %d)", kind, b.limits.MaxToolCalls)
	case LimitCost:
		return fmt.Sprintf("the run stopped at its spending limit (%s = %s); it has cost %s so far",
			kind, FormatMicroUSD(b.limits.MaxRunCostMicroUSD), FormatMicroUSD(b.costMicroUSD))
	default:
		return "the run stopped at a limit"
	}
}

func FormatMicroUSD(microUSD int64) string {
	cents := (microUSD + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
