package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func runPrint(ctx context.Context, opts options, prompt string, stdout, stderr io.Writer, kills *killSwitch) (int, error) {
	if opts.output != "text" && opts.output != "jsonl" {
		return agentdomain.ExitUsage, usageError{fmt.Sprintf("--output must be text or jsonl, got %q", opts.output)}
	}
	if opts.resume != "" && opts.cont {
		return agentdomain.ExitUsage, usageError{"--resume and --continue can't be used together"}
	}
	resuming := opts.resume != "" || opts.cont
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	opts.isolateOptions = opts.settle(cfg)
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
	store, err := newJournalStore(cfg.Paths, sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitError, fmt.Errorf("opening the sessions folder: %w", err)
	}
	var old resumed
	if resuming {
		var code int
		old, code, err = openForResume(store, opts, root)
		if err != nil {
			return code, err
		}
		defer closeJournal(ctx, old.journal, logger)
		if old.header.Root != root {
			_, _ = fmt.Fprintf(stderr, "zest: session %s belongs to %s, so its commands run there, not in %s\n",
				sanitizer.Reveal(old.header.SessionID), sanitizer.Reveal(old.header.Root), sanitizer.Reveal(root))
		}
		root = old.header.Root
		cfg.Model = old.header.Model
		cfg.Provider = old.header.Provider
	} else if opts.model != "" {
		cfg.Model = opts.model
	}
	off, err := settleEvalOff(opts.evalOff, resuming, old.header, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	keys, err := newKeyStore(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	provider, err := newProvider(cfg, keys, logger, sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	shell, err := selectShell(ctx, opts.isolateOptions, cfg, root, kills, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	tools, err := newEvalTools(cfg, root, shell, sanitizer, off)
	if err != nil {
		return agentdomain.ExitError, err
	}
	approver := isolateApprover(opts.isolateOptions, newApprover(opts.yes, sanitizer, cfg))
	if opts.yes {
		_, _ = fmt.Fprintln(stderr, "zest: --yes is on: every tool call runs without asking, so the model can run any command with your permissions.")
	}
	showFirstRunNotice(cfg.Paths, stderr)
	sink := newSink(opts.output, stdout, stderr, sanitizer)

	var header session.Header
	var journal sessionports.Journal
	var state session.Resumed
	if resuming {
		report, ok, err := recoverSession(ctx, old, isolateInspector(opts.isolateOptions, cfg, old.header.Root, local.NewInspector(0)), sanitizer, stderr)
		if err != nil {
			return agentdomain.ExitError, err
		}
		if !ok {
			return agentdomain.ExitError, nil
		}
		header, journal = old.header, old.journal
		state = report.Resumed
	} else {
		started := time.Now()
		header = session.Header{
			SchemaVersion: session.SchemaVersion,
			SessionID:     newSessionID(started),
			Created:       started,
			Root:          root,
			Model:         cfg.Model,
			Provider:      cfg.Provider,
			ShellPath:     shell.info.Path,
			ShellVersion:  shell.info.Version,
			ZestVersion:   VERSION,
			EvalOff:       off.names,
			System: agentdomain.SystemPrompt(agentdomain.PromptFacts{
				OS:             promptOS(opts.isolateOptions),
				ShellPath:      shell.info.Path,
				ShellVersion:   shell.info.Version,
				SessionRoot:    root,
				StartedAt:      started,
				OutputCapBytes: cfg.MaxOutputBytes,
			}),
			Tools: tools.Specs(),
		}
		journal, err = store.Create(header)
		if err != nil {
			return agentdomain.ExitError, fmt.Errorf("creating the session journal: %w", err)
		}
		defer closeJournal(ctx, journal, logger)
		if err := journal.Append(configSnapshot(cfg, opts.yes)); err != nil {
			return agentdomain.ExitError, fmt.Errorf("recording the session journal: %w", err)
		}
	}
	applyRetention(ctx, store, cfg, header.SessionID, logger, stderr)

	info := agentdomain.SessionInfo{
		ID:           header.SessionID,
		Model:        cfg.Model,
		Provider:     cfg.Provider,
		Root:         root,
		ZestVersion:  VERSION,
		ShellPath:    shell.info.Path,
		ShellVersion: shell.info.Version,
	}
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventSessionStarted, Session: info}); err != nil {
		return agentdomain.ExitError, fmt.Errorf("writing output: %w", err)
	}
	if err := announceEditMode(sink, state.AcceptEdits); err != nil {
		return agentdomain.ExitError, fmt.Errorf("writing output: %w", err)
	}
	runner := agentservices.NewRunner(agentservices.Deps{
		Provider: provider,
		Tools:    tools,
		Approver: approver,
		Sink:     sink,
		Journal:  journal,
	}, agentservices.Config{
		Model:           cfg.Model,
		System:          header.System,
		MaxOutputTokens: cfg.MaxOutputTokens,
		Limits: agentdomain.Limits{
			MaxTurns:           cfg.MaxTurns,
			MaxToolCalls:       cfg.MaxToolCalls,
			MaxRunCostMicroUSD: cfg.MaxRunCostMicroUSD,
		},
		SessionRoot:           root,
		ResendInterruptedOnce: true,
		Tools:                 header.Tools,
		History:               state.History,
		AskAgain:              state.Unknown,
		Instructions:          projectInstructions(ctx, root, len(state.History) == 0 && off.keeps(switchAgentsMD), sink),
		AcceptEdits:           state.AcceptEdits,
		AcceptEditsFlag:       opts.accept,
	})
	logger.Info(ctx, "run started", "session", info.ID, "model", cfg.Model, "resumed", resuming)
	end := runner.Run(ctx, prompt)
	logger.Info(ctx, "run ended", "session", info.ID, "exit_code", end.ExitCode, "reason", int(end.Reason), "limit", string(end.Limit))
	return end.ExitCode, nil
}

func closeJournal(ctx context.Context, journal sessionports.Journal, logger contracts.Logger) {
	if err := journal.Close(); err != nil {
		logger.Error(ctx, "closing the session journal failed")
	}
}

func sessionRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("finding the current folder: %w", err)
	}
	root, err := filepath.EvalSymlinks(wd)
	if err != nil {
		return "", fmt.Errorf("resolving the current folder: %w", err)
	}
	return root, nil
}

func newSessionID(now time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}
