package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolbox"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const openingGrace = mcp.LongestStop + time.Second

const mcpOffNotice = "MCP is off under --isolate: MCP servers would run outside the container, so Zest starts and connects to none."

func mcpServer(s configs.MCPServer) mcp.Server {
	return mcp.Server{
		Name:         s.Name,
		Command:      s.Command,
		Args:         s.Args,
		Dir:          s.Dir,
		URL:          s.URL,
		ClientID:     s.ClientID,
		Issuer:       s.Issuer,
		Tools:        s.Tools,
		StartTimeout: s.StartTimeout,
		CallTimeout:  s.CallTimeout,
	}
}

func mcpServers(cfg configs.Config) []mcp.Server {
	servers := make([]mcp.Server, 0, len(cfg.MCPServers))
	for _, s := range cfg.MCPServers {
		servers = append(servers, mcpServer(s))
	}
	return servers
}

func mcpConfig(ctx context.Context, cfg configs.Config, servers []mcp.Server, sanitizer contracts.Sanitizer, tracer contracts.Tracer, kills *killSwitch) mcp.Config {
	return mcp.Config{
		Servers:        servers,
		Env:            commandEnv(cfg),
		Tokens:         mcp.NewTokenFile(cfg.Paths.Config),
		Sanitizer:      sanitizer,
		MaxOutputBytes: cfg.MaxOutputBytes,
		Secrets:        hiddenKeys(ctx, cfg),
		Escapes:        ansi.NextInEscape,
		Version:        zestVersion,
		Tracer:         tracer,
		Started:        kills.serverStarted,
	}
}

func tellToolsChanged(config mcp.Config, tell func(text string) error, logger contracts.Logger) mcp.Config {
	next := "restart Zest to use them"
	switch config.Life {
	case mcp.LifeOfSession:
		next = "start a new session to use them"
	case mcp.LifeOfRun:
		next = "this run keeps the list it started with"
	}
	config.Changed = func(server string) {
		if err := tell(fmt.Sprintf("%s changed its tools; %s", server, next)); err != nil {
			logger.Warn(context.Background(), "a notice that an MCP server changed its tools wasn't shown", "server", server, "error", err.Error())
		}
	}
	return config
}

func startServers(ctx context.Context, config mcp.Config) (*mcp.Client, error) {
	client := mcp.Connect(ctx, config)
	if err := ctx.Err(); err != nil {
		if cerr := errors.Join(client.NotStopped(), client.Close(ctx)); cerr != nil {
			err = errors.Join(err, fmt.Errorf("stopping the MCP servers: %w", cerr))
		}
		return nil, err
	}
	return client, nil
}

func mcpNotices(client *mcp.Client) []string {
	var notices []string
	for _, state := range client.States() {
		name := state.Server.Name
		for _, skipped := range state.Skipped {
			notices = append(notices, fmt.Sprintf("MCP server %s: %s", name, skipped))
		}
		if state.Err != nil {
			notices = append(notices, fmt.Sprintf("MCP server %s is off %s: %v", name, client.OffFor(), state.Err))
			if state.StopErr != nil {
				notices = append(notices, fmt.Sprintf("MCP server %s: %v", name, state.StopErr))
			}
			continue
		}
		notices = append(notices, fmt.Sprintf("MCP server %s: connected, %s", name, agentdomain.CountOf(len(state.Tools), "tool", "tools")))
	}
	return notices
}

func registerMCP(client *mcp.Client, registry agentports.ToolRegistry) error {
	var entries []toolbox.Entry
	for _, state := range client.States() {
		for _, tool := range state.Tools {
			entries = append(entries, tool)
		}
	}
	if len(entries) == 0 {
		return nil
	}
	box, err := toolbox.New(entries)
	if err != nil {
		return err
	}
	return registry.Register(box)
}

func emitNotices(sink agentports.EventSink, notices []string) error {
	for _, notice := range notices {
		if err := emitNotice(sink, notice); err != nil {
			return err
		}
	}
	return nil
}

func emitNotice(sink agentports.EventSink, notice string) error {
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice}); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	return nil
}

func closeMCP(ctx context.Context, client *mcp.Client, logger contracts.Logger) {
	if client == nil {
		return
	}
	if err := client.Close(ctx); err != nil {
		logger.Error(ctx, "stopping the MCP servers failed", "error", err.Error())
	}
}

type uiMCP struct {
	cfg       configs.Config
	sanitizer contracts.Sanitizer
	off       bool
	tracer    contracts.Tracer
	kills     *killSwitch
	logger    contracts.Logger
	starting  sync.Mutex
	mu        sync.Mutex
	client    *mcp.Client
	env       []string
	replaced  []*mcp.Client
}

func (u *uiMCP) register(ctx context.Context, env []string, registry agentports.ToolRegistry, sink agentports.EventSink) error {
	if u.off || len(u.cfg.MCPServers) == 0 {
		return nil
	}
	client, notices, err := u.connected(ctx, env, sink)
	if err != nil {
		return err
	}
	if err := emitNotices(sink, notices); err != nil {
		return err
	}
	return registerMCP(client, registry)
}

func (u *uiMCP) connected(ctx context.Context, env []string, sink agentports.EventSink) (*mcp.Client, []string, error) {
	u.starting.Lock()
	defer u.starting.Unlock()
	u.mu.Lock()
	open := u.client
	u.mu.Unlock()
	if open != nil && !u.holdsMoreThan(env) {
		return open, nil, nil
	}
	config := mcpConfig(ctx, u.cfg, mcpServers(u.cfg), u.sanitizer, u.tracer, u.kills)
	config.Env = env
	client, err := startServers(ctx, tellToolsChanged(config, func(text string) error { return emitNotice(sink, text) }, u.logger))
	if err != nil {
		return nil, nil, err
	}
	u.mu.Lock()
	u.client, u.env = client, env
	if open != nil {
		u.replaced = append(u.replaced, open)
	}
	u.mu.Unlock()
	return client, mcpNotices(client), nil
}

func (u *uiMCP) holdsMoreThan(env []string) bool {
	starts := slices.ContainsFunc(u.cfg.MCPServers, func(s configs.MCPServer) bool { return !s.Remote() })
	return starts && slices.ContainsFunc(u.env, func(entry string) bool { return !slices.Contains(env, entry) })
}

func (u *uiMCP) closeReplaced(ctx context.Context) {
	u.mu.Lock()
	replaced := u.replaced
	u.replaced = nil
	u.mu.Unlock()
	for _, client := range replaced {
		closeMCP(context.WithoutCancel(ctx), client, u.logger)
	}
}

func (u *uiMCP) close(ctx context.Context) {
	u.closeReplaced(ctx)
	u.mu.Lock()
	client := u.client
	u.mu.Unlock()
	closeMCP(context.WithoutCancel(ctx), client, u.logger)
}
