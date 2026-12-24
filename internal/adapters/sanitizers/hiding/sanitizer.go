package hiding

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type Config struct {
	Sanitizer contracts.Sanitizer
	Keys      func() []string
	Mark      string
}

type Sanitizer struct {
	cfg Config
}

var _ contracts.Sanitizer = Sanitizer{}

func New(cfg Config) contracts.Sanitizer {
	return Sanitizer{cfg: cfg}
}

func (z Sanitizer) Sanitize(text string) string {
	return z.hide(z.cfg.Sanitizer.Sanitize(text))
}

func (z Sanitizer) Prose(text string) string {
	return z.hide(z.cfg.Sanitizer.Prose(text))
}

func (z Sanitizer) ProseCounted(text string) (string, int) {
	out, hidden := z.cfg.Sanitizer.ProseCounted(text)
	return z.hide(out), hidden
}

func (z Sanitizer) Reveal(text string) string {
	return z.hide(z.cfg.Sanitizer.Reveal(text))
}

func (z Sanitizer) RevealLine(text string) string {
	return z.hide(z.cfg.Sanitizer.RevealLine(text))
}

func (z Sanitizer) RevealDiff(diff, path string) string {
	return z.hide(z.cfg.Sanitizer.RevealDiff(diff, path))
}

func (z Sanitizer) Width(text string) int {
	return z.cfg.Sanitizer.Width(text)
}

func (z Sanitizer) NewStream() contracts.SanitizerStream {
	return z.stream(z.cfg.Sanitizer.NewStream())
}

func (z Sanitizer) NewProseStream() contracts.SanitizerStream {
	return z.stream(z.cfg.Sanitizer.NewProseStream())
}

func (z Sanitizer) stream(clean contracts.SanitizerStream) *stream {
	return &stream{clean: clean, keys: z.cfg.Keys(), mark: z.cfg.Mark}
}

func (z Sanitizer) hide(text string) string {
	return hide(text, z.cfg.Keys(), z.cfg.Mark)
}

func hide(text string, keys []string, mark string) string {
	for _, key := range keys {
		text = strings.ReplaceAll(text, key, mark)
	}
	return text
}
