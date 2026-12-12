package anthropic

import "github.com/bezmoradi/zest/internal/core/conversation/domain"

const (
	maxImageBase64Bytes  = 5 << 20
	maxPromptBase64Bytes = 20 << 20
	maxImageEdge         = 2000
	maxImagesPerPrompt   = 20
)

func ImageLimits() domain.ImageLimits {
	return domain.ImageLimits{
		MaxBytes:      maxImageBase64Bytes / 4 * 3,
		MaxEdge:       maxImageEdge,
		MaxCount:      maxImagesPerPrompt,
		MaxTotalBytes: maxPromptBase64Bytes / 4 * 3,
	}
}
