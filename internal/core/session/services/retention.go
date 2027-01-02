package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

func Retain(store ports.JournalStore, retentionDays int, now time.Time, keep string) (domain.Retained, error) {
	orphans, orphansErr := RemoveOrphans(store)
	if retentionDays <= 0 {
		return domain.Retained{Orphans: orphans}, orphansErr
	}
	summaries, err := store.List()
	if err != nil {
		return domain.Retained{Orphans: orphans}, errors.Join(orphansErr, fmt.Errorf("listing sessions for retention: %w", err))
	}
	due := func(s domain.Summary) bool {
		return s.ID != keep && s.Unreadable == nil && domain.Expired(s.LastActivity, retentionDays, now)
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
	return domain.Retained{Deleted: deleted, Orphans: orphans}, errors.Join(orphansErr, firstErr)
}

func RemoveOrphans(store ports.JournalStore) ([]string, error) {
	ids, err := store.Orphans()
	if err != nil {
		return nil, fmt.Errorf("looking for files of sessions that have no journal: %w", err)
	}
	var removed []string
	var errs []error
	for _, id := range ids {
		ok, err := store.RemoveOrphan(id)
		switch {
		case err == nil:
			if ok {
				removed = append(removed, id)
			}
		case errors.Is(err, domain.ErrLocked):
		default:
			errs = append(errs, fmt.Errorf("deleting the files of session %s, which has no journal: %w", id, err))
		}
	}
	return removed, errors.Join(errs...)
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
