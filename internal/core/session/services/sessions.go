package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

type SessionsConfig struct {
	Store         ports.JournalStore
	Inspector     func(root string) executionports.ProcessInspector
	Files         executionports.FileEditor
	Snapshots     ports.SnapshotStore
	RetentionDays int
	Dropped       func(id string)
}

type Sessions struct {
	cfg SessionsConfig
}

var _ ports.Sessions = (*Sessions)(nil)

func NewSessions(cfg SessionsConfig) *Sessions {
	return &Sessions{cfg: cfg}
}

func (s *Sessions) Find(req domain.FindRequest) (ports.Opened, error) {
	id := req.ID
	if req.Continue {
		latest, err := Latest(s.cfg.Store, req.Root)
		if errors.Is(err, domain.ErrNotFound) {
			return ports.Opened{}, fmt.Errorf("%w for %s", domain.ErrNoneToContinue, req.Root)
		}
		if err != nil {
			return ports.Opened{}, err
		}
		id = latest
	}
	if !domain.ValidSessionID(id) {
		return ports.Opened{}, fmt.Errorf("%q is %w", id, domain.ErrInvalidID)
	}
	loaded, journal, err := s.cfg.Store.Open(id)
	if err != nil {
		return ports.Opened{}, err
	}
	if err := domain.CheckFixed(id, loaded.Header, req); err != nil {
		if cerr := journal.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the session journal: %w", cerr))
		}
		return ports.Opened{}, err
	}
	return ports.Opened{Loaded: loaded, Journal: journal}, nil
}

func (s *Sessions) Create(header domain.Header, snapshot []domain.Setting) (ports.Journal, error) {
	reserved, err := s.cfg.Store.Reserve(header.SessionID)
	if err != nil {
		return nil, err
	}
	return &lazyJournal{store: s.cfg.Store, dropped: s.cfg.Dropped, reserved: reserved, header: header, first: startingWith(snapshot)}, nil
}

func (s *Sessions) Unsaved(journal ports.Journal) bool {
	lazy, ok := journal.(*lazyJournal)
	return ok && lazy.unsaved()
}

func (s *Sessions) Renew(journal ports.Journal, header domain.Header, snapshot []domain.Setting) error {
	unsaved, ok := journal.(*lazyJournal)
	if !ok {
		return fmt.Errorf("session %s is already saved", header.SessionID)
	}
	return unsaved.renew(header, startingWith(snapshot))
}

func startingWith(snapshot []domain.Setting) []domain.Entry {
	return []domain.Entry{{Type: domain.RecordConfigSnapshot, Config: snapshot}}
}

func (s *Sessions) Fork(header domain.Header, entries []domain.Entry) (ports.Opened, error) {
	reserved, err := s.cfg.Store.Reserve(header.SessionID)
	if err != nil {
		return ports.Opened{}, err
	}
	loaded := make([]domain.Entry, len(entries))
	for i, e := range entries {
		e.Seq, e.ID, e.ParentID = int64(i+1), "", ""
		loaded[i] = e
	}
	journal := &lazyJournal{store: s.cfg.Store, dropped: s.cfg.Dropped, reserved: reserved, header: header, copied: entries}
	return ports.Opened{Loaded: domain.Loaded{Header: header, Entries: loaded}, Journal: journal}, nil
}

func (s *Sessions) Recover(ctx context.Context, opened ports.Opened, chooser ports.RecoveryChooser) (domain.RecoveryReport, error) {
	var inspector executionports.ProcessInspector
	if s.cfg.Inspector != nil {
		inspector = s.cfg.Inspector(opened.Loaded.Header.Root)
	}
	var snapshots ports.Snapshots
	if s.cfg.Snapshots != nil {
		h := opened.Loaded.Header
		snapshots = s.cfg.Snapshots.For(h.SessionID, h.Root)
	}
	return Recover(ctx, RecoveryConfig{
		Journal:   opened.Journal,
		Inspector: inspector,
		Files:     s.cfg.Files,
		Chooser:   chooser,
		Snapshots: snapshots,
	}, opened.Loaded.Entries)
}

func (s *Sessions) Retain(keep string) (domain.Retained, error) {
	return Retain(s.cfg.Store, s.cfg.RetentionDays, time.Now(), keep)
}
