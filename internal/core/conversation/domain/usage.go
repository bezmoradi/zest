package domain

import (
	"cmp"
	"strconv"
	"strings"
)

const microUSDPerUSD = 1_000_000

type Usage struct {
	InputTokens        int64
	OutputTokens       int64
	ReasoningTokens    int64
	CacheReadTokens    int64
	CacheWrite5mTokens int64
	CacheWrite1hTokens int64
	CostMicroUSD       int64
	PriceAssumed       bool
	UnpricedModel      string
	CostUnknown        bool
	Estimated          bool
	Compactions        int64
	ContextTokens      int64

	CompactionInputTokens      int64
	CompactionOutputTokens     int64
	CompactionCacheReadTokens  int64
	CompactionCacheWriteTokens int64
}

func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:        u.InputTokens + o.InputTokens,
		OutputTokens:       u.OutputTokens + o.OutputTokens,
		ReasoningTokens:    u.ReasoningTokens + o.ReasoningTokens,
		CacheReadTokens:    u.CacheReadTokens + o.CacheReadTokens,
		CacheWrite5mTokens: u.CacheWrite5mTokens + o.CacheWrite5mTokens,
		CacheWrite1hTokens: u.CacheWrite1hTokens + o.CacheWrite1hTokens,
		CostMicroUSD:       u.CostMicroUSD + o.CostMicroUSD,
		PriceAssumed:       u.PriceAssumed || o.PriceAssumed,
		UnpricedModel:      cmp.Or(u.UnpricedModel, o.UnpricedModel),
		CostUnknown:        u.CostUnknown || o.CostUnknown,
		Estimated:          u.Estimated || o.Estimated,
		Compactions:        u.Compactions + o.Compactions,

		CompactionInputTokens:      u.CompactionInputTokens + o.CompactionInputTokens,
		CompactionOutputTokens:     u.CompactionOutputTokens + o.CompactionOutputTokens,
		CompactionCacheReadTokens:  u.CompactionCacheReadTokens + o.CompactionCacheReadTokens,
		CompactionCacheWriteTokens: u.CompactionCacheWriteTokens + o.CompactionCacheWriteTokens,
	}
}

func (u Usage) Tokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWrite5mTokens + u.CacheWrite1hTokens
}

func (u Usage) ContextAfter(kept bool) (int64, bool) {
	if u.Compactions > 0 && (!kept || u.ContextTokens == 0) {
		return 0, false
	}
	used := cmp.Or(u.ContextTokens, u.Tokens())
	if kept {
		return used, true
	}
	return max(used-u.OutputTokens, 0), true
}

func GroupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

func FormatDollars(microUSD int64) string {
	sign := ""
	if microUSD < 0 {
		sign, microUSD = "-", -microUSD
	}
	whole, frac := microUSD/microUSDPerUSD, microUSD%microUSDPerUSD
	if frac == 0 {
		return sign + "$" + strconv.FormatInt(whole, 10)
	}
	digits := strings.TrimRight(strconv.FormatInt(microUSDPerUSD+frac, 10)[1:], "0")
	for len(digits) < 2 {
		digits += "0"
	}
	return sign + "$" + strconv.FormatInt(whole, 10) + "." + digits
}
