package services

import (
	"context"
	"errors"
	"fmt"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

type LeftoverScan struct {
	Found   []domain.Leftover
	Skipped []error
}

func FindLeftovers(ctx context.Context, store ports.JournalStore, inspector executionports.ProcessInspector, root string) (LeftoverScan, error) {
	summaries, err := store.List()
	if err != nil {
		return LeftoverScan{}, fmt.Errorf("listing sessions to look for commands a crash left running: %w", err)
	}
	var scan LeftoverScan
	for _, s := range summaries {
		if s.Root != root || s.Unreadable != nil {
			continue
		}
		loaded, err := store.Peek(s.ID)
		if errors.Is(err, domain.ErrLocked) {
			continue
		}
		if err != nil {
			scan.Skipped = append(scan.Skipped, err)
			continue
		}
		for _, l := range domain.BackgroundLaunches(s.ID, loaded.Entries) {
			state, err := inspector.Inspect(ctx, toLaunch(l.CallID, l.Launch))
			if err != nil {
				scan.Skipped = append(scan.Skipped, fmt.Errorf("checking call %s of session %s: %w", l.CallID, l.SessionID, err))
				continue
			}
			if state == execution.ProcessSame {
				scan.Found = append(scan.Found, l)
			}
		}
	}
	return scan, nil
}

func StopLeftovers(ctx context.Context, inspector executionports.ProcessInspector, leftovers []domain.Leftover) error {
	var errs []error
	for _, l := range leftovers {
		if err := inspector.Terminate(ctx, toLaunch(l.CallID, l.Launch)); err != nil {
			errs = append(errs, fmt.Errorf("stopping process group %d (%s): %w", l.Launch.PGID, l.Command, err))
		}
	}
	return errors.Join(errs...)
}

func toLaunch(callID string, l domain.Launch) execution.Launch {
	return execution.Launch{CallID: callID, PGID: l.PGID, StartTime: l.StartTime}
}
