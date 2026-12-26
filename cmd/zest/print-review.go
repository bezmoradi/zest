package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const reviewCommand = "review"

func reviewAsked(prompt string, images int) (asked bool, focus string, err error) {
	if slashWord(prompt) != reviewCommand {
		return false, "", nil
	}
	if images > 0 {
		return true, "", usageError{"/review takes no images"}
	}
	focus, err = agentdomain.ReviewFocus(strings.TrimPrefix(strings.TrimSpace(prompt), "/"+reviewCommand))
	return true, focus, err
}

type printPanel struct {
	sink    agentports.EventSink
	stderr  io.Writer
	logger  contracts.Logger
	session string
	records bool
}

func (p printPanel) run(ctx context.Context, what string, work func(context.Context) agentdomain.ReviewEnd) (int, error) {
	p.logger.Info(ctx, what+" started", "session", p.session)
	ended := work(ctx)
	end := ended.AsRun()
	if ended.Refused != "" {
		p.logger.Info(ctx, what+" refused", "session", p.session)
		err := errors.New(ended.Refused)
		if p.records {
			err = errors.Join(err, p.emit(end))
		}
		return end.ExitCode, err
	}
	logRunEnd(ctx, p.logger, what+" ended", p.session, end)
	if end.ExitCode == agentdomain.ExitSerious {
		text := fmt.Sprintf("exit code %d: %s", end.ExitCode, agentdomain.SeriousFindings(end.SeriousFindings))
		if err := printNotice(p.stderr, text); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if err := p.emit(end); err != nil {
		if end.Reason == agentdomain.EndCancelled {
			return end.ExitCode, err
		}
		return agentdomain.ExitError, err
	}
	return end.ExitCode, nil
}

func (p printPanel) emit(end agentdomain.RunEnd) error {
	if err := p.sink.Emit(agentdomain.Event{Kind: agentdomain.EventRunEnd, End: end}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	return nil
}
