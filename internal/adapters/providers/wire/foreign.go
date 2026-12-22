package wire

import (
	"bufio"
	"strings"
)

const (
	foreignOpenings = "<{["
	maxForeignBytes = 64 << 10
)

func ForeignAnswer(r *bufio.Reader, hide, sanitize func(string) string) (string, bool) {
	first, err := r.Peek(1)
	if err != nil || !strings.Contains(foreignOpenings, string(first)) {
		return "", false
	}
	raw, err := ReadBody(r, maxForeignBytes)
	note := "the answer isn't the API's format (HTTP 200): " + bodyExcerpt(raw, hide, sanitize)
	if err != nil {
		note += " (it stopped there)"
	}
	return note, true
}
