package wire

import (
	"encoding/base64"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const bytesPerToken = 4

func TokensIn(bytes int64) int64 {
	return (max(bytes, 0) + bytesPerToken - 1) / bytesPerToken
}

func PromptTokens(bytes int, images []domain.Image, tokensOf func(domain.Image) int64) int64 {
	text, tokens := int64(bytes), int64(0)
	for _, img := range images {
		text -= int64(base64.StdEncoding.EncodedLen(len(img.Data)))
		tokens += tokensOf(img)
	}
	return TokensIn(text) + tokens
}

func ImagesIn(messages []domain.Message) []domain.Image {
	var images []domain.Image
	for _, m := range messages {
		for _, b := range m.Blocks {
			switch b.Kind {
			case domain.BlockImage:
				images = append(images, b.Image)
			case domain.BlockToolResult:
				images = append(images, b.ToolResult.Images...)
			}
		}
	}
	return images
}

func ImagePatches(img domain.Image, patchEdge, assumedEdge int) int64 {
	width, height, err := img.Size()
	if err != nil {
		width, height = assumedEdge, assumedEdge
	}
	return int64((width+patchEdge-1)/patchEdge) * int64((height+patchEdge-1)/patchEdge)
}
