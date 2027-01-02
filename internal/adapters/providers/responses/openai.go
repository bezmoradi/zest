package responses

import (
	"context"
	"regexp"
	"strconv"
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

	firstReasoningGeneration = 5
	newestGeneration         = 6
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
	Models: []domain.ModelChoice{
		{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra", Strength: "The most capable"},
		{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Strength: "Very capable"},
		{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Strength: "Fast"},
		{ID: "gpt-6-luna", Name: "GPT-6 Luna", Strength: "The cheapest, for small tasks"},
	},
	keyPath:    modelsPath,
	silence:    wire.DefaultSilenceTimeout,
	searchTool: webSearchName,
	facts:      openAIFacts,
	offered:    openAIOffered,
	names:      namesChatModel,
	features:   openAIFeatures,
}

var (
	chatModel = regexp.MustCompile(`^gpt-([0-9]{1,3})(\.[0-9]+)?(-[a-z0-9]+)*$`)
	otherWork = regexp.MustCompile(`-(audio|chat|image|live|realtime|search|transcribe|translate|tts|whisper)(-|$)`)
)

func generationOf(model string) int {
	parts := chatModel.FindStringSubmatch(model)
	if parts == nil {
		return 0
	}
	generation, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	return generation
}

func namesChatModel(model string) bool {
	return generationOf(model) > 0
}

func openAIOffered(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error) {
	ids, err := a.modelIDs(ctx)
	if err != nil {
		return nil, err
	}
	offered := make([]domain.ModelChoice, 0, len(ids))
	for _, id := range ids {
		if generationOf(id) < firstReasoningGeneration || otherWork.MatchString(id) {
			continue
		}
		_, priced := priceOf(id)
		offered = append(offered, domain.ModelChoice{ID: id, Plain: withoutDate(id), Unpriced: !priced})
	}
	return offered, nil
}

func openAIFeatures(model string) []string {
	if _, known := priceOf(model); !known && generationOf(model) < newestGeneration {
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
		p, _ = domain.MiddlePriced(priceTable, price.total)
	}
	return Model{ID: model, window: openAIWindowOf(model), efforts: allEfforts, tools: domain.ToolsListed, vision: true, pricing: pricing{known: true, assumed: !known, price: p, longOver: openAIWindow, longPrompt: longPromptPrice(p), searchMicroUSD: openAISearchPrice}}
}

func longPromptPrice(p price) price {
	return price{input: 2 * p.input, cached: 2 * p.cached, written: 2 * p.written, output: p.output * 3 / 2}
}

func openAIWindowOf(model string) int64 {
	known := int64(0)
	if _, priced := priceOf(model); priced {
		known = openAIWindow
	}
	return domain.WindowOf(known, 0)
}

const datedSuffix = len("-2006-01-02")

func withoutDate(model string) string {
	cut := len(model) - datedSuffix
	if cut <= 0 || model[cut] != '-' {
		return model
	}
	if _, err := time.Parse(time.DateOnly, model[cut+1:]); err != nil {
		return model
	}
	return model[:cut]
}

func priceOf(model string) (price, bool) {
	p, ok := priceTable[withoutDate(model)]
	return p, ok
}
