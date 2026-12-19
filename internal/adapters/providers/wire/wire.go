package wire

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	LongestRetryAfter = 24 * time.Hour
	MaxReplyBytes     = 64 << 20
	maxExcerptRunes   = 300
	excerptCut        = "…"
)

var ErrReplyTooLarge = fmt.Errorf("the reply is larger than %d MiB, more than any reply within the output limit", MaxReplyBytes>>20)

func RetryAfter(h http.Header) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("retry-after-ms"), 64); err == nil && ms > 0 {
		return hintedWait(ms, time.Millisecond)
	}
	v := h.Get("retry-after")
	if secs, err := strconv.ParseFloat(v, 64); err == nil && secs > 0 {
		return hintedWait(secs, time.Second)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

func hintedWait(n float64, unit time.Duration) time.Duration {
	if n >= float64(LongestRetryAfter/unit) {
		return LongestRetryAfter
	}
	return time.Duration(n * float64(unit))
}

func WaitText(d time.Duration) string {
	if d >= LongestRetryAfter {
		return LongestRetryAfter.String() + " or more"
	}
	return d.Round(time.Second).String()
}

type CappedReader struct {
	r    io.Reader
	left int64
}

func NewCappedReader(r io.Reader) *CappedReader {
	return &CappedReader{r: r, left: MaxReplyBytes}
}

func (c *CappedReader) Exhausted() bool {
	return c.left <= 0
}

func (c *CappedReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, ErrReplyTooLarge
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

func ForeignBodyNote(raw []byte, redact, sanitize func(string) string) string {
	excerpt := bodyExcerpt(raw, redact, sanitize)
	if excerpt == "" {
		return " (the body isn't the API's error format)"
	}
	return " (the body isn't the API's error format): " + excerpt
}

func bodyExcerpt(raw []byte, redact, sanitize func(string) string) string {
	text := strings.Join(strings.Fields(redact(string(raw))), " ")
	text = strings.Join(strings.Fields(sanitize(text)), " ")
	if utf8.RuneCountInString(text) <= maxExcerptRunes {
		return text
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:maxExcerptRunes])) + excerptCut
}
