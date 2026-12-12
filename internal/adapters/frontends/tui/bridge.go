package tui

import (
	"context"
	"errors"
	"fmt"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var errChoiceCancelled = fmt.Errorf("the recovery choice was cancelled: %w", context.Canceled)

type eventMsg struct {
	ev agentdomain.Event
}

type approvalMsg struct {
	id    uint64
	req   permission.ApprovalRequest
	reply chan<- permission.Answer
}

type approvalGoneMsg struct {
	id uint64
}

type choiceMsg struct {
	id    uint64
	call  session.RunningCall
	reply chan<- session.RecoveryChoice
}

type choiceGoneMsg struct {
	id uint64
}

type sink struct {
	ui *UI
}

var _ agentports.EventSink = sink{}

func (s sink) Emit(ev agentdomain.Event) error {
	if err := s.ui.send(eventMsg{ev: ev}); err != nil {
		return err
	}
	select {
	case <-s.ui.done:
		return errClosed
	default:
		return nil
	}
}

type prompter struct {
	ui *UI
}

var _ permissionports.Prompter = (*prompter)(nil)

func (p *prompter) Ask(ctx context.Context, req permission.ApprovalRequest) (permission.Answer, error) {
	if err := ctx.Err(); err != nil {
		return permission.Answer{}, fmt.Errorf("%w: %w", permission.ErrPromptCancelled, err)
	}
	id := p.ui.approvals.Add(1)
	reply := make(chan permission.Answer, 1)
	if err := p.ui.send(approvalMsg{id: id, req: req, reply: reply}); err != nil {
		return permission.Answer{}, fmt.Errorf("%w: %w", permission.ErrPromptCancelled, err)
	}
	select {
	case answer := <-reply:
		return answer, nil
	case <-ctx.Done():
		cancelled := fmt.Errorf("%w: %w", permission.ErrPromptCancelled, ctx.Err())
		if err := p.ui.send(approvalGoneMsg{id: id}); err != nil {
			return permission.Answer{}, errors.Join(cancelled, fmt.Errorf("taking the approval off the screen: %w", err))
		}
		return permission.Answer{}, cancelled
	case <-p.ui.done:
		return permission.Answer{}, fmt.Errorf("%w: %w", permission.ErrPromptCancelled, errClosed)
	}
}

func (p *prompter) Report(_ context.Context, effect permission.Effect) error {
	if err := p.ui.send(effectMsg{effect: effect}); err != nil {
		return fmt.Errorf("showing what the approval changed: %w", err)
	}
	return nil
}

type chooser struct {
	ui *UI
}

var _ sessionports.RecoveryChooser = (*chooser)(nil)

func (c *chooser) Choose(ctx context.Context, call session.RunningCall) (session.RecoveryChoice, error) {
	if err := ctx.Err(); err != nil {
		return session.ChoiceNone, err
	}
	id := c.ui.approvals.Add(1)
	reply := make(chan session.RecoveryChoice, 1)
	if err := c.ui.send(choiceMsg{id: id, call: call, reply: reply}); err != nil {
		return session.ChoiceNone, errors.Join(errChoiceCancelled, err)
	}
	select {
	case choice := <-reply:
		if choice == session.ChoiceNone {
			return session.ChoiceNone, errChoiceCancelled
		}
		return choice, nil
	case <-ctx.Done():
		if err := c.ui.send(choiceGoneMsg{id: id}); err != nil {
			return session.ChoiceNone, errors.Join(ctx.Err(), fmt.Errorf("taking the choice off the screen: %w", err))
		}
		return session.ChoiceNone, ctx.Err()
	case <-c.ui.done:
		return session.ChoiceNone, errors.Join(errChoiceCancelled, errClosed)
	}
}
