package anthropic

import (
	"math"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const microUSD = 1_000_000

type price struct {
	input        int64
	output       int64
	cacheRead    int64
	cacheWrite5m int64
	cacheWrite1h int64
}

type modelPrice struct {
	standard   price
	longOver   int64
	longPrompt price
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

func flat(p price) modelPrice {
	return modelPrice{standard: p}
}

var priceTable = map[string]modelPrice{
	"claude-opus-5-6":   flat(listPrice(4_000_000, 20_000_000, 200_000)),
	"claude-opus-5-5":   flat(listPrice(4_000_000, 20_000_000, 200_000)),
	"claude-fable-5-2":  flat(listPrice(8_000_000, 40_000_000, 200_000)),
	"claude-sonnet-5-6": flat(listPrice(2_000_000, 10_000_000, 100_000)),
	"claude-sonnet-5-5": flat(listPrice(2_000_000, 10_000_000, 100_000)),
	"claude-haiku-5-5": {
		standard:   listPrice(100_000, 500_000, 10_000),
		longOver:   100_000,
		longPrompt: listPrice(500_000, 2_500_000, 50_000),
	},
}

func (m modelPrice) forPrompt(tokens int64) price {
	if m.longOver > 0 && tokens > m.longOver {
		return m.longPrompt
	}
	return m.standard
}

func modelPriceFor(model string) (modelPrice, bool) {
	if p, ok := forModel(priceTable, model); ok {
		return p, true
	}
	middle, _ := domain.MiddlePriced(priceTable, func(m modelPrice) int64 { return m.standard.input + m.standard.output })
	return flat(middle.standard), false
}

func forModel[T any](table map[string]T, model string) (T, bool) {
	if v, ok := table[model]; ok {
		return v, true
	}
	v, ok := table[withoutDate(model)]
	return v, ok
}

func withoutDate(model string) string {
	cut := strings.LastIndex(model, "-")
	if cut < 0 || len(model)-cut-1 != len("20060102") || strings.Trim(model[cut+1:], "0123456789") != "" {
		return model
	}
	return model[:cut]
}

func ModelChoices() []domain.ModelChoice {
	return []domain.ModelChoice{
		{ID: "claude-fable-5-2", Name: "Claude Fable 5.2", Strength: "The most capable"},
		{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Strength: "Very capable"},
		{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Strength: "The Opus before 5.6"},
		{ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Strength: "Balanced"},
		{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Strength: "The Sonnet before 5.6"},
		{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Strength: "The fastest and cheapest"},
	}
}

func (p price) of(u usagePart) int64 {
	var total int64
	for _, part := range [][2]int64{
		{u.input, p.input},
		{u.output, p.output},
		{u.cacheRead, p.cacheRead},
		{u.write5m, p.cacheWrite5m},
		{u.write1h, p.cacheWrite1h},
	} {
		total = addSaturated(total, mulSaturated(part[0], part[1]))
	}
	return total
}

func roundUpMicroUSD(total int64) int64 {
	if total%microUSD != 0 {
		return total/microUSD + 1
	}
	return total / microUSD
}

func mulSaturated(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

func addSaturated(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}
