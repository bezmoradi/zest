package print

import (
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

func (s *Sink) review(p domain.ReviewProgress) error {
	steps := p.Steps(s.reviewed, time.Now())
	s.reviewed = p
	for _, step := range steps {
		if err := s.progress("zest: " + s.line(step)); err != nil {
			return err
		}
	}
	if p.Report != "" {
		s.final = p.Report
	}
	return nil
}
