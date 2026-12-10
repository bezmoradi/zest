package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

const (
	needsTerminal = `the interactive session needs a terminal; use zest --print "<prompt>" to run once`
	yesNotice     = "--yes is on: every tool call runs without asking, so the model can run any command with your permissions."
)

func runInteractive(ctx context.Context, opts options, prompt string, stdin io.Reader, stdout, stderr io.Writer, kills *killSwitch) (int, error) {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return agentdomain.ExitUsage, usageError{needsTerminal}
	}
	cfg, err := configs.Load(os.Getenv)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if opts.model != "" {
		cfg.Model = opts.model
	}
	if err := configs.EnsureDir(cfg.Paths.State); err != nil {
		return agentdomain.ExitError, fmt.Errorf("creating the state folder: %w", err)
	}
	logger, closeLog := newLogger(cfg.Paths, stderr)
	defer closeLog()

	root, err := sessionRoot()
	if err != nil {
		return agentdomain.ExitError, err
	}
	sanitizer := newSanitizer()
	keys, err := newKeyStore(ctx, cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	provider, err := buildProvider(cfg, keys, logger)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	shell, err := newShell(ctx, cfg, root, kills)
	if err != nil {
		return agentdomain.ExitError, err
	}
	tools, err := newTools(cfg, root, shell, sanitizer)
	if err != nil {
		return agentdomain.ExitError, err
	}

	var notices []string
	if text, ok := takeFirstRunNotice(cfg.Paths); ok {
		notices = append(notices, text)
	}
	if opts.yes {
		notices = append(notices, yesNotice)
	}
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		notices = append(notices, text)
	}

	ui := tui.New(tui.Config{
		In:        in,
		Out:       out,
		Sanitizer: sanitizer,
		Model:     cfg.Model,
		Yes:       opts.yes,
		Notices:   notices,
		Prompt:    prompt,
		Kill:      kills.fire,
	})
	kills.onForce(ui.ForceQuit)
	approver := services.NewPolicy(services.PolicyConfig{Yes: opts.yes}, ui.Prompter())
	session := sessionStarter{
		ctx:      ctx,
		cfg:      cfg,
		root:     root,
		shell:    shell,
		provider: provider,
		tools:    tools,
		sink:     ui.Sink(),
		logger:   logger,
	}
	return ui.Run(ctx, func(model string) (tui.Session, error) {
		return session.start(model, approver)
	})
}

type sessionStarter struct {
	ctx      context.Context
	cfg      configs.Config
	root     string
	shell    shell
	provider conversationports.Provider
	tools    agentports.ToolRegistry
	sink     agentports.EventSink
	logger   contracts.Logger
}

func (s sessionStarter) start(model string, approver *services.Policy) (tui.Session, error) {
	started := time.Now()
	info := agentdomain.SessionInfo{
		ID:           newSessionID(started),
		Model:        model,
		Provider:     s.cfg.Provider,
		Root:         s.root,
		ZestVersion:  VERSION,
		ShellPath:    s.shell.info.Path,
		ShellVersion: s.shell.info.Version,
	}
	system := agentdomain.SystemPrompt(agentdomain.PromptFacts{
		OS:             runtime.GOOS,
		ShellPath:      s.shell.info.Path,
		ShellVersion:   s.shell.info.Version,
		SessionRoot:    s.root,
		StartedAt:      started,
		OutputCapBytes: s.cfg.MaxOutputBytes,
	})
	runner := agentservices.NewRunner(agentservices.Deps{
		Provider: s.provider,
		Tools:    s.tools,
		Approver: approver,
		Sink:     s.sink,
	}, agentservices.Config{
		Model:           model,
		System:          system,
		MaxOutputTokens: s.cfg.MaxOutputTokens,
		Limits: agentdomain.Limits{
			MaxTurns:           s.cfg.MaxTurns,
			MaxToolCalls:       s.cfg.MaxToolCalls,
			MaxRunCostMicroUSD: s.cfg.MaxRunCostMicroUSD,
		},
		SessionRoot:           s.root,
		ResendInterruptedOnce: true,
	})
	s.logger.Info(s.ctx, "session started", "session", info.ID, "model", model)
	return tui.Session{Info: info, Runner: loggedRunner{runner: runner, logger: s.logger, session: info.ID}}, nil
}

type loggedRunner struct {
	runner  agentports.Runner
	logger  contracts.Logger
	session string
}

func (r loggedRunner) Run(ctx context.Context, prompt string) agentdomain.RunEnd {
	r.logger.Info(ctx, "run started", "session", r.session)
	end := r.runner.Run(ctx, prompt)
	r.logger.Info(ctx, "run ended", "session", r.session, "exit_code", end.ExitCode, "reason", int(end.Reason), "limit", string(end.Limit))
	return end
}
