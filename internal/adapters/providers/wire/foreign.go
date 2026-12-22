package wire

import (
	"bufio"
	"bytes"
	"io"
	"strings"
)

const (
	foreignOpenings = "<{["
	maxForeignBytes = 64 << 10
	maxBlankStart   = 1 << 10
	byteOrderMark   = "\xef\xbb\xbf"
	blanks          = " \t\r\n"
)

func ForeignAnswer(r *bufio.Reader, redact, sanitize func(string) string) (string, bool) {
	if !opensForeign(r) {
		return "", false
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxForeignBytes))
	note := "the answer isn't the API's format (HTTP 200): " + bodyExcerpt(bytes.TrimPrefix(raw, []byte(byteOrderMark)), redact, sanitize)
	if err != nil {
		note += " (it stopped there)"
	}
	return note, true
}

func opensForeign(r *bufio.Reader) bool {
	for i := range maxBlankStart {
		start, err := r.Peek(i + 1)
		if err != nil {
			return false
		}
		if strings.HasPrefix(byteOrderMark, string(start)) || strings.IndexByte(blanks, start[i]) >= 0 {
			continue
		}
		return strings.IndexByte(foreignOpenings, start[i]) >= 0
	}
	return false
}
