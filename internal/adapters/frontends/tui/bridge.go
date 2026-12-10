package tui

import (
	"context"
	"fmt"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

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
		_ = p.ui.send(approvalGoneMsg{id: id})
		return permission.Answer{}, fmt.Errorf("%w: %w", permission.ErrPromptCancelled, ctx.Err())
	case <-p.ui.done:
		return permission.Answer{}, fmt.Errorf("%w: %w", permission.ErrPromptCancelled, errClosed)
	}
}
