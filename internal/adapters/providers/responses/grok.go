package responses

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	grokSearchMicroUSD = 5_000
	ticksPerUSD        = 10_000_000_000
	grokPriceUnit      = 100
	grokSilence        = 10 * time.Minute
)

var grokEfforts = []string{"low", "medium", "high", "xhigh"}

var Grok = &Service{
	Name:           "grok",
	Label:          "Grok (xAI)",
	DefaultBaseURL: "https://api.grok.com/v1",
	DefaultModel:   "grok-4.7",
	APIKeyEnv:      "XAI_API_KEY",
	Efforts:        grokEfforts,
	Images:         OpenAI.Images,
	Models: []domain.ModelChoice{
		{ID: "grok-4.7", Name: "Grok 4.7", Strength: "The most capable"},
		{ID: "grok-4.6", Name: "Grok 4.6", Strength: "Very capable"},
		{ID: "grok-4.5", Name: "Grok 4.5", Strength: "Capable"},
		{ID: "grok-4.3", Name: "Grok 4.3", Strength: "The cheapest, for small tasks"},
	},
	keyPath:            "/api-key",
	searchTool:         webSearchName,
	systemInstructions: true,
	silence:            grokSilence,
	readModels:         grokModels,
	cacheFields:        grokCache,
	reported:           grokCost,
	failureKind:        grokFailure,
	keyRefusal:         grokKeyRefusal,
	offered:            grokOffered,
	names:              func(model string) bool { return strings.HasPrefix(model, "grok-") },
}

func grokCache(_, conversation string) cacheFields {
	return cacheFields{PromptCacheKey: conversation}
}

func grokCost(u *apiUsage) (float64, bool) {
	return u.CostTicks.usd / ticksPerUSD, u.CostTicks.told
}

func grokFailure(e apiError) (domain.ErrorKind, bool) {
	if strings.Contains(strings.ToLower(e.Message), "incorrect api key") {
		return domain.ErrorAuthentication, true
	}
	return domain.ErrorRateLimit, e.Code == "slow_down"
}

func grokKeyRefusal(status int, answer []byte) string {
	if status == http.StatusBadRequest {
		return "xAI doesn't know it"
	}
	if status != http.StatusOK {
		return ""
	}
	var key struct {
		TeamBlocked bool `json:"team_blocked"`
		Blocked     bool `json:"api_key_blocked"`
		Disabled    bool `json:"api_key_disabled"`
	}
	if json.Unmarshal(answer, &key) != nil {
		return ""
	}
	switch {
	case key.TeamBlocked:
		return "xAI has blocked the team it belongs to"
	case key.Blocked:
		return "xAI has blocked it"
	case key.Disabled:
		return "it is disabled in xAI's console"
	}
	return ""
}

type grokModel struct {
	ID        string   `json:"id"`
	Aliases   []string `json:"aliases"`
	Context   int64    `json:"context_length"`
	LongFrom  int64    `json:"long_context_threshold"`
	Input     *int64   `json:"prompt_text_token_price"`
	CacheRead *int64   `json:"cached_prompt_text_token_price"`
	Output    *int64   `json:"completion_text_token_price"`
	Can       struct {
		Efforts []string `json:"reasoning_effort"`
	} `json:"capabilities"`
}

func grokPrice(m grokModel) (price, bool) {
	cached := m.Input
	if m.CacheRead != nil {
		cached = m.CacheRead
	}
	for _, listed := range []*int64{m.Input, m.Output, cached} {
		if !domain.BelievableTokenPrice(float64(*listed)*grokPriceUnit/microUSDPerUSD, tokensPerPrice) {
			return price{}, false
		}
	}
	return price{input: *m.Input * grokPriceUnit, written: *m.Input * grokPriceUnit, cached: *cached * grokPriceUnit, output: *m.Output * grokPriceUnit}, true
}

func grokOffered(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error) {
	list, err := a.modelList(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.keepModels(list); err != nil {
		return nil, err
	}
	listed, err := grokList(list.body)
	if err != nil {
		return nil, list.unreadable(err)
	}
	offered := make([]domain.ModelChoice, 0, len(listed))
	for _, m := range listed {
		plain := ""
		if at := slices.IndexFunc(a.service.Models, func(c domain.ModelChoice) bool { return slices.Contains(m.Aliases, c.ID) }); at >= 0 {
			plain = a.service.Models[at].ID
		}
		facts, _ := a.known(m.ID)
		offered = append(offered, domain.ModelChoice{ID: m.ID, Plain: plain, Unpriced: facts.pricing.assumed || !facts.pricing.known, Free: facts.pricing.free()})
	}
	return offered, nil
}

func grokList(list []byte) ([]grokModel, error) {
	var answer struct {
		Data []grokModel `json:"data"`
	}
	if err := json.Unmarshal(list, &answer); err != nil {
		return nil, err
	}
	if answer.Data == nil {
		return nil, errNoDataList
	}
	return slices.DeleteFunc(answer.Data, func(m grokModel) bool { return m.Input == nil || m.Output == nil }), nil
}

func grokModels(list []byte) ([]Model, error) {
	listed, err := grokList(list)
	if err != nil {
		return nil, err
	}
	var models []Model
	for _, m := range listed {
		p, known := grokPrice(m)
		window := m.Context
		if m.LongFrom > 0 {
			window = min(window, m.LongFrom-1)
		}
		for _, id := range append([]string{m.ID}, m.Aliases...) {
			models = append(models, Model{
				ID:      id,
				window:  window,
				efforts: effortsAmong(grokEfforts, m.Can.Efforts),
				tools:   domain.ToolsListed,
				vision:  true,
				noGIF:   true,
				pricing: pricing{known: known, price: p, searchMicroUSD: grokSearchMicroUSD},
			})
		}
	}
	return models, nil
}
