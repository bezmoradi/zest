package gemini

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/gif"
	"image/png"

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
	mediaType, data := img.MediaType, img.Data
	if mediaType == domain.MediaGIF {
		still, err := stillOf(data)
		if err != nil {
			return imagePart{}, fmt.Errorf("the GIF image %q can't be sent as PNG, and the API takes no GIF: %w", img.Name, err)
		}
		mediaType, data = domain.MediaPNG, still
	}
	return imagePart{Type: "image", MIMEType: mediaType, Data: base64.StdEncoding.EncodeToString(data)}, nil
}

func stillOf(data []byte) ([]byte, error) {
	first, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, first); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
