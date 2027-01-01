package domain

import (
	"fmt"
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

func EstimateTextTokens(texts ...string) int64 {
	var chars int64
	for _, t := range texts {
		chars += int64(utf8.RuneCountInString(t))
	}
	return (chars + charsPerToken - 1) / charsPerToken
}

func OverheadNotice(overhead, trigger int64) string {
	return fmt.Sprintf("the system prompt, the tool definitions and the AGENTS.md and skills blocks take about %s tokens, at least half of the %s tokens at which the conversation compacts, so it will compact often and lose detail; offer fewer or shorter command tools and skills, or raise context.compact_at_tokens", conversation.GroupDigits(overhead), conversation.GroupDigits(trigger))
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

func CheckPromptSize(prompt Prompt, overhead, commands, window int64, model string) error {
	if window <= 0 {
		return nil
	}
	tokens := EstimateTokens([]conversation.Message{conversation.UserMessage(prompt.Text, prompt.Images)})
	if tokens+overhead+commands <= window {
		return nil
	}
	return PromptTooLarge{Prompt: tokens, Overhead: overhead, Commands: commands, Window: window, Model: model}
}

type PromptTooLarge struct {
	Prompt   int64
	Overhead int64
	Commands int64
	Window   int64
	Model    string
}

func (e PromptTooLarge) OwnWords() []string { return []string{e.Error()} }

func (e PromptTooLarge) Error() string {
	with, without := ", so", ""
	if e.Overhead > 0 {
		with = fmt.Sprintf(", and with the system prompt and tool definitions, about %s more,", conversation.GroupDigits(e.Overhead))
	}
	if e.Commands > 0 {
		with += fmt.Sprintf(" and the output of your `!` commands, about %s more,", conversation.GroupDigits(e.Commands))
		without = ", or run `/new`, which starts without that output"
	}
	return fmt.Sprintf("the prompt is too large to send: by Zest's estimate it is about %s tokens%s it can't fit in the %s-token context window of %s, even after compaction; shorten it, or save the large part to a file and ask the model to read it%s", conversation.GroupDigits(e.Prompt), with, conversation.GroupDigits(e.Window), e.Model, without)
}
