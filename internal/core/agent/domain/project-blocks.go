package domain

import "strings"

func Blocks(instructions, skills string) string {
	parts := make([]string, 0, 2)
	for _, part := range []string{instructions, skills} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n\n")
}

func WithBlocks(instructions, skills, prompt string) string {
	blocks := Blocks(instructions, skills)
	if blocks == "" {
		return prompt
	}
	return blocks + "\n\n" + prompt
}
