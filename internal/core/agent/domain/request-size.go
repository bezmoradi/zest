package domain

import (
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	CompactAtImageBytes = 16 << 20
	charsPerToken       = 4
	tokensPerImage      = 1_600
)

func EstimateTokens(messages []conversation.Message) int64 {
	var chars, images int64
	for _, m := range messages {
		for _, b := range m.Blocks {
			switch b.Kind {
			case conversation.BlockText:
				chars += int64(utf8.RuneCountInString(b.Text))
			case conversation.BlockToolCall:
				chars += int64(len(b.ToolCall.Input))
			case conversation.BlockToolResult:
				chars += int64(utf8.RuneCountInString(b.ToolResult.Content))
				images += int64(len(b.ToolResult.Images))
			case conversation.BlockImage:
				images++
			case conversation.BlockOpaque:
				chars += int64(len(b.Provider.Raw))
			}
		}
	}
	return (chars+charsPerToken-1)/charsPerToken + images*tokensPerImage
}

func ImageBytes(messages []conversation.Message) int64 {
	var n int64
	for _, m := range messages {
		for _, b := range m.Blocks {
			switch b.Kind {
			case conversation.BlockImage:
				n += int64(len(b.Image.Data))
			case conversation.BlockToolResult:
				for _, img := range b.ToolResult.Images {
					n += int64(len(img.Data))
				}
			}
		}
	}
	return n
}
