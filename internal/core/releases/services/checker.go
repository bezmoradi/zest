package services

import (
	"context"
	"errors"
	"time"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

type Checker struct {
	source   ports.ReleaseSource
	stamp    ports.CheckStamp
	current  domain.Version
	settings domain.Settings
	now      func() time.Time
}

func NewChecker(source ports.ReleaseSource, stamp ports.CheckStamp, current domain.Version, settings domain.Settings, now func() time.Time) *Checker {
	return &Checker{source: source, stamp: stamp, current: current, settings: settings, now: now}
}

func (c *Checker) Check(ctx context.Context) (domain.Outcome, error) {
	outcome := domain.Outcome{Current: c.current}
	if !c.settings.Allowed() {
		return outcome, nil
	}
	now := c.now()
	last, checked, err := c.stamp.Last()
	if err != nil {
		checked = false
	}
	if !domain.Due(last, checked, now) {
		return outcome, nil
	}
	if err := c.stamp.Record(now); err != nil {
		return outcome, errors.Join(domain.ErrNoStampSaved, err)
	}
	outcome.Asked = true
	release, err := c.source.Latest(ctx)
	if err != nil {
		return outcome, err
	}
	latest, err := release.Version()
	if err != nil {
		return outcome, err
	}
	outcome.Latest = latest
	outcome.Newer = latest.NewerThan(c.current)
	return outcome, nil
}
