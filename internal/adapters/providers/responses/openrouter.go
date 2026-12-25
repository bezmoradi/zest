package responses

import (
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	inFlightBudget = "openrouter_in_flight_budget"
)

var OpenRouter = &Service{
	Name:           "openrouter",
	Label:          "OpenRouter",
	DefaultBaseURL: "https://openrouter.ai/api/v1",
	DefaultModel:   "openai/gpt-6.2-sol",
	APIKeyEnv:      "OPENROUTER_API_KEY",
	Efforts:        allEfforts,
	Images:         gatewayImages,
	Models:         gatewayModels("x-ai/grok-4.7"),
	keyPath:        "/key",
	silence:        wire.SilenceLimit,
	searchTool:     "openrouter:web_search",
	readModels:     openRouterModels,
	features:       openRouterFeatures,
	cacheFields:    openRouterCache,
	reported:       openRouterCost,
	failureKind:    openRouterFailure,
}

func openRouterFeatures(model string) []string {
	switch {
	case strings.HasPrefix(model, openAIModels):
		return openAIFeatures(strings.TrimPrefix(model, openAIModels))
	case strings.HasPrefix(model, anthropicModels):
		return []string{featureBreakpoint}
	}
	return nil
}

func openRouterCache(model, conversation string) cacheFields {
	fields := cacheFields{SessionID: conversation}
	if strings.HasPrefix(model, anthropicModels) {
		fields.CacheControl = &cacheControl{Type: "ephemeral"}
	}
	return fields
}

func openRouterCost(u *apiUsage) (float64, bool) {
	if u.Cost == nil {
		return 0, false
	}
	if u.IsBYOK {
		return *u.Cost + u.CostDetails.UpstreamInferenceCost, true
	}
	return *u.Cost, true
}

func openRouterFailure(e apiError) (domain.ErrorKind, bool) {
	if e.Metadata.LimitSource == inFlightBudget {
		return domain.ErrorRateLimit, true
	}
	kind, named := openRouterKinds[e.Type]
	return kind, named
}

var openRouterKinds = map[string]domain.ErrorKind{
	"authentication":           domain.ErrorAuthentication,
	"permission_denied":        domain.ErrorPermission,
	"payment_required":         domain.ErrorBilling,
	"context_length_exceeded":  domain.ErrorContextOverflow,
	"payload_too_large":        domain.ErrorTooLarge,
	"rate_limit_exceeded":      domain.ErrorRateLimit,
	"provider_overloaded":      domain.ErrorOverloaded,
	"provider_unavailable":     domain.ErrorServer,
	"timeout":                  domain.ErrorServer,
	"server":                   domain.ErrorServer,
	"unmapped":                 domain.ErrorServer,
	"not_found":                domain.ErrorModelUnavailable,
	"invalid_request":          domain.ErrorInvalidRequest,
	"invalid_prompt":           domain.ErrorInvalidRequest,
	"unprocessable":            domain.ErrorInvalidRequest,
	"content_policy_violation": domain.ErrorPermission,
	"refusal":                  domain.ErrorPermission,
	"invalid_image":            domain.ErrorInvalidRequest,
	"image_too_large":          domain.ErrorInvalidRequest,
	"image_too_small":          domain.ErrorInvalidRequest,
	"unsupported_image_format": domain.ErrorInvalidRequest,
}

type openRouterModel struct {
	ID      string `json:"id"`
	Context int64  `json:"context_length"`
	Pricing struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
		CacheRead  string `json:"input_cache_read"`
		CacheWrite string `json:"input_cache_write"`
		Overrides  []struct {
			Above int64 `json:"min_prompt_tokens"`
		} `json:"overrides"`
	} `json:"pricing"`
	TopProvider struct {
		Longest int64 `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Reasoning struct {
		Efforts []string `json:"supported_efforts"`
	} `json:"reasoning"`
	Parameters   []string `json:"supported_parameters"`
	Architecture struct {
		Input []string `json:"input_modalities"`
	} `json:"architecture"`
}

func openRouterModels(list []byte) ([]Model, error) {
	var answer struct {
		Data []openRouterModel `json:"data"`
	}
	if err := json.Unmarshal(list, &answer); err != nil {
		return nil, err
	}
	if answer.Data == nil {
		return nil, errNoDataList
	}
	models := make([]Model, 0, len(answer.Data))
	for _, m := range answer.Data {
		window := m.Context
		for _, dearer := range m.Pricing.Overrides {
			if dearer.Above > 0 {
				window = min(window, dearer.Above)
			}
		}
		p, known := listedPrice(m.Pricing.Prompt, m.Pricing.Completion, m.Pricing.CacheRead, m.Pricing.CacheWrite)
		models = append(models, Model{
			ID:      m.ID,
			window:  window,
			longest: m.TopProvider.Longest,
			efforts: effortsAmong(allEfforts, m.Reasoning.Efforts),
			tools:   slices.Contains(m.Parameters, "tools"),
			vision:  slices.Contains(m.Architecture.Input, "image"),
			search:  true,
			noGIF:   strings.HasPrefix(m.ID, "x-ai/"),
			pricing: pricing{known: known, price: p},
		})
	}
	return models, nil
}
