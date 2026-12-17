package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

type printPrompt struct {
	text  string
	typed string
}

func runPrint(ctx context.Context, opts options, prompt printPrompt, stdout, stderr io.Writer, kills *killSwitch) (code int, err error) {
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
	if cfg, err = effortFlag(cfg, opts.effort); err != nil {
		return agentdomain.ExitUsage, err
	}
	if opts.clean {
		cfg = withoutExtensions(cfg)
	}
	opts.isolateOptions = opts.settle(cfg)
	attach, err := newAttachments(cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	attached, err := printImages(attach, opts.images, prompt.typed)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if err := configs.EnsureDir(cfg.Paths.State); err != nil {
		return agentdomain.ExitError, fmt.Errorf("creating the state folder: %w", err)
	}
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return agentdomain.ExitError, fmt.Errorf("checking the config folder: %w", err)
	}
	logger, closeLog, err := newLogger(cfg.Paths, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer func() {
		if cerr := closeLog(); cerr != nil {
			err = errors.Join(err, cerr)
			if code == agentdomain.ExitSuccess {
				code = agentdomain.ExitError
			}
		}
	}()
	if opts.clean {
		if err := printNotice(stderr, cleanNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if opts.isolate && len(cfg.MCPServers) > 0 {
		if err := printNotice(stderr, mcpOffNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}

	root, err := sessionRoot()
	if err != nil {
		return agentdomain.ExitError, err
	}
	sanitizer := newSanitizer()
	store, err := newJournalStore(cfg.Paths, sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	lifecycle := newSessionLifecycle(store, opts.isolateOptions, cfg, false)
	var opened sessionports.Opened
	if resuming {
		var code int
		opened, code, err = findSession(lifecycle, opts, cfg, root)
		if err != nil {
			return code, err
		}
		defer closeJournalInto(opened.Journal, &code, &err)
		h := opened.Loaded.Header
		if err := providerRefused(h, cfg.Provider, sanitizer); err != nil {
			return agentdomain.ExitUsage, err
		}
		if h.Root != root {
			moved := fmt.Sprintf("session %s belongs to %s, so its commands run there, not in %s",
				sanitizer.Reveal(h.SessionID), sanitizer.Reveal(h.Root), sanitizer.Reveal(root))
			if err := printNotice(stderr, moved); err != nil {
				return agentdomain.ExitError, err
			}
		}
		root = h.Root
		cfg.Model = opened.Loaded.Model()
		if opts.model != "" {
			cfg.Model = opts.model
		}
	} else if opts.model != "" {
		cfg.Model = opts.model
	}
	home := rootHoldsHome(root)
	if opts.auto && home {
		return agentdomain.ExitUsage, autopilotRefused()
	}
	if text, ok := zestHomeNotice(cfg.Paths, root); ok {
		if err := printNotice(stderr, sanitizer.Sanitize(text)); err != nil {
			return agentdomain.ExitError, err
		}
	}
	off, err := settleEvalOff(opts.evalOff, resuming, opened.Loaded.Header)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if len(off.names) > 0 {
		if err := printNotice(stderr, "eval switches off for this session: "+strings.Join(off.names, ", ")); err != nil {
			return agentdomain.ExitError, err
		}
	}
	keys, err := newKeyStore(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	tw, err := newTraceWriter(opts.trace, cfg.Paths)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer func() {
		if terr := finishTrace(tw); terr != nil {
			err = errors.Join(err, terr)
			if code == agentdomain.ExitSuccess {
				code = agentdomain.ExitError
			}
		}
	}()
	provider, err := newProvider(cfg, keys, logger, tracerOf(tw), sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	shell, err := selectShell(ctx, opts.isolateOptions, cfg, root, kills, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	if err := shell.checkLeftovers(ctx, opened.Loaded.Entries); err != nil {
		shell.release()
		return agentdomain.ExitError, err
	}
	shell = shell.withBackground(kills)
	shell.reserveShellIDs(opened.Loaded.Entries)
	saved := &savedOutputFolder{}
	tools, err := newEvalTools(cfg, root, shell, sanitizer, off, saved)
	if err != nil {
		return agentdomain.ExitError, err
	}
	userCfg := newUserConfig(cfg)
	policy := newApprover(sanitizer, userCfg, cfg, home)
	approver := denyFirst(userCfg, isolateApprover(opts.isolateOptions, policy))
	if opts.auto {
		if err := printNotice(stderr, autopilotNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if err := showFirstRunNotice(cfg.Paths, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	sink := newSink(opts.output, stdout, stderr, sanitizer)
	workspace := withHooks(newWorkspace(opts.isolateOptions, shell, tools), cfg, root, shell, sanitizer)
	if off.keeps(switchSkills) && !opts.clean {
		if workspace.Skills, workspace.SkillCommands, err = addSkills(ctx, tools, root, cfg.Paths, sanitizer, sink); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if !opts.isolate && len(cfg.MCPServers) > 0 {
		client := connectMCP(ctx, cfg, sanitizer, tracerOf(tw))
		defer closeMCP(ctx, client, logger)
		if err := emitNotices(sink, mcpNotices(client)); err != nil {
			return agentdomain.ExitError, err
		}
		if err := registerMCP(client, tools); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if workspace, err = withExplore(workspace, cfg, root, sanitizer, saved, off); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withShells(workspace, shell, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withNotes(workspace, store, saved); err != nil {
		return agentdomain.ExitError, err
	}
	defer func() {
		if serr := shell.stopBackground(); serr != nil {
			err = errors.Join(err, serr)
			if code == agentdomain.ExitSuccess {
				code = agentdomain.ExitError
			}
		}
	}()

	sessions := agentservices.NewSessions(agentservices.SessionDeps{
		Sessions:     lifecycle,
		Workspaces:   fixedWorkspace(workspace),
		Instructions: instructionsFor{sink: sink, rules: newInstructionRules(cfg.Paths)},
		Sink:         sink,
		Outputs:      store,
		Tracer:       tracerOf(tw),
		Notes:        store,
		Snapshots:    newSnapshots(cfg.Paths),
	}, agentservices.SessionConfig{
		ZestVersion:           VERSION,
		ResendInterruptedOnce: true,
		Autopilot:             opts.auto,
		HiddenKeys:            hiddenKeys(ctx, cfg),
	})
	settings := sessionSettings(cfg, provider, opts.auto, opts.readOnly, opts.isolateOptions, off)
	var started agentservices.Session
	if resuming {
		for _, note := range resumeNotes(opened, sanitizer) {
			if err := printNotice(stderr, note); err != nil {
				return agentdomain.ExitError, err
			}
		}
		started, err = sessions.Resume(ctx, opened, nil)
		if err != nil {
			return agentdomain.ExitError, err
		}
		carryOn, err := printRecovery(started.Header, started.Recovery, sanitizer, stderr)
		if err != nil {
			return agentdomain.ExitError, err
		}
		if !carryOn {
			if opts.output == "jsonl" {
				return agentdomain.ExitError, emitBlocked(sink, opened, started.Recovery)
			}
			return agentdomain.ExitError, nil
		}
	} else {
		started, err = sessions.Create(ctx, root, settings)
		if err != nil {
			return agentdomain.ExitError, err
		}
		defer closeJournalInto(started.Journal, &code, &err)
	}
	if err := applyRetention(ctx, lifecycle, cfg, started.Header.SessionID, logger, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	if !opts.isolate {
		leftovers, err := findLeftovers(ctx, store, started.Header.Root, logger)
		if err != nil {
			return agentdomain.ExitError, err
		}
		if len(leftovers) > 0 {
			if err := printNotice(stderr, leftoverLine(leftovers, sanitizer)); err != nil {
				return agentdomain.ExitError, err
			}
		}
	}
	folder, err := store.OutputFolder(started.Header.SessionID)
	if err != nil {
		return agentdomain.ExitError, err
	}
	saved.set(folder, started.Header.SessionID)

	info := started.Info
	info.ReadOnly = opts.readOnly || started.LeftReadOnly
	if info.ReadOnly {
		if err := printNotice(stderr, readOnlyNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}
	switchNote, switching := modelFlagSwitch(info, opts.model)
	if resuming && switching {
		if err := printNotice(stderr, sanitizer.Sanitize(switchNote)); err != nil {
			return agentdomain.ExitError, err
		}
		info.Model = opts.model
	}
	if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventSessionStarted, Session: info}); err != nil {
		return agentdomain.ExitError, fmt.Errorf("writing output: %w", err)
	}
	if err := emitRecovered(sink, started.Recovery); err != nil {
		return agentdomain.ExitError, err
	}
	if err := startTrace(tw, started.Header.SessionID, info.Model, cfg.Provider, started.Header.Root); err != nil {
		return agentdomain.ExitError, err
	}
	settings.ExploreApprover = exploreApprover(started.Header.Root)
	runner, err := sessions.Runner(ctx, started, settings, approver)
	if err != nil {
		return agentdomain.ExitError, err
	}
	policy.UseAutopilot(runner)
	policy.UseRecorder(runner)
	if resuming {
		if err := policy.Record(ctx, permission.TriggerResume); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if resuming && switching {
		if err := runner.SetModel(ctx, opts.model); err != nil {
			return agentdomain.ExitError, err
		}
	}
	run, err := sentPrompt(ctx, started, prompt.text)
	if err != nil {
		return agentdomain.ExitError, err
	}
	for _, p := range attached {
		if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: "attached image " + p.Describe()}); err != nil {
			return agentdomain.ExitError, fmt.Errorf("writing output: %w", err)
		}
		run.Images = append(run.Images, p.Image)
	}
	logger.Info(ctx, "run started", "session", info.ID, "model", cfg.Model, "resumed", resuming, "images", len(run.Images))
	end := runner.Run(ctx, run)
	logRunEnd(ctx, logger, "run ended", info.ID, end)
	for end.Reason == agentdomain.EndFinished && started.Watch() != nil && waitForWatch(ctx, started.Watch()) {
		end = runner.Wake(ctx)
		logRunEnd(ctx, logger, "woken run ended", info.ID, end)
	}
	return end.ExitCode, nil
}

func waitForWatch(ctx context.Context, watch agentports.ShellWatch) bool {
	for {
		if watch.Pending() {
			return true
		}
		if !watch.Watching() {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-watch.Ready():
			return true
		}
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

func sentPrompt(ctx context.Context, started agentservices.Session, line string) (agentdomain.Prompt, error) {
	name, arguments, ok := started.Skills.Command(line)
	if !ok {
		return agentdomain.Prompt{Text: line}, nil
	}
	text, err := started.SkillCommands.Expand(ctx, name, arguments)
	if err != nil {
		return agentdomain.Prompt{}, fmt.Errorf("couldn't start the skill %s: %w", name, err)
	}
	return agentdomain.Prompt{Text: text, Typed: line, Skill: name}, nil
}

func printNotice(stderr io.Writer, text string) error {
	if _, err := fmt.Fprintf(stderr, "zest: %s\n", text); err != nil {
		return fmt.Errorf("writing a notice to stderr: %w", err)
	}
	return nil
}
