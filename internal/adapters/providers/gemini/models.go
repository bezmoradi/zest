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

	knownWindow     = 1_048_576
	MaxOutputTokens = 65_536
	smallestCached  = 4_096
	writePremium    = 1.25
	tokensPerPrice  = 1_000_000
	modelPrefix     = "models/"
	familyPrefix    = "gemini-"
)

var allEfforts = []string{"minimal", "low", "medium", "high", "xhigh"}

type price struct {
	input, cached, output int64
}

type modelFacts struct {
	efforts       []string
	price         price
	chargesWrites bool
}

var writesCharge = time.Date(2027, time.January, 12, 0, 0, 0, 0, time.UTC)

var modelTable = map[string]modelFacts{
	carbon:    {efforts: allEfforts[1:4], price: price{input: 4_000_000, cached: 200_000, output: 20_000_000}, chargesWrites: true},
	neon:      {efforts: allEfforts[1:], price: price{input: 3_000_000, cached: 150_000, output: 15_000_000}, chargesWrites: true},
	helium:    {efforts: allEfforts, price: price{input: 1_500_000, cached: 75_000, output: 7_500_000}, chargesWrites: true},
	hydrogen:  {efforts: allEfforts[1:], price: price{input: 1_500_000, cached: 75_000, output: 7_500_000}, chargesWrites: true},
	flash:     {efforts: allEfforts[1:4], price: price{input: 1_500_000, cached: 150_000, output: 7_500_000}},
	flashLite: {efforts: allEfforts[:4], price: price{input: 300_000, cached: 30_000, output: 2_500_000}},
}

func ModelChoices() []domain.ModelChoice {
	return []domain.ModelChoice{
		{ID: carbon, Name: "Gemini 4 Carbon", Strength: "The most capable"},
		{ID: neon, Name: "Gemini 4 Neon", Strength: "Very capable"},
		{ID: helium, Name: "Gemini Helium", Strength: "Capable and fast"},
		{ID: flashLite, Name: "Gemini 3.5 Flash-Lite", Strength: "The cheapest, for small tasks"},
	}
}

func withoutDate(model string) string {
	return datedSuffix.ReplaceAllString(model, "")
}

func knownModel(model string) (facts modelFacts, known bool) {
	facts, known = modelTable[withoutDate(model)]
	return facts, known
}

func EffortsOf(model string) []string {
	if facts, known := knownModel(model); known {
		return facts.efforts
	}
	return allEfforts
}

func Names(model string) bool {
	return strings.HasPrefix(model, familyPrefix)
}

func (a *Adapter) ContextWindow(model string) int64 {
	known := int64(0)
	if _, listed := knownModel(model); listed {
		known = knownWindow
	}
	return domain.WindowOf(known, a.listed.Of(a.at.models, model).Window)
}

func (*Adapter) AwaitsServerTool([]domain.Message) bool {
	return false
}

func (*Adapter) WebTools() []string {
	return nil
}

func (a *Adapter) OutputLimit(model string, asked int) int {
	return a.listed.Of(a.at.models, model).AnswerLimit(asked)
}

func (a *Adapter) CompactionTrigger(model string) int64 {
	if a.tuning.Load().AutoCompactOff {
		return 0
	}
	if _, known := knownModel(model); known {
		return min(int64(a.tuning.Load().CompactAt), knownWindow-1)
	}
	return domain.CompactWithin(a.tuning.Load().CompactAt, a.ContextWindow(model))
}

func factsOf(model string) (p price, chargesWrites, known bool) {
	if facts, known := knownModel(strings.TrimPrefix(model, modelPrefix)); known {
		return facts.price, facts.chargesWrites, true
	}
	middle, _ := domain.MiddlePriced(modelTable, func(m modelFacts) int64 { return m.price.input + m.price.output })
	return middle.price, middle.chargesWrites, false
}

func priced(model string, u domain.Usage, now time.Time) domain.Usage {
	p, chargesWrites, known := factsOf(model)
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
