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
)

const (
	LongestRetryAfter  = 24 * time.Hour
	MaxReplyBytes      = 64 << 20
	cutWordDropped     = 4 << 10
	missingModelPrefix = "model:"
	checkBaseURL       = "; check that base_url leads to the API"
)

var ErrReplyTooLarge = fmt.Errorf("the reply is larger than %d MiB, more than any reply within the output limit", MaxReplyBytes>>20)

var ErrEventTooLarge = fmt.Errorf("a stream event is larger than %d MiB", MaxLineBytes>>20)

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

func waitText(d time.Duration) string {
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

func UnexpectedStatus(res *http.Response, keys KeyHider, sanitize func(string) string) string {
	if res.StatusCode < http.StatusMultipleChoices || res.StatusCode == http.StatusNotModified {
		return "the API answered without a reply" + checkBaseURL
	}
	target := ""
	if location, err := res.Location(); err == nil && location.Host != "" {
		target = " to " + keys.excerpt([]byte(location.Host), sanitize)
	}
	return "the API answered with a redirect" + target + ", which Zest doesn't follow" + checkBaseURL
}

func NamesModel(message, model string) bool {
	message = strings.ToLower(message)
	return strings.HasPrefix(message, missingModelPrefix) || model != "" && strings.Contains(message, strings.ToLower(model))
}

func ForeignBodyNote(raw []byte, keys KeyHider, sanitize func(string) string) string {
	excerpt := keys.excerpt(raw, sanitize)
	if excerpt == "" {
		return " (the body isn't the API's error format)"
	}
	return " (the body isn't the API's error format): " + excerpt
}
