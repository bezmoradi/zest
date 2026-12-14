package domain

import "strings"

func Blocks(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "\n\n")
}

func WithBlocks(prompt string, parts ...string) string {
	blocks := Blocks(parts...)
	if blocks == "" {
		return prompt
	}
	return blocks + "\n\n" + prompt
}
