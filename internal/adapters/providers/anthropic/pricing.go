package anthropic

import (
	"fmt"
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
	return flat(highestPrice()), false
}

func forModel[T any](table map[string]T, model string) (T, bool) {
	if v, ok := table[model]; ok {
		return v, true
	}
	for id, v := range table {
		suffix, ok := strings.CutPrefix(model, id+"-")
		if ok && suffix != "" && strings.Trim(suffix, "0123456789") == "" {
			return v, true
		}
	}
	var unknown T
	return unknown, false
}

func highestPrice() price {
	var hi price
	for _, m := range priceTable {
		for _, p := range []price{m.standard, m.longPrompt} {
			hi.input = max(hi.input, p.input)
			hi.output = max(hi.output, p.output)
			hi.cacheRead = max(hi.cacheRead, p.cacheRead)
			hi.cacheWrite5m = max(hi.cacheWrite5m, p.cacheWrite5m)
			hi.cacheWrite1h = max(hi.cacheWrite1h, p.cacheWrite1h)
		}
	}
	return hi
}

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
	Price    string
	Rates    string
}

func ModelChoices() []ModelChoice {
	choices := []ModelChoice{
		{ID: "claude-fable-5-2", Name: "Claude Fable 5.2", Strength: "The most capable, at twice Opus's price"},
		{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Strength: "Very capable"},
		{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Strength: "The Opus before 5.6"},
		{ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Strength: "Balanced"},
		{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Strength: "The Sonnet before 5.6"},
		{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Strength: "The fastest and cheapest"},
	}
	for i, c := range choices {
		m := priceTable[c.ID]
		choices[i].Price = fmt.Sprintf("%s per million input tokens, %s per million output tokens", domain.FormatDollars(m.standard.input), domain.FormatDollars(m.standard.output))
		choices[i].Rates = fmt.Sprintf("%s / %s per million tokens", domain.FormatDollars(m.standard.input), domain.FormatDollars(m.standard.output))
		if m.longOver > 0 {
			choices[i].Price += fmt.Sprintf(" (%s and %s for prompts over %s tokens)", domain.FormatDollars(m.longPrompt.input), domain.FormatDollars(m.longPrompt.output), domain.GroupDigits(m.longOver))
		}
	}
	return choices
}

func priced(model string, u domain.Usage) domain.Usage {
	m, known := modelPriceFor(model)
	u.InputTokens = max(u.InputTokens, 0)
	u.OutputTokens = max(u.OutputTokens, 0)
	u.CacheReadTokens = max(u.CacheReadTokens, 0)
	u.CacheWrite5mTokens = max(u.CacheWrite5mTokens, 0)
	u.CacheWrite1hTokens = max(u.CacheWrite1hTokens, 0)
	prompt := addSaturated(addSaturated(u.InputTokens, u.CacheReadTokens), addSaturated(u.CacheWrite5mTokens, u.CacheWrite1hTokens))
	p := m.forPrompt(prompt)
	var total int64
	for _, part := range [][2]int64{
		{u.InputTokens, p.input},
		{u.OutputTokens, p.output},
		{u.CacheReadTokens, p.cacheRead},
		{u.CacheWrite5mTokens, p.cacheWrite5m},
		{u.CacheWrite1hTokens, p.cacheWrite1h},
	} {
		total = addSaturated(total, mulSaturated(part[0], part[1]))
	}
	u.CostMicroUSD = total / microUSD
	if total%microUSD != 0 {
		u.CostMicroUSD++
	}
	u.PriceAssumed = !known
	if !known {
		u.UnpricedModel = model
	}
	return u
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
