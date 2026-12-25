package responses

import (
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	openAIWindow       = 272_000
	openAISearchPrice  = 10_000
	openAIImageBytes   = 10 << 20
	openAIPromptBytes  = 40 << 20
	openAIImageEdge    = 2048
	openAIPromptImages = 20
)

var OpenAI = &Service{
	Name:           "openai",
	Label:          "OpenAI",
	DefaultBaseURL: "https://api.openai.com/v1",
	DefaultModel:   "gpt-6.2-sol",
	APIKeyEnv:      "OPENAI_API_KEY",
	BaseURLEnv:     "OPENAI_BASE_URL",
	Efforts:        allEfforts,
	Images:         domain.ImageLimits{MaxBytes: openAIImageBytes, MaxEdge: openAIImageEdge, MaxCount: openAIPromptImages, MaxTotalBytes: openAIPromptBytes},
	Models: []wire.ModelChoice{
		{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra", Strength: "The most capable"},
		{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Strength: "Very capable"},
		{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Strength: "Fast"},
		{ID: "gpt-6-luna", Name: "GPT-6 Luna", Strength: "The cheapest, for small tasks"},
	},
	keyPath:    modelsPath,
	silence:    wire.SilenceLimit,
	searchTool: webSearchName,
	facts:      openAIFacts,
	features:   openAIFeatures,
}

func openAIFeatures(model string) []string {
	if _, known := priceOf(model); !known {
		return nil
	}
	return []string{featureBreakpoint, featureAllowedTools, featureEffort}
}

var priceTable = map[string]price{
	"gpt-6.3-astra": {input: 8_000_000, cached: 400_000, written: 10_000_000, output: 40_000_000},
	"gpt-6.2-sol":   {input: 2_000_000, cached: 100_000, written: 2_500_000, output: 10_000_000},
	"gpt-6.1-terra": {input: 1_000_000, cached: 50_000, written: 1_250_000, output: 5_000_000},
	"gpt-6-luna":    {input: 100_000, cached: 10_000, written: 125_000, output: 500_000},
}

func openAIFacts(model string) Model {
	p, known := priceOf(model)
	if !known {
		p = highestPrice()
	}
	return Model{ID: model, window: openAIWindow, efforts: allEfforts, tools: true, vision: true, search: true, pricing: pricing{known: true, assumed: !known, price: p, searchMicroUSD: openAISearchPrice}}
}

func highestPrice() price {
	var hi price
	for _, p := range priceTable {
		hi.input, hi.cached, hi.written, hi.output = max(hi.input, p.input), max(hi.cached, p.cached), max(hi.written, p.written), max(hi.output, p.output)
	}
	return hi
}

const datedSuffix = len("-2006-01-02")

func priceOf(model string) (price, bool) {
	if p, ok := priceTable[model]; ok {
		return p, true
	}
	if len(model) <= datedSuffix {
		return price{}, false
	}
	cut := len(model) - datedSuffix
	base, date := model[:cut], model[cut+1:]
	if model[cut] != '-' {
		return price{}, false
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return price{}, false
	}
	p, ok := priceTable[base]
	return p, ok
}
