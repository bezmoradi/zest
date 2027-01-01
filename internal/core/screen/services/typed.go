package services

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
)

func (d *Drawers) Commands() []domain.OtherCommand {
	d.mu.Lock()
	defer d.mu.Unlock()
	var commands []domain.OtherCommand
	for _, b := range d.drawers {
		commands = append(commands, b.Commands...)
	}
	return commands
}

func (d *Drawers) Signs() []domain.OtherSign {
	d.mu.Lock()
	defer d.mu.Unlock()
	var signs []domain.OtherSign
	for _, b := range d.drawers {
		if b.Words != nil {
			signs = append(signs, domain.OtherSign{Extension: b.Name, Sign: b.Sign})
		}
	}
	return signs
}

func (d *Drawers) Open(ctx context.Context, q domain.CommandQuestion) (domain.CommandReply, error) {
	d.mu.Lock()
	b := d.named(func(b *drawer) bool {
		return slices.ContainsFunc(b.Commands, func(c domain.OtherCommand) bool { return c.Name == q.Command })
	})
	var stopped error
	if b != nil && b.stopped() {
		stopped = &domain.StoppedError{Failures: failuresToStop, Why: b.why}
	}
	d.mu.Unlock()
	switch {
	case b == nil:
		return domain.CommandReply{}, errStopped
	case stopped != nil:
		return domain.CommandReply{}, stopped
	case len(q.Chosen) >= domain.MaxScreensInARow:
		return domain.CommandReply{}, fmt.Errorf("it showed %d screens in a row, and no more are allowed", domain.MaxScreensInARow)
	}
	return ask(ctx, d, b, turn{places: d.typed, limit: timeLimit, wait: timeLimit + viewWait}, func(ctx context.Context) (domain.CommandReply, int, error) {
		reply, err := b.Screens.Open(ctx, q)
		if err == nil {
			reply.Screen.Title, reply.Input = d.clean(reply.Screen.Title), d.clean(reply.Input)
			d.cleanRecords(reply.Screen.Rows)
			err = domain.CheckCommandReply(reply)
		}
		return reply, reply.NetworkUses, err
	})
}

func (d *Drawers) Suggest(ctx context.Context, q domain.SuggestQuestion) []domain.Suggestion {
	b := d.first(func(b *drawer) bool { return b.Words != nil && b.Sign == q.Sign.Sign })
	if b == nil || !d.hasItsTurn(ctx, b) {
		return nil
	}
	reply, err := ask(ctx, d, b, turn{places: d.typed, limit: timeLimit, wait: timeLimit + viewWait}, func(ctx context.Context) (domain.SuggestReply, int, error) {
		q.Word = d.clean(q.Word)
		reply, err := b.Words.Suggest(ctx, q)
		if err == nil {
			for at := range reply.Suggestions {
				reply.Suggestions[at].Text, reply.Suggestions[at].About = d.clean(reply.Suggestions[at].Text), d.clean(reply.Suggestions[at].About)
			}
			err = domain.CheckSuggestions(reply.Suggestions)
		}
		return reply, reply.NetworkUses, err
	})
	if err != nil {
		return nil
	}
	return reply.Suggestions
}

func (d *Drawers) hasItsTurn(ctx context.Context, b *drawer) bool {
	for ctx.Err() == nil {
		d.mu.Lock()
		rest := askedAtMost - time.Since(b.suggested)
		if rest <= 0 {
			b.suggested = time.Now()
		}
		d.mu.Unlock()
		if rest <= 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-b.ctx.Done():
			return false
		case <-time.After(rest):
		}
	}
	return false
}
