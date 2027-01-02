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
		if sum.LastActivity.Before(from) && sum.LastUndo.Before(from) {
			inUse, err := s.cfg.Store.InUse(sum.ID)
			if err != nil {
				unknown = append(unknown, err)
			}
			if !inUse {
				continue
			}
		}
		if sum.Unreadable != nil {
			unknown = append(unknown, domain.UndoErrorf("session %s: %w; if you don't need it, `zest sessions rm %s` deletes it", sum.ID, sum.Unreadable, sum.ID))
			continue
		}
		loaded, err := s.cfg.Store.Read(sum.ID)
		if err != nil {
			unknown = append(unknown, fmt.Errorf("session %s: %w", sum.ID, err))
			continue
		}
		if domain.RanTaskDuring(loaded.Entries, from, to) {
			found = append(found, sum.ID)
		}
	}
	return found, errors.Join(unknown...)
}
