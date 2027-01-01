package domain

import (
	"errors"
	"fmt"
)

const MaxImageFileBytes = 64 << 20

const (
	MediaPNG  = "image/png"
	MediaJPEG = "image/jpeg"
	MediaGIF  = "image/gif"
	MediaWebP = "image/webp"
)

var (
	ErrNotImage = errors.New("isn't a PNG, JPEG, GIF or WebP image")
	ErrNotFile  = errors.New("isn't a regular file")
)

type ImageTooBigError string

func (e ImageTooBigError) Error() string { return string(e) }

func CheckImageFile(size int64) error {
	if size > MaxImageFileBytes {
		return ImageTooBigError(fmt.Sprintf("is an image of %s, more than the %s Zest reads for one", FormatSize(int(size)), FormatSize(MaxImageFileBytes)))
	}
	return nil
}

func CheckImageRead(data []byte) error {
	if len(data) > MaxImageFileBytes {
		return ImageTooBigError(fmt.Sprintf("grew past %s while it was read", FormatSize(MaxImageFileBytes)))
	}
	return nil
}

type Image struct {
	Name      string
	MediaType string
	Data      []byte
	Number    int
	Path      string
	SourceSum string
}

type ImageLimits struct {
	MaxBytes      int
	MaxEdge       int
	MaxCount      int
	MaxTotalBytes int
}

func ImageLabel(number int, name string, size int) string {
	return fmt.Sprintf("[image %d: %s, %s]", number, name, FormatSize(size))
}

func ImagePaths(images []Image) []string {
	var paths []string
	for _, img := range images {
		if img.Path != "" {
			paths = append(paths, img.Path)
		}
	}
	return paths
}

func UserMessage(text string, images []Image) Message {
	blocks := make([]Block, 0, len(images)+1)
	for _, img := range images {
		blocks = append(blocks, Block{Kind: BlockImage, Image: img})
	}
	return Message{Role: RoleUser, Blocks: append(blocks, Block{Kind: BlockText, Text: text})}
}

func KnownMediaType(mediaType string) bool {
	switch mediaType {
	case MediaPNG, MediaJPEG, MediaGIF, MediaWebP:
		return true
	}
	return false
}

func FormatSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n) / 1024
	for _, unit := range []string{"KiB", "MiB"} {
		if size < 1023.95 {
			return fmt.Sprintf("%.1f %s", size, unit)
		}
		size /= 1024
	}
	return fmt.Sprintf("%.1f GiB", size)
}
