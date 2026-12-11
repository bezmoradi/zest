package main

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func projectInstructions(ctx context.Context, root string, sink agentports.EventSink) (string, error) {
	loaded := instructions.Load(ctx, agentsmd.New(), root)
	for _, notice := range loaded.Notices {
		if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice}); err != nil {
			return "", fmt.Errorf("writing output: %w", err)
		}
	}
	return loaded.Block(), nil
}
