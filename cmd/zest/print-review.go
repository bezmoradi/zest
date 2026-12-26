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

type printReview struct {
	reviewer agentports.Reviewer
	sink     agentports.EventSink
	stderr   io.Writer
	logger   contracts.Logger
	session  string
	records  bool
}

func (p printReview) run(ctx context.Context, focus string) (int, error) {
	p.logger.Info(ctx, "review started", "session", p.session)
	reviewed := p.reviewer.Review(ctx, agentdomain.ReviewRequest{Focus: focus})
	end := reviewed.AsRun()
	if reviewed.Refused != "" {
		p.logger.Info(ctx, "review refused", "session", p.session)
		err := errors.New(reviewed.Refused)
		if p.records {
			err = errors.Join(err, p.emit(end))
		}
		return end.ExitCode, err
	}
	logRunEnd(ctx, p.logger, "review ended", p.session, end)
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

func (p printReview) emit(end agentdomain.RunEnd) error {
	if err := p.sink.Emit(agentdomain.Event{Kind: agentdomain.EventRunEnd, End: end}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	return nil
}
