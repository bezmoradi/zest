package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func findLeftovers(ctx context.Context, store sessionports.JournalStore, root string, logger contracts.Logger) ([]session.Leftover, error) {
	scan, err := sessionservices.FindLeftovers(ctx, store, local.NewInspector(), root)
	if err != nil {
		return nil, err
	}
	for _, skipped := range scan.Skipped {
		logger.Warn(ctx, "a session couldn't be checked for commands a crash left running", "error", skipped.Error())
	}
	return scan.Found, nil
}

func leftoverFinder(store sessionports.JournalStore, root string, logger contracts.Logger, isolated bool) func(context.Context) ([]session.Leftover, error) {
	if isolated {
		return nil
	}
	return func(ctx context.Context) ([]session.Leftover, error) {
		return findLeftovers(ctx, store, root, logger)
	}
}

func stopLeftovers(ctx context.Context, leftovers []session.Leftover) error {
	return sessionservices.StopLeftovers(ctx, local.NewInspector(), leftovers)
}

func leftoverNames(leftovers []session.Leftover, sanitizer contracts.Sanitizer) string {
	names := make([]string, 0, len(leftovers))
	for _, l := range leftovers {
		command, _, _ := strings.Cut(sanitizer.Sanitize(l.Command), "\n")
		names = append(names, fmt.Sprintf("%s (process group %d, session %s)", command, l.Launch.PGID, sanitizer.Sanitize(l.SessionID)))
	}
	return strings.Join(names, "; ")
}

func leftoverLine(leftovers []session.Leftover, sanitizer contracts.Sanitizer) string {
	verb := "run"
	if len(leftovers) == 1 {
		verb = "runs"
	}
	return fmt.Sprintf("%s from a session that crashed still %s: %s; Zest leaves them running here: stop each with `kill -TERM -<process group>`, or start `zest` in a terminal to be asked",
		agentdomain.CountOf(len(leftovers), "background command", "background commands"), verb, leftoverNames(leftovers, sanitizer))
}
