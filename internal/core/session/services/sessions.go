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
	CreateLazily  bool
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
			return ports.Opened{}, fmt.Errorf("no session to continue for %s", req.Root)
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
	first := domain.Entry{Type: domain.RecordConfigSnapshot, Config: snapshot}
	if s.cfg.CreateLazily {
		return &lazyJournal{store: s.cfg.Store, header: header, first: first}, nil
	}
	journal, err := s.cfg.Store.Create(header)
	if err != nil {
		return nil, fmt.Errorf("creating the session journal: %w", err)
	}
	if err := journal.Append(first); err != nil {
		err = fmt.Errorf("recording the session journal: %w", err)
		if cerr := journal.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the session journal: %w", cerr))
		}
		return nil, err
	}
	return journal, nil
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

func (s *Sessions) Retain(keep string) ([]string, error) {
	return Retain(s.cfg.Store, s.cfg.RetentionDays, time.Now(), keep)
}
