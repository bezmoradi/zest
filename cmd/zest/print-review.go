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

func reviewAsked(prompt printPrompt, images int) (asked bool, req agentdomain.ReviewRequest, err error) {
	if slashWord(prompt.text) != reviewCommand {
		return false, req, nil
	}
	if images > 0 {
		return true, req, usageError{"`/review` takes no images"}
	}
	after := func(text string) string { return strings.TrimPrefix(strings.TrimSpace(text), "/"+reviewCommand) }
	if _, err = agentdomain.ReviewFocus(after(prompt.text)); err != nil {
		return true, req, err
	}
	if req.Typed, err = agentdomain.ReviewFocus(after(prompt.typed)); err != nil {
		return true, req, err
	}
	piped := strings.TrimPrefix(prompt.text, prompt.typed)
	if prompt.typed == "" {
		piped = after(piped)
	}
	req.Piped, err = agentdomain.ReviewFocus(piped)
	return true, req, err
}

type printPanel struct {
	sink    agentports.EventSink
	stderr  io.Writer
	logger  contracts.Logger
	session string
	records bool
}

func (p printPanel) run(ctx context.Context, what string, work func(context.Context) agentdomain.PanelEnd) (int, error) {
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
