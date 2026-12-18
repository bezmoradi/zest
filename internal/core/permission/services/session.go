package services

import (
	"context"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type sessionGrants struct {
	mu      sync.Mutex
	entries []domain.Entry
}

func (s *sessionGrants) match(words []string) (domain.Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return domain.Allowlist{Entries: s.entries}.Match(words)
}

func (s *sessionGrants) add(entry domain.Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.entries, entry.Equal) {
		s.entries = append(s.entries, entry)
	}
}

func (s *sessionGrants) list() []domain.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}

func (p *Policy) SessionGrants() []domain.Entry {
	return p.session.list()
}

func (p *Policy) grantSession(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	entry := domain.ExactEntry(req.Shell.Words...)
	if !req.Offer.AllowSession || entry.Validate() != nil {
		return domain.Decision{}, errSessionNotOffered
	}
	p.session.add(entry)
	if err := p.prompter.Report(ctx, domain.Effect{Kind: domain.EffectSessionGranted, Entry: entry}); err != nil {
		return domain.Decision{}, err
	}
	return userDecision(true, req.Reason), nil
}
