package main

import (
	"context"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	"github.com/bezmoradi/zest/internal/adapters/tools/build"
	"github.com/bezmoradi/zest/internal/adapters/tools/explore"
	"github.com/bezmoradi/zest/internal/adapters/tools/notes"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func withExplore(ctx context.Context, ws agentports.Workspace, cfg configs.Config, root string, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	noSavedOutput := &savedOutputFolder{}
	inner := tools.NewRegistry()
	readTool, err := newReadTool(ctx, cfg, root, sanitizer, noSavedOutput, readScope{insideOnly: exploreInside, neverAsks: exploreAsks})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(readTool); err != nil {
		return ws, err
	}
	searchTool, err := newSearchTool(ctx, cfg, root, sanitizer, noSavedOutput, readScope{insideOnly: exploreInside, neverAsks: exploreAsks})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(searchTool); err != nil {
		return ws, err
	}
	tool, err := explore.New(sanitizer)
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

func withShells(ws agentports.Workspace, cfg configs.Config, sh shell, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	shells := sh.backgroundShells()
	if shells == nil {
		return ws, nil
	}
	watcher := bash.NewWatcher(shells, sanitizer.Sanitize, bash.QuietNotices{First: cfg.WatchNotice, Every: cfg.WatchRepeat})
	for _, tool := range []agentports.Tool{bash.NewShellOutput(shells, sanitizer.Sanitize), bash.NewShellStop(shells, sanitizer.Sanitize, watcher), bash.NewShellWatch(watcher)} {
		if err := ws.Tools.Register(tool); err != nil {
			return ws, err
		}
	}
	ws.Watch = watcher
	return ws, nil
}

func withNotes(ws agentports.Workspace, store *jsonl.Store, saved *savedOutputFolder, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	tool, err := notes.New(store, saved.sessionID)
	if err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(tool); err != nil {
		return ws, err
	}
	if ws, err = withBuilder(ws, store.BuilderNotes(), saved, sanitizer); err != nil {
		return ws, err
	}
	return ws, checkOwnToolNames(ws.Tools)
}

func withBuilder(ws agentports.Workspace, builderNotes agentports.SessionNotes, saved *savedOutputFolder, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	buildTool, diffTool, err := build.New(sanitizer)
	if err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(buildTool); err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(diffTool); err != nil {
		return ws, err
	}
	ownNotes, err := notes.New(builderNotes, saved.sessionID)
	if err != nil {
		return ws, err
	}
	reportTool, err := build.NewReport(sanitizer)
	if err != nil {
		return ws, err
	}
	ws.BuilderTools = tools.NewView(ws.Tools, []string{buildTool.Name(), diffTool.Name(), explore.Name}, ownNotes, reportTool)
	ws.BuilderNotes = builderNotes
	return ws, nil
}
