package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
)

func runPrint(ctx context.Context, opts options, prompt string, stdout, stderr io.Writer, kills *killSwitch) (int, error) {
	if opts.output != "text" && opts.output != "jsonl" {
		return agentdomain.ExitUsage, usageError{fmt.Sprintf("--output must be text or jsonl, got %q", opts.output)}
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
	provider, err := newProvider(cfg, keys, logger, sanitizer, stderr)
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
	approver := newApprover(opts.yes, sanitizer)
	if opts.yes {
		_, _ = fmt.Fprintln(stderr, "zest: --yes is on: every tool call runs without asking, so the model can run any command with your permissions.")
	}
	showFirstRunNotice(cfg.Paths, stderr)
	sink := newSink(opts.output, stdout, stderr, sanitizer)

	started := time.Now()
	info := agentdomain.SessionInfo{
		ID:           newSessionID(started),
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
	system := agentdomain.SystemPrompt(agentdomain.PromptFacts{
		OS:             runtime.GOOS,
		ShellPath:      shell.info.Path,
		ShellVersion:   shell.info.Version,
		SessionRoot:    root,
		StartedAt:      started,
		OutputCapBytes: cfg.MaxOutputBytes,
	})
	runner := agentservices.NewRunner(agentservices.Deps{
		Provider: provider,
		Tools:    tools,
		Approver: approver,
		Sink:     sink,
	}, agentservices.Config{
		Model:           cfg.Model,
		System:          system,
		MaxOutputTokens: cfg.MaxOutputTokens,
		Limits: agentdomain.Limits{
			MaxTurns:           cfg.MaxTurns,
			MaxToolCalls:       cfg.MaxToolCalls,
			MaxRunCostMicroUSD: cfg.MaxRunCostMicroUSD,
		},
		SessionRoot:           root,
		ResendInterruptedOnce: true,
	})
	logger.Info(ctx, "run started", "session", info.ID, "model", cfg.Model)
	end := runner.Run(ctx, prompt)
	logger.Info(ctx, "run ended", "session", info.ID, "exit_code", end.ExitCode, "reason", int(end.Reason), "limit", string(end.Limit))
	return end.ExitCode, nil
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
