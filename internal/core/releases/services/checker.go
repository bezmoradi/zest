package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

type Checker struct {
	source  ports.ReleaseSource
	current domain.Version
}

func NewChecker(source ports.ReleaseSource, current domain.Version) *Checker {
	return &Checker{source: source, current: current}
}

func (c *Checker) Check(ctx context.Context) (domain.Outcome, error) {
	outcome := domain.Outcome{Current: c.current}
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
