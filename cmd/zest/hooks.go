package main

import (
	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func withHooks(ws agentports.Workspace, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) agentports.Workspace {
	if len(cfg.User.Hooks) == 0 {
		return ws
	}
	for _, h := range cfg.User.Hooks {
		ws.Hooks = append(ws.Hooks, agentdomain.Hook{Event: agentdomain.HookEvent(h.Event), Command: h.Command, Timeout: h.Timeout, Tools: h.Tools, Parallel: h.Parallel})
	}
	ws.HookRunner = bash.NewHooks(bashConfig(cfg, root, sh, sanitizer))
	return ws
}
