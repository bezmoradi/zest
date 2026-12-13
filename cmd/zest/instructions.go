package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func projectInstructions(ctx context.Context, root string, rules instructionRules, sink agentports.EventSink) (string, error) {
	var notices []string
	home, err := os.UserHomeDir()
	if err != nil {
		notices = append(notices, fmt.Sprintf("not reading your own ~/.agents/AGENTS.md: %v", err))
	}
	loaded := instructions.Load(ctx, agentsmd.New(), rules, home, root)
	loaded.Notices = append(notices, loaded.Notices...)
	for _, notice := range loaded.Notices {
		if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice}); err != nil {
			return "", fmt.Errorf("writing output: %w", err)
		}
	}
	return loaded.Block(), nil
}
