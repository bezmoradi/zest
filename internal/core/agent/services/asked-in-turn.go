package services

import (
	"context"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/conversation/ports"
)

type askedInTurn struct {
	ports.Provider
	asking *turns
}

func (p askedInTurn) Stream(ctx context.Context, req conversation.Request, onText conversation.OnText) (conversation.Response, error) {
	if !p.wait(ctx, req) {
		return conversation.Response{}, ctx.Err()
	}
	defer p.asking.give()
	return p.Provider.Stream(ctx, req, onText)
}

func (p askedInTurn) Compact(ctx context.Context, req conversation.Request, focus string) (conversation.Response, error) {
	if !p.wait(ctx, req) {
		return conversation.Response{}, ctx.Err()
	}
	defer p.asking.give()
	return p.Provider.Compact(ctx, req, focus)
}

func (p askedInTurn) wait(ctx context.Context, req conversation.Request) bool {
	if p.asking.takeIfFree() {
		return true
	}
	req.Queues(true)
	if !p.asking.take(ctx) {
		return false
	}
	req.Queues(false)
	return true
}
