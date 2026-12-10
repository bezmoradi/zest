package anthropic

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const PricesCheckedOn = "2026-12-10"

type price struct {
	input        int64
	output       int64
	cacheRead    int64
	cacheWrite5m int64
	cacheWrite1h int64
}

func listPrice(inputMicroUSD, outputMicroUSD, cacheReadMicroUSD int64) price {
	return price{
		input:        inputMicroUSD,
		output:       outputMicroUSD,
		cacheRead:    cacheReadMicroUSD,
		cacheWrite5m: inputMicroUSD * 5 / 4,
		cacheWrite1h: inputMicroUSD * 2,
	}
}

var priceTable = map[string]price{
	"claude-opus-5-5":  listPrice(4_000_000, 20_000_000, 200_000),
	"claude-fable-5-2": listPrice(8_000_000, 40_000_000, 200_000),
}

func priceFor(model string) (price, bool) {
	if p, ok := priceTable[model]; ok {
		return p, true
	}
	for id, p := range priceTable {
		suffix, ok := strings.CutPrefix(model, id+"-")
		if ok && suffix != "" && strings.Trim(suffix, "0123456789") == "" {
			return p, true
		}
	}
	return highestPrice(), false
}

func highestPrice() price {
	var hi price
	for _, p := range priceTable {
		hi.input = max(hi.input, p.input)
		hi.output = max(hi.output, p.output)
		hi.cacheRead = max(hi.cacheRead, p.cacheRead)
		hi.cacheWrite5m = max(hi.cacheWrite5m, p.cacheWrite5m)
		hi.cacheWrite1h = max(hi.cacheWrite1h, p.cacheWrite1h)
	}
	return hi
}

func priced(model string, u domain.Usage) domain.Usage {
	p, known := priceFor(model)
	total := u.InputTokens*p.input +
		u.OutputTokens*p.output +
		u.CacheReadTokens*p.cacheRead +
		u.CacheWrite5mTokens*p.cacheWrite5m +
		u.CacheWrite1hTokens*p.cacheWrite1h
	u.CostMicroUSD = (total + 999_999) / 1_000_000
	u.PriceAssumed = !known
	return u
}
