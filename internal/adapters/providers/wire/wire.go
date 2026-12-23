package wire

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	LongestRetryAfter = 24 * time.Hour
	MaxReplyBytes     = 64 << 20
	maxExcerptRunes   = 300
	maxMessageRunes   = 2 * maxExcerptRunes
	maxIDRunes        = 128
	cutWordDropped    = 4 << 10
	excerptCut        = "…"
	checkBaseURL      = "; check that base_url leads to the API"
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

func ReadBody(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(raw)) <= limit {
		return raw, err
	}
	raw = raw[:limit]
	if word := bytes.LastIndexFunc(raw, unicode.IsSpace) + 1; len(raw)-word < cutWordDropped {
		raw = raw[:word]
	}
	return raw, err
}

func UnexpectedStatus(res *http.Response, hide, sanitize func(string) string) string {
	if res.StatusCode < http.StatusMultipleChoices || res.StatusCode == http.StatusNotModified {
		return "the API answered without a reply" + checkBaseURL
	}
	target := ""
	if location, err := res.Location(); err == nil && location.Host != "" {
		target = " to " + bodyExcerpt([]byte(location.Host), hide, sanitize)
	}
	return "the API answered with a redirect" + target + ", which Zest doesn't follow" + checkBaseURL
}

func CutMessage(text string) string {
	return cutRunes(text, maxMessageRunes)
}

func NamesModel(message string) bool {
	return strings.Contains(strings.ToLower(message), "model")
}

func ServerID(id string, hide func(string) string) string {
	return cutRunes(oneLine(hide(id)), maxIDRunes)
}

func ForeignBodyNote(raw []byte, hide, sanitize func(string) string) string {
	excerpt := bodyExcerpt(raw, hide, sanitize)
	if excerpt == "" {
		return " (the body isn't the API's error format)"
	}
	return " (the body isn't the API's error format): " + excerpt
}

func bodyExcerpt(raw []byte, hide, sanitize func(string) string) string {
	return cutRunes(oneLine(sanitize(oneLine(hide(string(raw))))), maxExcerptRunes)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:limit])) + excerptCut
}
