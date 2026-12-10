package local

import (
	"context"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
	"golang.org/x/sys/unix"
)

type Inspector struct {
	grace time.Duration
}

var _ ports.ProcessInspector = (*Inspector)(nil)

func NewInspector(grace time.Duration) *Inspector {
	if grace <= 0 {
		grace = defaultGrace
	}
	return &Inspector{grace: grace}
}

func (i *Inspector) Inspect(l domain.Launch) (domain.ProcessState, error) {
	if err := checkLaunch(l); err != nil {
		return 0, err
	}
	if !groupAlive(l.PGID) {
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
	if done, err := i.stillOurs(l); done || err != nil {
		return err
	}
	if err := signalGroup(l.PGID, syscall.SIGTERM); err != nil {
		return fmt.Errorf("send SIGTERM to process group %d: %w", l.PGID, err)
	}
	if waitGroupGone(ctx, l.PGID, time.Now().Add(i.grace)) {
		return nil
	}
	if done, err := i.stillOurs(l); done || err != nil {
		return err
	}
	if err := signalGroup(l.PGID, syscall.SIGKILL); err != nil {
		return fmt.Errorf("send SIGKILL to process group %d: %w", l.PGID, err)
	}
	if waitGroupGone(ctx, l.PGID, time.Now().Add(killWait)) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("process group %d is still there after SIGKILL", l.PGID)
}

func (i *Inspector) stillOurs(l domain.Launch) (bool, error) {
	state, err := i.Inspect(l)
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

func waitGroupGone(ctx context.Context, pgid int, deadline time.Time) bool {
	for time.Now().Before(deadline) {
		if !groupAlive(pgid) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pollInterval):
		}
	}
	return !groupAlive(pgid)
}
