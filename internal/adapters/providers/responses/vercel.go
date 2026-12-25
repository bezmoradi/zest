package responses

import (
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const perThousandSearches = 1000

var Vercel = &Service{
	Name:           "vercel",
	Label:          "Vercel AI Gateway",
	DefaultBaseURL: "https://ai-gateway.vercel.sh/v1",
	DefaultModel:   "openai/gpt-6.2-sol",
	APIKeyEnv:      "AI_GATEWAY_API_KEY",
	Efforts:        allEfforts,
	Images:         gatewayImages,
	Models:         gatewayModels("spacexai/grok-4.7"),
	keyPath:        "/credits",
	silence:        wire.SilenceLimit,
	searchTool:     webSearchName,
	readModels:     vercelModels,
	features:       vercelFeatures,
	cacheFields:    vercelCache,
	failureKind:    vercelFailure,
}

func vercelFeatures(model string) []string {
	if strings.HasPrefix(model, openAIModels) {
		return []string{featureBreakpoint}
	}
	return nil
}

func vercelCache(model, conversation string) cacheFields {
	fields := cacheFields{PromptCacheKey: conversation}
	if strings.HasPrefix(model, anthropicModels) {
		fields.Caching = "auto"
	}
	return fields
}

func vercelFailure(e apiError) (domain.ErrorKind, bool) {
	kind, named := vercelKinds[e.Type]
	return kind, named
}

var vercelKinds = map[string]domain.ErrorKind{
	"quota_for_entity_exceeded":      domain.ErrorBilling,
	"customer_verification_required": domain.ErrorPermission,
	"permission_denied":              domain.ErrorPermission,
	"no_zdr_providers_available":     domain.ErrorPermission,
	"rate_limit_exceeded":            domain.ErrorRateLimit,
}

type vercelTier struct {
	From int64 `json:"min"`
}

type vercelModel struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Context   int64    `json:"context_window"`
	Longest   int64    `json:"max_tokens"`
	Tags      []string `json:"tags"`
	Reasoning []struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	} `json:"reasoning_options"`
	Pricing struct {
		Input       string       `json:"input"`
		Output      string       `json:"output"`
		CacheRead   string       `json:"input_cache_read"`
		CacheWrite  string       `json:"input_cache_write"`
		InputTiers  []vercelTier `json:"input_tiers"`
		OutputTiers []vercelTier `json:"output_tiers"`
		WebSearch   string       `json:"web_search"`
	} `json:"pricing"`
}

func vercelModels(list []byte) ([]Model, error) {
	var answer struct {
		Data []vercelModel `json:"data"`
	}
	if err := json.Unmarshal(list, &answer); err != nil {
		return nil, err
	}
	if answer.Data == nil {
		return nil, errNoDataList
	}
	var models []Model
	for _, m := range answer.Data {
		if m.Type != "language" {
			continue
		}
		window := m.Context
		for _, dearer := range slices.Concat(m.Pricing.InputTiers, m.Pricing.OutputTiers) {
			if dearer.From > 0 {
				window = min(window, dearer.From-1)
			}
		}
		var efforts []string
		for _, option := range m.Reasoning {
			if option.Type == "effort" {
				efforts = effortsAmong(allEfforts, option.Values)
			}
		}
		p, known := listedPrice(m.Pricing.Input, m.Pricing.Output, m.Pricing.CacheRead, m.Pricing.CacheWrite)
		search, searches := searchPrice(m.Pricing.WebSearch)
		models = append(models, Model{
			ID:      m.ID,
			window:  window,
			longest: m.Longest,
			efforts: efforts,
			tools:   slices.Contains(m.Tags, "tool-use"),
			vision:  slices.Contains(m.Tags, "vision"),
			search:  searches && slices.Contains(m.Tags, "web-search"),
			noGIF:   strings.HasPrefix(m.ID, "spacexai/"),
			pricing: pricing{known: known, price: p, searchMicroUSD: search},
		})
	}
	return models, nil
}

func searchPrice(text string) (int64, bool) {
	usd, err := strconv.ParseFloat(text, 64)
	if err != nil || !amongPrices(usd, perThousandSearches*dearestTokenUSD) {
		return 0, false
	}
	return wholeMicroUSD(usd / perThousandSearches * microUSDPerUSD), true
}
