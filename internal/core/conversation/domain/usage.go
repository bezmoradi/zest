package domain

type Usage struct {
	InputTokens        int64
	OutputTokens       int64
	CacheReadTokens    int64
	CacheWrite5mTokens int64
	CacheWrite1hTokens int64
	CostMicroUSD       int64
	PriceAssumed       bool
	Estimated          bool
	Compactions        int64
}

func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:        u.InputTokens + o.InputTokens,
		OutputTokens:       u.OutputTokens + o.OutputTokens,
		CacheReadTokens:    u.CacheReadTokens + o.CacheReadTokens,
		CacheWrite5mTokens: u.CacheWrite5mTokens + o.CacheWrite5mTokens,
		CacheWrite1hTokens: u.CacheWrite1hTokens + o.CacheWrite1hTokens,
		CostMicroUSD:       u.CostMicroUSD + o.CostMicroUSD,
		PriceAssumed:       u.PriceAssumed || o.PriceAssumed,
		Estimated:          u.Estimated || o.Estimated,
		Compactions:        u.Compactions + o.Compactions,
	}
}
