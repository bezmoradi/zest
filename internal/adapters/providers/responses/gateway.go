package responses

import (
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	openAIModels    = "openai/"
	anthropicModels = "anthropic/"

	gatewayImageBytes  = 5 << 20 / 4 * 3
	gatewayPromptBytes = 20 << 20 / 4 * 3
	gatewayImageEdge   = 2000
	gatewayImageCount  = 20
)

var gatewayImages = domain.ImageLimits{MaxBytes: gatewayImageBytes, MaxEdge: gatewayImageEdge, MaxCount: gatewayImageCount, MaxTotalBytes: gatewayPromptBytes}

func gatewayModels(grok string) []wire.ModelChoice {
	return []wire.ModelChoice{
		{ID: "anthropic/claude-opus-5.6", Name: "Claude Opus 5.6", Strength: "Anthropic's, very capable"},
		{ID: "anthropic/claude-sonnet-5.6", Name: "Claude Sonnet 5.6", Strength: "Anthropic's, balanced"},
		{ID: "openai/gpt-6.2-sol", Name: "GPT-6.2 Sol", Strength: "OpenAI's, very capable"},
		{ID: "openai/gpt-6.3-astra", Name: "GPT-6.3 Astra", Strength: "OpenAI's most capable"},
		{ID: grok, Name: "Grok 4.7", Strength: "xAI's, very capable"},
	}
}
