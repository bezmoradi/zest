package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func (s *Sessions) RanDuring(own domain.Header, from, to time.Time) ([]string, error) {
	summaries, err := s.cfg.Store.List()
	if err != nil {
		return nil, fmt.Errorf("finding the other sessions of this folder: %w", err)
	}
	var found []string
	var unknown []error
	for _, sum := range summaries {
		if sum.ID == own.SessionID || sum.Root != own.Root || sum.Created.After(to) {
			continue
		}
		if sum.Unreadable != "" {
			unknown = append(unknown, fmt.Errorf("session %s: %s", sum.ID, sum.Unreadable))
			continue
		}
		if sum.LastActivity.Before(from) {
			continue
		}
		loaded, err := s.cfg.Store.Peek(sum.ID)
		if err != nil {
			unknown = append(unknown, err)
			continue
		}
		if domain.RanTaskDuring(loaded.Entries, from, to) {
			found = append(found, sum.ID)
		}
	}
	return found, errors.Join(unknown...)
}
