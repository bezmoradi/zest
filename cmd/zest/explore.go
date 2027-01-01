package main

import (
	"context"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/askuser"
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
	readTool, err := newReadTool(ctx, cfg, root, sanitizer, noSavedOutput, readScope{insideOnly: exploreInside, neverAsks: exploreAsks, oldChat: noOldChat})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(readTool); err != nil {
		return ws, err
	}
	searchTool, err := newSearchTool(ctx, cfg, root, sanitizer, noSavedOutput, readScope{insideOnly: exploreInside, neverAsks: exploreAsks, oldChat: noOldChat})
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

func exploreApprover(root string, paths configs.Paths) permissionports.Approver {
	return services.NewPolicy(services.PolicyConfig{RootHoldsHome: rootHoldsHome(root), NeverAsks: exploreAsks, Places: places(paths)}, nil)
}

func quietNotices(cfg configs.Config) bash.QuietNotices {
	return bash.QuietNotices{First: cfg.WatchNotice, Every: cfg.WatchRepeat}
}

func withShells(ws agentports.Workspace, cfg configs.Config, sh shell, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	shells := sh.backgroundShells()
	if shells == nil {
		return ws, nil
	}
	watcher := sh.watcher
	if watcher == nil {
		watcher = bash.NewWatcher(shells, sanitizer.Sanitize, quietNotices(cfg))
	}
	for _, tool := range []agentports.Tool{bash.NewShellOutput(shells, sanitizer.Sanitize, cfg.MaxOutputBytes), bash.NewShellStop(shells, sanitizer.Sanitize, cfg.MaxOutputBytes, watcher), bash.NewShellWatch(watcher)} {
		if err := ws.Tools.Register(tool); err != nil {
			return ws, err
		}
	}
	ws.Watch = watcher
	return ws, nil
}

func withNotes(ctx context.Context, ws agentports.Workspace, cfg configs.Config, root string, sh shell, store *jsonl.Store, saved *savedOutputFolder, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	tool, err := notes.New(store, saved.sessionID)
	if err != nil {
		return ws, err
	}
	if err := ws.Tools.Register(tool); err != nil {
		return ws, err
	}
	readers, err := newReaders(ctx, cfg, root, sh, sanitizer, saved, saved.ofBuilder)
	if err != nil {
		return ws, err
	}
	if ws, err = withBuilder(ws, store.BuilderNotes(), readers, saved, sanitizer); err != nil {
		return ws, err
	}
	return ws, checkOwnToolNames(ws.Tools)
}

func withBuilder(ws agentports.Workspace, builderNotes agentports.SessionNotes, readers []agentports.Tool, saved *savedOutputFolder, sanitizer contracts.Sanitizer) (agentports.Workspace, error) {
	buildTool, diffTool, messageTool, err := build.New(sanitizer)
	if err != nil {
		return ws, err
	}
	for _, tool := range []agentports.Tool{buildTool, diffTool, messageTool} {
		if err := ws.Tools.Register(tool); err != nil {
			return ws, err
		}
	}
	ownNotes, err := notes.NewForBuilder(builderNotes, saved.sessionID)
	if err != nil {
		return ws, err
	}
	reportTool, err := build.NewReport(sanitizer)
	if err != nil {
		return ws, err
	}
	ws.BuilderTools = tools.NewView(ws.Tools, []string{buildTool.Name(), diffTool.Name(), messageTool.Name(), explore.Name, askuser.Name}, append(readers, ownNotes, reportTool)...)
	ws.BuilderNotes = builderNotes
	return ws, nil
}
