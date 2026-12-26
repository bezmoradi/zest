package anthropic

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
)

func markPreviousEnd(messages []apiMessage, cache cacheControl) error {
	answered := false
	for i, m := range slices.Backward(messages) {
		switch {
		case m.Role == "assistant" && answered:
			return nil
		case m.Role == "assistant":
			answered = true
		case m.Role == "user" && answered:
			return markLastBlock(messages[i].Content, cache)
		}
	}
	return nil
}

func markLastBlock(content []jsontext.Value, cache cacheControl) error {
	for i, block := range slices.Backward(content) {
		obj, err := decodeObject(block)
		if err != nil {
			return fmt.Errorf("marking a block for the prompt cache: %w", err)
		}
		if typ, err := obj.str("type"); err != nil {
			return fmt.Errorf("marking a block for the prompt cache: %w", err)
		} else if text, err := obj.str("text"); err != nil || (typ == "text" && strings.TrimSpace(text) == "") {
			continue
		}
		mark, err := json.Marshal(cache)
		if err != nil {
			return fmt.Errorf("encoding a cache mark: %w", err)
		}
		content[i], err = obj.set("cache_control", mark).encode()
		if err != nil {
			return fmt.Errorf("marking a block for the prompt cache: %w", err)
		}
		return nil
	}
	return nil
}
