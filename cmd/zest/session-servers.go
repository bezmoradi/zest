package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const toolsAfterReload = "`/reload` uses them"

type serverLink struct {
	client       *mcp.Client
	env          []string
	toolsChanged atomic.Bool
	stopped      atomic.Bool
	told         atomic.Bool
}

type sessionServer struct {
	config       configs.MCPServer
	outputLimit  int
	state        mcp.State
	link         *serverLink
	fresh        bool
	listed       bool
	toolsChanged bool
}

type uiMCP struct {
	sanitizer contracts.Sanitizer
	off       bool
	tracer    contracts.Tracer
	kills     *killSwitch
	logger    contracts.Logger
	starting  sync.Mutex
	mu        sync.Mutex
	used      []sessionServer
	next      []sessionServer
	prepared  bool
	tryAgain  bool
	ownOnly   bool
	sink      agentports.EventSink
}

func (u *uiMCP) register(ctx context.Context, cfg configs.Config, registry agentports.ToolRegistry, sink agentports.EventSink) error {
	if u.off {
		return nil
	}
	u.starting.Lock()
	defer u.starting.Unlock()
	u.discard(ctx)
	u.mu.Lock()
	u.sink = sink
	u.mu.Unlock()
	next, err := u.prepare(ctx, cfg, sink)
	if err != nil {
		if serr := u.undo(ctx, next); serr != nil {
			err = errors.Join(err, fmt.Errorf("stopping the MCP servers: %w", serr))
		}
		return err
	}
	u.mu.Lock()
	u.next, u.prepared = next, true
	u.mu.Unlock()
	states := make([]mcp.State, len(next))
	for i, server := range next {
		states[i] = server.state
		if !server.fresh && !server.listed {
			continue
		}
		if err := emitNotices(sink, serverNotices(server.state, mcp.LifeOfZest)); err != nil {
			return err
		}
	}
	return registerMCP(states, registry)
}

func (u *uiMCP) prepare(ctx context.Context, cfg configs.Config, sink agentports.EventSink) ([]sessionServer, error) {
	u.mu.Lock()
	used, tryAgain, ownOnly := slices.Clone(u.used), u.tryAgain, u.ownOnly
	u.mu.Unlock()
	wanted, env := cfg.EnabledMCPServers(), commandEnv(cfg)
	next := make([]sessionServer, len(wanted))
	var wg sync.WaitGroup
	for i, server := range wanted {
		wg.Go(func() {
			if at := slices.IndexFunc(used, func(s sessionServer) bool { return s.serves(server, env, tryAgain, ownOnly) }); at >= 0 {
				if kept, ok := used[at].kept(ctx, server, cfg.MaxOutputBytes, ownOnly); ok {
					next[i] = kept
					return
				}
			}
			next[i] = u.start(ctx, cfg, i, server, env, sink)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return next, err
	}
	return next, u.startInPlace(ctx, cfg, used, next, env, sink)
}

func (u *uiMCP) start(ctx context.Context, cfg configs.Config, position int, server configs.MCPServer, env []string, sink agentports.EventSink) sessionServer {
	link := &serverLink{env: env}
	config := mcpConfig(ctx, cfg, []mcp.Server{mcpServer(server)}, u.sanitizer, u.tracer, u.kills)
	config.Started = func(_ int, name string, kill func() error) mcp.Watch {
		return u.kills.serverStarted(position, name, kill)
	}
	config.Changed = func(name string) {
		if link.toolsChanged.CompareAndSwap(false, true) {
			tellToolsOf(name, toolsAfterReload, func(text string) error { return emitNotice(sink, text, toolsAfterReload) }, u.logger)
		}
	}
	link.client = mcp.Connect(ctx, config)
	return sessionServer{config: server, outputLimit: cfg.MaxOutputBytes, state: link.client.States()[0], link: link, fresh: true}
}

func (u *uiMCP) startInPlace(ctx context.Context, cfg configs.Config, used, next []sessionServer, env []string, sink agentports.EventSink) error {
	for i, server := range next {
		at := slices.IndexFunc(used, func(s sessionServer) bool { return s.config.Name == server.config.Name })
		if !server.fresh || server.state.Err == nil || server.config.Remote() || at < 0 || used[at].state.Err != nil || used[at].config.Remote() {
			continue
		}
		used[at].link.stopped.Store(true)
		closeMCP(context.WithoutCancel(ctx), used[at].link.client, u.logger)
		next[i] = u.start(ctx, cfg, i, server.config, env, sink)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s sessionServer) serves(server configs.MCPServer, env []string, tryAgain, ownOnly bool) bool {
	was, now := s.config, server
	was.Tools, was.StartTimeout, was.CallTimeout = conversation.ToolChoice{}, 0, 0
	now.Tools, now.StartTimeout, now.CallTimeout = conversation.ToolChoice{}, 0, 0
	if s.link.stopped.Load() || !reflect.DeepEqual(was, now) || tryAgain && (s.state.Err != nil || s.link.client.Broken()) {
		return false
	}
	if server.Remote() {
		return ownOnly || !s.link.toolsChanged.Load()
	}
	return !slices.ContainsFunc(s.link.env, func(entry string) bool { return !slices.Contains(env, entry) })
}

func (s sessionServer) kept(ctx context.Context, server configs.MCPServer, outputLimit int, ownOnly bool) (sessionServer, bool) {
	kept := s
	kept.config, kept.outputLimit, kept.fresh, kept.listed = server, outputLimit, false, false
	changed := s.link.toolsChanged.Load()
	if s.state.Err != nil || (ownOnly || !changed) && s.outputLimit == outputLimit && s.config.Tools.Equal(server.Tools) && s.config.CallTimeout == server.CallTimeout {
		return kept, true
	}
	s.link.toolsChanged.Store(false)
	state, err := s.link.client.List(ctx, mcpServer(server), outputLimit)
	if err != nil {
		s.link.toolsChanged.Store(changed)
		return sessionServer{}, false
	}
	kept.state, kept.listed, kept.toolsChanged = state, true, changed
	return kept, true
}

func (u *uiMCP) undo(ctx context.Context, next []sessionServer) error {
	var errs []error
	for _, server := range next {
		if server.toolsChanged {
			server.link.toolsChanged.Store(true)
		}
		if server.fresh {
			errs = append(errs, server.state.StopErr, server.link.client.Close(context.WithoutCancel(ctx)))
		}
	}
	return errors.Join(errs...)
}

func (u *uiMCP) discard(ctx context.Context) {
	u.mu.Lock()
	next := u.next
	u.next, u.prepared = nil, false
	u.mu.Unlock()
	u.tellStopped()
	if err := u.undo(ctx, next); err != nil {
		u.logger.Error(ctx, "stopping the MCP servers of a session that didn't open failed", "error", err.Error())
	}
}

func (u *uiMCP) tellStopped() {
	u.mu.Lock()
	used, sink := u.used, u.sink
	u.mu.Unlock()
	for _, server := range used {
		if server.link.stopped.Load() && !server.link.told.Swap(true) {
			text := fmt.Sprintf("MCP server %s had to stop for its changed settings to be tried, so it is off %s", server.config.Name, mcp.LifeOfZest.OffFor())
			if err := emitNotice(sink, text, mcp.LifeOfZest.OffFor()); err != nil {
				u.logger.Warn(context.Background(), "a notice that an MCP server stopped wasn't shown", "server", server.config.Name, "error", err.Error())
			}
		}
	}
}

func (u *uiMCP) use(ctx context.Context) (changed string) {
	u.mu.Lock()
	left, next, prepared := u.used, u.next, u.prepared
	if prepared {
		changed = serversChanged(left, next)
		for i := range next {
			next[i].fresh, next[i].listed, next[i].toolsChanged = false, false, false
		}
		u.used, u.next, u.prepared = next, nil, false
	}
	u.mu.Unlock()
	if !prepared {
		return ""
	}
	u.stop(ctx, slices.DeleteFunc(slices.Clone(left), func(server sessionServer) bool {
		return slices.ContainsFunc(next, func(s sessionServer) bool { return s.link == server.link })
	}))
	return changed
}

func serversChanged(before, now []sessionServer) string {
	var added, changed, failed, gone []string
	for _, server := range now {
		at := slices.IndexFunc(before, func(s sessionServer) bool { return s.config.Name == server.config.Name })
		switch {
		case server.fresh && server.state.Err != nil:
			failed = append(failed, server.config.Name)
		case at < 0:
			added = append(added, server.config.Name)
		case !reflect.DeepEqual(before[at].config, server.config) || !maps.Equal(toolPrints(before[at:at+1]), toolPrints([]sessionServer{server})):
			changed = append(changed, server.config.Name)
		}
	}
	for _, server := range before {
		if !slices.ContainsFunc(now, func(s sessionServer) bool { return s.config.Name == server.config.Name }) {
			gone = append(gone, server.config.Name)
		}
	}
	var parts []string
	for _, kind := range []struct {
		label string
		names []string
	}{{"new: ", added}, {"changed: ", changed}, {"didn't start: ", failed}, {"gone: ", gone}} {
		if len(kind.names) > 0 {
			parts = append(parts, kind.label+strings.Join(kind.names, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func (u *uiMCP) stop(ctx context.Context, servers []sessionServer) {
	var wg sync.WaitGroup
	for _, server := range servers {
		wg.Go(func() { closeMCP(context.WithoutCancel(ctx), server.link.client, u.logger) })
	}
	wg.Wait()
}

func (u *uiMCP) reads(ownOnly bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.tryAgain, u.ownOnly = !ownOnly, ownOnly
}

func (u *uiMCP) readsNothing() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.tryAgain, u.ownOnly = false, false
}

func (u *uiMCP) stateOf(name string) (used, failed bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	at := slices.IndexFunc(u.used, func(s sessionServer) bool { return s.config.Name == name })
	return at >= 0, at >= 0 && u.used[at].state.Err != nil
}

func (u *uiMCP) fingerprints() map[string]string {
	u.mu.Lock()
	used := u.used
	u.mu.Unlock()
	return toolPrints(used)
}

func toolPrints(servers []sessionServer) map[string]string {
	out := map[string]string{}
	for _, server := range servers {
		for _, tool := range server.state.Tools {
			out[tool.Name()] = tool.Fingerprint()
		}
	}
	return out
}

func (u *uiMCP) close(ctx context.Context) {
	u.discard(ctx)
	u.mu.Lock()
	used := u.used
	u.mu.Unlock()
	u.stop(ctx, used)
}
