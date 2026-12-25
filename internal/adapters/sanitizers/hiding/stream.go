package hiding

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type stream struct {
	clean contracts.SanitizerStream
	keys  func() []string
	mark  string
	held  string
}

var _ contracts.SanitizerStream = (*stream)(nil)

func (s *stream) Write(p []byte) string {
	text := hide(s.held+s.clean.Write(p), s.keys(), s.mark)
	ready := len(text) - s.unfinished(text)
	s.held = strings.Clone(text[ready:])
	return text[:ready]
}

func (s *stream) Flush() string {
	text := hide(s.held+s.clean.Flush(), s.keys(), s.mark)
	s.held = ""
	return text
}

func (s *stream) Hidden() int {
	return s.clean.Hidden()
}

func (s *stream) unfinished(text string) int {
	longest := 0
	for _, key := range s.keys() {
		for n := min(len(key)-1, len(text)); n > longest; n-- {
			if strings.HasSuffix(text, key[:n]) {
				longest = n
				break
			}
		}
	}
	return longest
}
