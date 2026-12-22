package local

import (
	"context"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/adapters/procgroup"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

type Inspector struct{}

var _ ports.ProcessInspector = (*Inspector)(nil)

func NewInspector() *Inspector {
	return &Inspector{}
}

func (i *Inspector) Inspect(_ context.Context, l domain.Launch) (domain.ProcessState, error) {
	if err := checkLaunch(l); err != nil {
		return 0, err
	}
	alive, err := groupAlive(l.PGID)
	if err != nil {
		return 0, err
	}
	if !alive {
		return domain.ProcessGone, nil
	}
	start, err := processStartTime(l.PGID)
	switch {
	case err != nil:
		return domain.ProcessUnconfirmed, nil
	case start.Equal(l.StartTime):
		return domain.ProcessSame, nil
	case startTimeExact:
		return domain.ProcessGone, nil
	default:
		return domain.ProcessUnconfirmed, nil
	}
}

func (i *Inspector) Terminate(ctx context.Context, l domain.Launch) error {
	if err := checkLaunch(l); err != nil {
		return err
	}
	if done, err := i.stillOurs(ctx, l); done || err != nil {
		return err
	}
	if err := procgroup.Terminate(l.PGID); err != nil {
		return fmt.Errorf("send SIGTERM to process group %d: %w", l.PGID, err)
	}
	if gone, err := waitGroupGone(ctx, l.PGID, time.Now().Add(defaultGrace)); err != nil || gone {
		return err
	}
	if done, err := i.stillOurs(ctx, l); done || err != nil {
		return err
	}
	if err := procgroup.Kill(l.PGID); err != nil {
		return fmt.Errorf("send SIGKILL to process group %d: %w", l.PGID, err)
	}
	if gone, err := waitGroupGone(ctx, l.PGID, time.Now().Add(killWait)); err != nil || gone {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("process group %d is still there after SIGKILL", l.PGID)
}

func (i *Inspector) stillOurs(ctx context.Context, l domain.Launch) (bool, error) {
	state, err := i.Inspect(ctx, l)
	switch {
	case err != nil:
		return true, err
	case state == domain.ProcessGone:
		return true, nil
	case state != domain.ProcessSame:
		return true, fmt.Errorf("process group %d can't be confirmed as the one Zest started, so Zest won't signal it", l.PGID)
	}
	return false, nil
}

func checkLaunch(l domain.Launch) error {
	if !domain.ValidLaunch(l) {
		return fmt.Errorf("process group %d is not one Zest could have started", l.PGID)
	}
	if l.PGID == unix.Getpgrp() || l.PGID == os.Getpid() {
		return fmt.Errorf("process group %d is Zest's own", l.PGID)
	}
	return nil
}

func waitGroupGone(ctx context.Context, pgid int, deadline time.Time) (bool, error) {
	for time.Now().Before(deadline) {
		if alive, err := groupAlive(pgid); err != nil || !alive {
			return err == nil, err
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(pollInterval):
		}
	}
	alive, err := groupAlive(pgid)
	return err == nil && !alive, err
}
