package responses

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	cacheLifetime       = 30 * time.Minute
	cacheMinTokens      = 1024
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
	images, err := sentImages(req.Messages[from:], opts.facts)
	if err != nil {
		return domain.Usage{}, err
	}
	tokens := wire.PromptTokens(size, images, func(img domain.Image) int64 {
		return int64(math.Ceil(float64(wire.ImagePatches(img, imagePatchEdge, s.Images.MaxEdge)) * imageTokensPerPatch))
	})
	return domain.Usage{InputTokens: tokens, CacheReadTokens: cached, Estimated: true}, nil
}

func sentImages(messages []domain.Message, facts Model) ([]domain.Image, error) {
	switch images := wire.ImagesIn(messages); {
	case !facts.vision:
		return nil, nil
	case facts.noGIF:
		return wire.WithoutGIFs(images)
	default:
		return images, nil
	}
}
