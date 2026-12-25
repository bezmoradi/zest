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
)

func ImageLimits() domain.ImageLimits {
	return domain.ImageLimits{MaxBytes: maxImageBytes, MaxEdge: maxImageEdge, MaxCount: maxImagesPerPrompt, MaxTotalBytes: maxPromptBytes}
}

func imageOf(img domain.Image) (imagePart, error) {
	if img.MediaType == domain.MediaGIF {
		still, err := wire.GIFAsPNG(img.Name, img.Data)
		if err != nil {
			return imagePart{}, err
		}
		img.MediaType, img.Data = domain.MediaPNG, still
	}
	return imagePart{Type: "image", MIMEType: img.MediaType, Data: base64.StdEncoding.EncodeToString(img.Data)}, nil
}
