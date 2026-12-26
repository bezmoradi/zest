package anthropic

import (
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxImageBase64Bytes  = 5 << 20
	maxPromptBase64Bytes = 20 << 20
	maxImageEdge         = 2000
	maxImagesPerPrompt   = 20
	imagePatchEdge       = 28
	maxTokensPerImage    = 4784
)

func ImageLimits() domain.ImageLimits {
	return domain.ImageLimits{
		MaxBytes:      maxImageBase64Bytes / 4 * 3,
		MaxEdge:       maxImageEdge,
		MaxCount:      maxImagesPerPrompt,
		MaxTotalBytes: maxPromptBase64Bytes / 4 * 3,
	}
}

func promptTokens(req domain.Request, body []byte) int64 {
	return wire.PromptTokens(len(body), wire.ImagesIn(view(req.Messages)), func(img domain.Image) int64 {
		return min(wire.ImagePatches(img, imagePatchEdge, maxImageEdge), maxTokensPerImage)
	})
}
