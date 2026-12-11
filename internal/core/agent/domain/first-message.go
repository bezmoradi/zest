package domain

import "strings"

func FirstMessage(instructions, skills, prompt string) string {
	parts := make([]string, 0, 3)
	for _, part := range []string{instructions, skills} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(append(parts, prompt), "\n\n")
}
