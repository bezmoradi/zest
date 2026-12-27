package jsonl

import (
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

type reviewRecord struct {
	header
	Outcome         string `json:"outcome"`
	Summary         string `json:"summary"`
	SeriousFindings int    `json:"serious_findings"`
	Report          string `json:"report,omitempty"`
	Path            string `json:"path,omitempty"`
}

type agentRecord struct {
	header
	Outcome string `json:"outcome"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Answer  string `json:"answer,omitempty"`
}

func (s *Sink) review(p domain.PanelProgress) error {
	steps := p.Steps(s.reviewed, time.Now())
	s.reviewed = p
	for _, step := range steps {
		if err := s.notice(s.cfg.Sanitizer.RevealLine(step)); err != nil {
			return err
		}
	}
	if p.Outcome == domain.PanelRunning {
		return nil
	}
	if p.Agent != "" {
		return s.write(agentRecord{
			header:  head("agent"),
			Outcome: string(p.Outcome),
			Name:    s.exact(p.Agent),
			Summary: s.clean(p.Summary),
			Answer:  s.clean(p.Report),
		})
	}
	return s.write(reviewRecord{
		header:          head("review"),
		Outcome:         string(p.Outcome),
		Summary:         s.clean(p.Summary),
		SeriousFindings: p.Review.Serious,
		Report:          s.clean(p.Report),
		Path:            s.exact(p.Review.Path),
	})
}
