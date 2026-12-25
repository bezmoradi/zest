package gemini

import (
	"math"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	carbon    = "gemini-4-carbon"
	neon      = "gemini-4-neon"
	helium    = "gemini-helium"
	hydrogen  = "gemini-4-hydrogen"
	flash     = "gemini-3.8-flash"
	flashLite = "gemini-3.5-flash-lite"

	contextWindow   = 1_048_576
	MaxOutputTokens = 65_536
	smallestCached  = 4_096
	writePremium    = 1.25
	tokensPerPrice  = 1_000_000
	modelPrefix     = "models/"
)

var allEfforts = []string{"minimal", "low", "medium", "high", "xhigh"}

type price struct {
	input, cached, output int64
}

type modelFacts struct {
	efforts       []string
	price         price
	raised        price
	chargesWrites bool
}

var (
	pricesRise   = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	writesCharge = time.Date(2027, time.January, 12, 0, 0, 0, 0, time.UTC)
)

var modelTable = map[string]modelFacts{
	carbon:    {efforts: allEfforts[1:4], price: price{input: 4_000_000, cached: 200_000, output: 20_000_000}, chargesWrites: true},
	neon:      {efforts: allEfforts[1:], price: price{input: 3_000_000, cached: 150_000, output: 15_000_000}, chargesWrites: true},
	helium:    {efforts: allEfforts, price: price{input: 1_500_000, cached: 75_000, output: 7_500_000}, chargesWrites: true},
	hydrogen:  {efforts: allEfforts[1:], price: price{input: 1_500_000, cached: 75_000, output: 7_500_000}, chargesWrites: true},
	flash:     {efforts: allEfforts[1:4], price: price{input: 750_000, cached: 75_000, output: 3_750_000}, raised: price{input: 1_500_000, cached: 150_000, output: 7_500_000}},
	flashLite: {efforts: allEfforts[:4], price: price{input: 300_000, cached: 30_000, output: 2_500_000}},
}

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
}

func ModelChoices() []ModelChoice {
	return []ModelChoice{
		{ID: carbon, Name: "Gemini 4 Carbon", Strength: "The most capable"},
		{ID: neon, Name: "Gemini 4 Neon", Strength: "Very capable"},
		{ID: helium, Name: "Gemini Helium", Strength: "Capable and fast"},
		{ID: flashLite, Name: "Gemini 3.5 Flash-Lite", Strength: "The cheapest, for small tasks"},
	}
}

func EffortsOf(model string) []string {
	if facts, known := modelTable[model]; known {
		return facts.efforts
	}
	return allEfforts
}

func (*Adapter) ContextWindow(string) int64 {
	return contextWindow
}

func (*Adapter) AwaitsServerTool([]domain.Message) bool {
	return false
}

func (*Adapter) WebTools() []string {
	return nil
}

func (*Adapter) OutputLimit(_ string, asked int) int {
	return asked
}

func (a *Adapter) CompactionTrigger(string) int64 {
	if a.tuning.Load().AutoCompactOff {
		return 0
	}
	return int64(a.tuning.Load().CompactAt)
}

func (m modelFacts) priceAt(now time.Time) price {
	if m.raised != (price{}) && !now.Before(pricesRise) {
		return m.raised
	}
	return m.price
}

func factsAt(model string, now time.Time) (p price, chargesWrites, known bool) {
	if facts, known := modelTable[strings.TrimPrefix(model, modelPrefix)]; known {
		return facts.priceAt(now), facts.chargesWrites, true
	}
	for _, facts := range modelTable {
		each := facts.priceAt(now)
		p.input, p.cached, p.output = max(p.input, each.input), max(p.cached, each.cached), max(p.output, each.output)
	}
	return p, true, false
}

func priced(model string, u domain.Usage, now time.Time) domain.Usage {
	p, chargesWrites, known := factsAt(model, now)
	if !known {
		u.PriceAssumed, u.UnpricedModel = true, model
	}
	if chargesWrites && !now.Before(writesCharge) && u.InputTokens+u.CacheReadTokens >= smallestCached {
		u.InputTokens, u.CacheWrite5mTokens = 0, u.InputTokens
	}
	total := float64(u.InputTokens)*float64(p.input) + float64(u.CacheWrite5mTokens)*float64(p.input)*writePremium + float64(u.CacheReadTokens)*float64(p.cached) + float64(u.OutputTokens)*float64(p.output)
	u.CostMicroUSD = int64(math.Min(math.Ceil(total/tokensPerPrice), math.MaxInt64/2))
	return u
}
