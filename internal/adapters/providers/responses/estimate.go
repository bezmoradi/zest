package responses

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"math"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	cacheLifetime       = 30 * time.Minute
	cacheMinTokens      = 1024
	bytesPerToken       = 4
	imagePatchEdge      = 32
	imageTokensPerPatch = 1.2
)

func (s *Service) estimatePrompt(req domain.Request, opts bodyOptions, body []byte) (domain.Usage, error) {
	start, _ := s.lastSummary(req.Messages)
	cached, from, size := int64(0), start+1, len(body)
	if m := req.Measured; m.Model == req.Model && m.Tokens >= cacheMinTokens && time.Since(m.At) < cacheLifetime && m.Messages >= from && m.Messages <= len(req.Messages) {
		cached, from = m.Tokens, m.Messages
		items, err := s.convert(req.Model, "", req.Messages[from:], bodyOptions{extra: opts.extra, facts: opts.facts})
		if err != nil {
			return domain.Usage{}, err
		}
		for _, message := range opts.extra {
			items = append(items, message)
		}
		added, err := json.Marshal(items)
		if err != nil {
			return domain.Usage{}, fmt.Errorf("encoding the new messages: %w", err)
		}
		size = len(added)
	}
	var tokens int64
	var images []domain.Image
	if opts.facts.vision {
		images = imagesIn(req.Messages[from:])
	}
	for _, img := range images {
		size -= base64.StdEncoding.EncodedLen(len(img.Data))
		tokens += imageTokens(img, s.Images.MaxEdge)
	}
	return domain.Usage{InputTokens: int64(max(size, 0)+bytesPerToken-1)/bytesPerToken + tokens, CacheReadTokens: cached, Estimated: true}, nil
}

func imagesIn(messages []domain.Message) []domain.Image {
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

func imageTokens(img domain.Image, assumedEdge int) int64 {
	width, height, err := img.Size()
	if err != nil {
		width, height = assumedEdge, assumedEdge
	}
	return int64(math.Ceil(float64(patches(width)*patches(height)) * imageTokensPerPatch))
}

func patches(edge int) int {
	return (edge + imagePatchEdge - 1) / imagePatchEdge
}
