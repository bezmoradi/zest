package gemini

import (
	"encoding/base64"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxImageBytes      = 10 << 20
	maxPromptBytes     = 40 << 20
	maxImageEdge       = 2048
	maxImagesPerPrompt = 20
	tokensPerImage     = 1120
)

func ImageLimits() domain.ImageLimits {
	return domain.ImageLimits{MaxBytes: maxImageBytes, MaxEdge: maxImageEdge, MaxCount: maxImagesPerPrompt, MaxTotalBytes: maxPromptBytes}
}

func imageOf(img domain.Image) (imagePart, error) {
	still, err := wire.WithoutGIF(img)
	if err != nil {
		return imagePart{}, err
	}
	return imagePart{Type: "image", MIMEType: still.MediaType, Data: base64.StdEncoding.EncodeToString(still.Data)}, nil
}

func promptTokens(req domain.Request, body []byte) (int64, error) {
	start, _ := wire.LastSummary(req.Messages, Name)
	images, err := wire.WithoutGIFs(wire.ImagesIn(req.Messages[start:]))
	if err != nil {
		return 0, err
	}
	return wire.PromptTokens(len(body), images, func(domain.Image) int64 { return tokensPerImage }), nil
}
