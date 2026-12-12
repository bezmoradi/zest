package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

func Retain(store ports.JournalStore, retentionDays int, now time.Time, keep string) ([]string, error) {
	if retentionDays <= 0 {
		return nil, nil
	}
	summaries, err := store.List()
	if err != nil {
		return nil, fmt.Errorf("listing sessions for retention: %w", err)
	}
	due := func(s domain.Summary) bool {
		return s.ID != keep && s.Unreadable == "" && domain.Expired(s.LastActivity, retentionDays, now)
	}
	var deleted []string
	var firstErr error
	for _, s := range summaries {
		if !due(s) {
			continue
		}
		removed, err := store.RemoveIf(s.ID, due)
		switch {
		case err == nil:
			if removed {
				deleted = append(deleted, s.ID)
			}
		case errors.Is(err, domain.ErrLocked), errors.Is(err, domain.ErrNotFound):
		case firstErr == nil:
			firstErr = fmt.Errorf("deleting session %s: %w", s.ID, err)
		}
	}
	return deleted, firstErr
}

func Latest(store ports.JournalStore, root string) (string, error) {
	summaries, err := store.List()
	if err != nil {
		return "", err
	}
	id, ok := domain.LatestFor(summaries, root)
	if !ok {
		return "", fmt.Errorf("%w for %s", domain.ErrNotFound, root)
	}
	return id, nil
}
