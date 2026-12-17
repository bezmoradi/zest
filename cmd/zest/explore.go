package main

import (
	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	"github.com/bezmoradi/zest/internal/adapters/tools/explore"
	"github.com/bezmoradi/zest/internal/adapters/tools/notes"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func withExplore(ws agentports.Workspace, cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, off evalOff) (agentports.Workspace, error) {
	if !off.keeps(switchExplore) {
		return ws, nil
	}
	inner := tools.NewRegistry()
	readTool, err := newReadTool(cfg, root, sanitizer, saved, readScope{insideOnly: exploreInside, neverAsks: exploreAsks, searchTool: true})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(readTool); err != nil {
		return ws, err
	}
	searchTool, err := newSearchTool(cfg, root, sanitizer, saved, readScope{insideOnly: exploreInside, neverAsks: exploreAsks})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(searchTool); err != nil {
		return ws, err
	}
	tool, err := explore.New(sanitizer, off.keeps(switchRead), off.keeps(switchSearch))
	if err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(tool); err != nil {
		return ws, err
	}
	ws.ExploreTools = inner
	return ws, nil
}

func exploreApprover(root string) permissionports.Approver {
	return services.NewPolicy(services.PolicyConfig{RootHoldsHome: rootHoldsHome(root), NeverAsks: exploreAsks}, nil)
}

func withShells(ws agentports.Workspace, sh shell, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	shells := sh.backgroundShells()
	if shells == nil {
		return ws, nil
	}
	watcher := bash.NewWatcher(shells, sanitizer.Sanitize)
	for _, tool := range []agentports.Tool{bash.NewShellOutput(shells, sanitizer.Sanitize), bash.NewShellStop(shells, sanitizer.Sanitize, watcher), bash.NewShellWatch(watcher)} {
		if err := ws.Tools.Register(tool); err != nil {
			return ws, err
		}
	}
	ws.Watch = watcher
	return ws, nil
}

func withNotes(ws agentports.Workspace, store agentports.SessionNotes, saved *savedOutputFolder) (agentports.Workspace, error) {
	tool, err := notes.New(store, saved.sessionID)
	if err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(tool); err != nil {
		return ws, err
	}
	return ws, nil
}
