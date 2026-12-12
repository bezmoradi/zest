package services

import (
	"errors"
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

type lazyJournal struct {
	mu      sync.Mutex
	store   ports.JournalStore
	header  domain.Header
	first   domain.Entry
	waiting []domain.Entry
	journal ports.Journal
	closed  bool
}

var _ ports.Journal = (*lazyJournal)(nil)

func (j *lazyJournal) open() (ports.Journal, error) {
	if j.closed {
		return nil, errors.New("the journal is closed")
	}
	if j.journal != nil {
		return j.journal, nil
	}
	journal, err := j.store.Create(j.header)
	if err != nil {
		return nil, fmt.Errorf("creating the session journal: %w", err)
	}
	for _, e := range append([]domain.Entry{j.first}, j.waiting...) {
		if err := journal.Append(e); err != nil {
			if cerr := journal.Close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("closing the session journal: %w", cerr))
			}
			if rmErr := j.store.Remove(j.header.SessionID); rmErr != nil {
				return nil, fmt.Errorf("%w; removing the session file it began: %w", err, rmErr)
			}
			return nil, err
		}
	}
	j.waiting = nil
	j.journal = journal
	return journal, nil
}

func (j *lazyJournal) Append(e domain.Entry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.journal == nil && !j.closed && e.Type == domain.RecordPolicyChanged {
		j.waiting = append(j.waiting, e)
		return nil
	}
	journal, err := j.open()
	if err != nil {
		return err
	}
	return journal.Append(e)
}

func (j *lazyJournal) AppendSync(e domain.Entry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	journal, err := j.open()
	if err != nil {
		return err
	}
	return journal.AppendSync(e)
}

func (j *lazyJournal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	if j.journal == nil {
		return nil
	}
	return j.journal.Close()
}
