package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolbox"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
)

const openingGrace = mcp.LongestStop + time.Second

const mcpOffNotice = "MCP is off under `--isolate`: MCP servers would run outside the container, so Zest starts and connects to none."

func mcpServer(s configs.MCPServer) mcp.Server {
	headers, problem := keyHeaders(s.Headers)
	return mcp.Server{
		Name:         s.Name,
		Command:      s.Command,
		Args:         s.Args,
		Dir:          s.Dir,
		URL:          s.URL,
		ClientID:     s.ClientID,
		Issuer:       s.Issuer,
		Headers:      headers,
		Problem:      problem,
		Tools:        s.Tools,
		StartTimeout: s.StartTimeout,
		CallTimeout:  s.CallTimeout,
	}
}

func keyHeaders(named []conversation.KeyHeader) ([]mcp.Header, error) {
	headers := make([]mcp.Header, 0, len(named))
	for _, h := range named {
		key, err := env.New(h.Variable).Load(context.Background())
		if err != nil {
			why := "which holds a space or a control character; set it to the key alone, then start Zest again"
			if errors.Is(err, keydomain.ErrKeyMissing) {
				why = "which isn't set or is empty; set it, then start Zest again (if that name is the key itself, take it out of the config file)"
			}
			return nil, &mcp.KeyError{Problem: fmt.Sprintf("its %s header takes its key from the environment variable %s, %s", h.Name, h.Variable, why)}
		}
		headers = append(headers, mcp.Header{Name: h.Name, Value: h.Line(key.Reveal()), Key: key.Reveal(), From: h})
	}
	return headers, nil
}

func mcpServers(cfg configs.Config) []mcp.Server {
	enabled := cfg.EnabledMCPServers()
	servers := make([]mcp.Server, 0, len(enabled))
	for _, s := range enabled {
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
	next := "this run keeps the list it started with"
	if config.Life == mcp.LifeOfSession {
		next = "start a new session to use them"
	}
	var told sync.Map
	config.Changed = func(server string) {
		if _, before := told.LoadOrStore(server, true); !before {
			tellToolsOf(server, next, tell, logger)
		}
	}
	return config
}

func tellToolsOf(server, next string, tell func(text string) error, logger contracts.Logger) {
	if err := tell(fmt.Sprintf("%s changed its tools; %s", server, next)); err != nil {
		logger.Warn(context.Background(), "a notice that an MCP server changed its tools wasn't shown", "server", server, "error", err.Error())
	}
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

func mcpNotices(client *mcp.Client, life mcp.Life) []agentdomain.Notice {
	var notices []agentdomain.Notice
	for _, state := range client.States() {
		notices = append(notices, serverNotices(state, life)...)
	}
	return notices
}

func serverNotices(state mcp.State, life mcp.Life) []agentdomain.Notice {
	var notices []agentdomain.Notice
	name := state.Server.Name
	for _, skipped := range state.Skipped {
		notices = append(notices, agentdomain.Notice{Text: fmt.Sprintf("MCP server %s: %s", name, skipped)})
	}
	if state.Err == nil {
		return append(notices, agentdomain.Notice{Text: fmt.Sprintf("MCP server %s: connected, %s", name, agentdomain.CountOf(len(state.Tools), "tool", "tools"))})
	}
	lead := fmt.Sprintf("MCP server %s is off%s: ", name, life.OffAfter(state.Err))
	notices = append(notices, agentdomain.Notice{Text: lead + state.Err.Error(), Own: append(conversation.OwnWords(state.Err), lead)})
	if state.StopErr != nil {
		notices = append(notices, agentdomain.Notice{Text: fmt.Sprintf("MCP server %s: %v", name, state.StopErr)})
	}
	return notices
}

func registerMCP(states []mcp.State, registry agentports.ToolRegistry) error {
	var entries []toolbox.Entry
	for _, state := range states {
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

func emitNotices(sink agentports.EventSink, notices []agentdomain.Notice) error {
	for _, notice := range notices {
		if err := emitNotice(sink, notice.Text, notice.Own...); err != nil {
			return err
		}
	}
	return nil
}

func emitNotice(sink agentports.EventSink, notice string, own ...string) error {
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice, Own: own}); err != nil {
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
