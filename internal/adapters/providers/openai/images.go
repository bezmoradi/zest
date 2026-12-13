package openai

import "github.com/bezmoradi/zest/internal/core/conversation/domain"

const (
	maxImageBytes      = 10 << 20
	maxPromptBytes     = 40 << 20
	maxImageEdge       = 2048
	maxImagesPerPrompt = 20
)

func ImageLimits() domain.ImageLimits {
	return domain.ImageLimits{MaxBytes: maxImageBytes, MaxEdge: maxImageEdge, MaxCount: maxImagesPerPrompt, MaxTotalBytes: maxPromptBytes}
}
