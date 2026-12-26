package wire

import (
	"bytes"
	"fmt"
	"image/gif"
	"image/png"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func WithoutGIF(img domain.Image) (domain.Image, error) {
	if img.MediaType != domain.MediaGIF {
		return img, nil
	}
	first, err := gif.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return domain.Image{}, notSent(img.Name, err)
	}
	var still bytes.Buffer
	if err := png.Encode(&still, first); err != nil {
		return domain.Image{}, notSent(img.Name, err)
	}
	img.MediaType, img.Data = domain.MediaPNG, still.Bytes()
	return img, nil
}

func WithoutGIFs(images []domain.Image) ([]domain.Image, error) {
	sent := slices.Clone(images)
	for i, img := range images {
		still, err := WithoutGIF(img)
		if err != nil {
			return nil, err
		}
		sent[i] = still
	}
	return sent, nil
}

func notSent(name string, err error) error {
	return fmt.Errorf("the GIF image %q can't be sent as PNG, and the API takes no GIF: %w", name, err)
}
