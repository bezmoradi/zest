package services

import (
	"errors"
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

const sendAgain = "; send the prompt again once that is fixed"

type lazyJournal struct {
	mu       sync.Mutex
	store    ports.JournalStore
	dropped  func(id string)
	reserved ports.Reservation
	header   domain.Header
	copied   []domain.Entry
	first    []domain.Entry
	waiting  []domain.Entry
	journal  ports.Journal
	acted    bool
	closed   bool
}

var _ ports.Journal = (*lazyJournal)(nil)

func (j *lazyJournal) open() (ports.Journal, error) {
	if j.closed {
		return nil, errors.New("the journal is closed")
	}
	if j.journal != nil {
		return j.journal, nil
	}
	journal, err := j.reserved.Create(j.header, j.copied)
	if err != nil {
		return nil, fmt.Errorf("creating the session journal: %w%s", err, sendAgain)
	}
	for _, e := range append(j.first, j.waiting...) {
		if _, err := journal.Append(e); err != nil {
			if cerr := journal.Close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("closing the session journal: %w", cerr))
			}
			err = errors.New("creating the session journal: " + err.Error())
			if rmErr := j.store.Remove(j.header.SessionID); rmErr != nil {
				return nil, fmt.Errorf("%w; removing the session file it began: %w", err, rmErr)
			}
			reserved, reserveErr := j.store.Reserve(j.header.SessionID)
			if reserveErr != nil {
				return nil, fmt.Errorf("%w; reserving the session again: %w", err, reserveErr)
			}
			j.reserved = reserved
			return nil, fmt.Errorf("%w%s", err, sendAgain)
		}
	}
	j.waiting = nil
	j.journal = journal
	return journal, nil
}

func (j *lazyJournal) Append(e domain.Entry) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.journal == nil && !j.closed && e.Type == domain.RecordPolicyChanged {
		j.waiting = append(j.waiting, e)
		return 0, nil
	}
	journal, err := j.open()
	if err != nil {
		return 0, err
	}
	seq, err := journal.Append(e)
	if err != nil {
		return 0, err
	}
	j.noteFirstAction(e)
	return seq, nil
}

func (j *lazyJournal) noteFirstAction(e domain.Entry) {
	if (e.Type == domain.RecordUserMessage || e.Type == domain.RecordReview || e.Type == domain.RecordAgent) && e.ParentCallID == "" {
		j.acted = true
	}
}

func (j *lazyJournal) AppendSync(e domain.Entry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	journal, err := j.open()
	if err != nil {
		return err
	}
	if err := journal.AppendSync(e); err != nil {
		return err
	}
	j.noteFirstAction(e)
	return nil
}

func (j *lazyJournal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	if j.journal == nil {
		if err := j.reserved.Release(); err != nil {
			return fmt.Errorf("deleting what session %s left without a prompt: %w", j.header.SessionID, err)
		}
		j.dropped(j.header.SessionID)
		return nil
	}
	if err := j.journal.Close(); err != nil {
		return err
	}
	if j.acted {
		return nil
	}
	if err := j.store.Remove(j.header.SessionID); err != nil {
		return fmt.Errorf("deleting session %s, which got no prompt, review or agent: %w", j.header.SessionID, err)
	}
	j.dropped(j.header.SessionID)
	return nil
}
