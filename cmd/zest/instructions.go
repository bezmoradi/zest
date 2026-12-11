package main

import (
	"context"

	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func projectInstructions(ctx context.Context, root string, first bool, sink agentports.EventSink) string {
	if !first {
		return ""
	}
	loaded := instructions.Load(ctx, agentsmd.New(), root)
	for _, notice := range loaded.Notices {
		_ = sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice})
	}
	return loaded.Block()
}
