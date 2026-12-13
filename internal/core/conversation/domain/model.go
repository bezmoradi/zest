package domain

import (
	"fmt"
	"unicode"
)

const maxModelBytes = 256

func ModelProblem(id string) string {
	if id == "" {
		return "must not be empty"
	}
	if len(id) > maxModelBytes {
		return fmt.Sprintf("must be at most %d bytes", maxModelBytes)
	}
	for _, r := range id {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return "must have no spaces or control characters"
		}
	}
	return ""
}
