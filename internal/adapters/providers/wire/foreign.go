package wire

import (
	"bufio"
	"io"
	"strings"
)

const (
	foreignOpenings = "<{["
	maxForeignBytes = 64 << 10
)

func ForeignAnswer(r *bufio.Reader, redact, sanitize func(string) string) (string, bool) {
	first, err := r.Peek(1)
	if err != nil || !strings.Contains(foreignOpenings, string(first)) {
		return "", false
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxForeignBytes))
	note := "the answer isn't the API's format (HTTP 200): " + bodyExcerpt(raw, redact, sanitize)
	if err != nil {
		note += " (it stopped there)"
	}
	return note, true
}
