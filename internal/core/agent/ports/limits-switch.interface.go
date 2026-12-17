package ports

import "github.com/bezmoradi/zest/internal/core/agent/domain"

type LimitsSwitch interface {
	SetLimits(maxOutputTokens int, limits domain.Limits)
	SetRunCostLimit(microUSD int64)
}
