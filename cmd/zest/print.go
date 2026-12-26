package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/reportfindings"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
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
	if _, err := symbolWidthSetting(os.Getenv); err != nil {
		return agentdomain.ExitUsage, err
	}
	reviewing, focus, err := reviewAsked(prompt.text, len(opts.images))
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	asking, err := agentAsked(prompt.text, len(opts.images), opts.clean)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	resuming := opts.resume != "" || opts.cont
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	root, err := sessionRoot()
	if err != nil {
		return agentdomain.ExitError, err
	}
	sanitizer := newSanitizer()
	if err := ownFoldersRefused(cfg.Paths, root, sanitizer); err != nil {
		return agentdomain.ExitUsage, err
	}
	if cfg, err = effortFlag(cfg, opts.effort); err != nil {
		return agentdomain.ExitUsage, err
	}
	if opts.clean {
		cfg = cleanConfig(cfg)
	}
	opts.isolateOptions = opts.settle(cfg)
	opts.auto = flagOrConfig(opts.auto, opts.autoSet, cfg.Autopilot)
	opts.readOnly = flagOrConfig(opts.readOnly, opts.readOnlySet, cfg.ReadOnly)
	attach, err := newAttachments(ctx, cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	attached, err := printImages(attach, opts.images, prompt.typed)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	logger, closeLog, err := openLog(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer func() { failWith(&code, &err, closeLog()) }()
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

	store, err := newJournalStore(cfg, sanitizer, stderr, logLeftFiles(ctx, logger))
	if err != nil {
		return agentdomain.ExitError, err
	}
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, logger)
	var opened sessionports.Opened
	if resuming {
		var code int
		opened, code, err = findSession(lifecycle, opts, cfg, root)
		if err != nil {
			return code, err
		}
		defer closeJournalInto(opened.Journal, &code, &err)
		h := opened.Loaded.Header
		if err := rootGone(h, sanitizer); err != nil {
			return agentdomain.ExitError, err
		}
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
	auto, homeNotice, err := autopilotAt(opts.auto, opts.autoSet, home)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	opts.auto = auto
	if err := ownFoldersRefused(cfg.Paths, root, sanitizer); err != nil {
		return agentdomain.ExitUsage, err
	}
	extensions, err := loadExtensions(ctx, processExtensions(), cfg, root, opts.isolate)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if err := extensions.openFolders(cfg, root, opts.isolate); err != nil {
		return agentdomain.ExitUsage, err
	}
	keys, err := newKeyStore(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	tw, err := newTraceWriter(opts.trace, cfg.Paths)
	if err != nil {
		return agentdomain.ExitError, err
	}
	tel, err := startTelemetry(ctx, cfg, stderr, sanitizer, logger)
	if err != nil {
		return telemetryExit(err), err
	}
	defer tel.finish(ctx)
	defer func() { failWith(&code, &err, finishTrace(tw, stderr, sanitizer)) }()
	secrets := hiddenKeys(ctx, cfg)
	provider, err := newProvider(cfg, keys, logger, tracerOf(tw), sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if name := slashWord(prompt.text); !reviewing && !asking && tui.BuiltIn(name) {
		return agentdomain.ExitUsage, onlyInSession(name)
	}
	if err := agentdomain.CheckPromptSize(agentdomain.Prompt{Text: prompt.text, Images: preparedImages(attached)}, 0, provider.ContextWindow(cfg.Model), cfg.Model); err != nil {
		return agentdomain.ExitUsage, err
	}
	shell, err := selectShell(ctx, opts.isolateOptions, cfg, root, kills, func(text string) error { return printNotice(stderr, text) }, logger)
	if err != nil {
		return isolateExit(err), err
	}
	for _, text := range shell.isolateNotices(sanitizer) {
		if err := printNotice(stderr, text); err != nil {
			shell.release()
			return agentdomain.ExitError, err
		}
	}
	if err := shell.checkLeftovers(ctx, opened.Loaded.Entries); err != nil {
		shell.release()
		return agentdomain.ExitError, err
	}
	shell = shell.withBackground(kills)
	shell.reserveShellIDs(opened.Loaded.Entries)
	saved := &savedOutputFolder{}
	tools, err := newTools(ctx, cfg, root, shell, sanitizer, saved, extensions)
	if err != nil {
		return agentdomain.ExitError, err
	}
	userCfg := newUserConfig(cfg)
	prompter := newLinePrompter(sanitizer, stderr)
	policy := newApprover(prompter, userCfg, cfg, home)
	approver := denyFirst(userCfg, isolateApprover(opts.isolateOptions, policy))
	if homeNotice != "" {
		if err := printNotice(stderr, homeNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if err := showFirstRunNotice(cfg.Paths, opts.isolate, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	sink := newSink(opts.output, stdout, stderr, sanitizer)
	if err := emitNotices(sink, extensions.notices); err != nil {
		return agentdomain.ExitError, err
	}
	workspace := withCommands(newWorkspace(opts.isolateOptions, shell, tools), cfg, root, shell, sanitizer)
	workspace.Extensions = extensions.active
	if !opts.clean {
		if workspace.Skills, workspace.SkillCommands, err = addSkills(ctx, tools, root, cfg.Paths, secrets, sanitizer, sink); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if !opts.isolate && len(cfg.MCPServers) > 0 {
		defer context.AfterFunc(ctx, func() { kills.leave(stderr) })()
		config := mcpConfig(ctx, cfg, mcpServers(cfg), sanitizer, tracerOf(tw), kills)
		config.Life = mcp.LifeOfRun
		client := mcp.Connect(ctx, tellToolsChanged(config, func(text string) error { return printNotice(stderr, text) }, logger))
		defer func() {
			kills.leave(stderr)
			closeMCP(context.WithoutCancel(ctx), client, logger)
		}()
		if err := emitNotices(sink, mcpNotices(client)); err != nil {
			return agentdomain.ExitError, err
		}
		if err := registerMCP(client, tools); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if workspace, err = withExplore(ctx, workspace, cfg, root, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withShells(workspace, cfg, shell, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withNotes(workspace, store, saved, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if reviewing || asking {
		if workspace, err = withReview(ctx, workspace, cfg, root, shell, sanitizer, saved); err != nil {
			return agentdomain.ExitError, err
		}
	}
	var agentRequest agentdomain.AgentRequest
	if asking {
		if workspace, err = withAgents(ctx, workspace, root, cfg.Paths, secrets, sink); err != nil {
			return agentdomain.ExitError, err
		}
		if agentRequest, err = workspace.Agents.Request(agentInput(prompt.text), agentdomain.AgentListCLI); err != nil {
			shell.release()
			return agentdomain.ExitUsage, errors.New(sanitizer.Reveal(err.Error()))
		}
	}

	sessions := agentservices.NewSessions(agentservices.SessionDeps{
		Sessions:           lifecycle,
		Workspaces:         fixedWorkspace(workspace),
		Instructions:       sessionInstructions(cfg.Paths),
		ReviewInstructions: reviewerInstructions(cfg.Paths),
		Sink:               sink,
		Outputs:            store,
		Tracer:             tel.tracer(tracerOf(tw)),
		Changes:            newReviewChanges(cfg),
		Commits:            newCommits(cfg),
		Reviews:            store,
		ReviewPrompts:      reviewPrompts,
		FindingsTool:       reportfindings.Tool{},
		Notes:              store,
		Snapshots:          newSnapshots(cfg, logLeftFiles(ctx, logger)),
		Filters:            processExtensions(),
		Checks:             processExtensions(),
		Sanitizer:          sanitizer,
		TypedText:          typedText,
	}, agentservices.SessionConfig{
		ZestVersion:           zestVersion,
		ResendInterruptedOnce: true,
		HiddenKeys:            secrets,
		WaysOn:                agentdomain.PrintWays,
		ResumeCommand:         opts.resumeCommandOf(cfg),
	})
	settings := sessionSettings(cfg, provider, opts.auto, opts.readOnly, opts.isolateOptions)
	settings.ChecksMustFinish = true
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
		carryOn, err := printRecovery(opened, started.Recovery, sanitizer, stderr)
		if err != nil {
			return agentdomain.ExitError, err
		}
		if !carryOn {
			if opts.output == "jsonl" {
				return agentdomain.ExitError, emitBlocked(sink, opened, started.Recovery)
			}
			return agentdomain.ExitError, nil
		}
		logger.Info(ctx, "session resumed", "session", started.Header.SessionID, "model", started.Info.Model)
	} else {
		started, err = sessions.Create(ctx, root, settings)
		if err != nil {
			return agentdomain.ExitError, err
		}
		defer closeJournalInto(started.Journal, &code, &err)
		logger.Info(ctx, "session started", "session", started.Header.SessionID, "provider", cfg.Provider, "model", cfg.Model)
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
	for _, text := range hookNotices(cfg, root, opts.isolate) {
		if err := printNotice(stderr, sanitizer.Sanitize(text)); err != nil {
			return agentdomain.ExitError, err
		}
	}
	folder, err := store.OutputFolder(started.Header.SessionID)
	if err != nil {
		return agentdomain.ExitError, err
	}
	saved.set(folder, started.Header.SessionID)

	info := started.Info
	info.ReadOnly = opts.readOnly || started.LeftReadOnly
	modeNotice := ""
	switch {
	case info.ReadOnly:
		modeNotice = readOnlyNotice(opts.readOnly && opts.readOnlySet, opts.readOnly)
	case opts.auto:
		modeNotice = autopilotNotice(opts.autoSet)
	}
	if modeNotice != "" {
		if err := printNotice(stderr, modeNotice); err != nil {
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
	defer func() { failWith(&code, &err, forgetUnsavedTrace(tw, store, cfg.Paths, started.Header.SessionID)) }()
	settings.ExploreApprover = exploreApprover(started.Header.Root)
	settings.Asker = lineQuestioner{prompter: prompter}
	runner, err := sessions.Runner(ctx, started, settings, approver)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer closeRunnerInto(runner, &code, &err)
	defer func() {
		stopped, serr := shell.stopBackground()
		if stopped > 0 {
			serr = printNotice(stderr, stoppedShells(stopped))
		}
		failWith(&code, &err, serr)
	}()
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
		logger.Info(ctx, "session model switched by --model", "session", info.ID, "model", opts.model)
	}
	panel := printPanel{sink: sink, stderr: stderr, logger: logger, session: info.ID, records: opts.output == "jsonl"}
	if reviewing {
		return panel.run(ctx, reviewCommand, func(ctx context.Context) agentdomain.ReviewEnd {
			return runner.Review(ctx, agentdomain.ReviewRequest{Focus: focus})
		})
	}
	if asking {
		return panel.run(ctx, agentdomain.AgentCommand, func(ctx context.Context) agentdomain.ReviewEnd {
			return runner.RunAgent(ctx, agentRequest)
		})
	}
	if name := slashWord(prompt.text); name != "" {
		if _, _, known := started.Skills.Command(prompt.text); !known {
			if tui.SettingName(name) {
				return agentdomain.ExitUsage, onlyInSession(name)
			}
			if err := printNotice(stderr, fmt.Sprintf("no skill is named %s, so the prompt goes to the model as typed", name)); err != nil {
				return agentdomain.ExitError, err
			}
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
	}
	run.Images = preparedImages(attached)
	if err := runner.CanSend(run); err != nil {
		return agentdomain.ExitUsage, err
	}
	logger.Info(ctx, "run started", "session", info.ID, "images", len(run.Images))
	end := runner.Run(ctx, run)
	logRunEnd(ctx, logger, "run ended", info.ID, end)
	for end.Reason == agentdomain.EndFinished && started.Watch() != nil {
		news, stopped := waitForWatch(ctx, started.Watch())
		if stopped {
			end = agentdomain.CancelledEnd()
			logRunEnd(ctx, logger, "wait for a watched command ended", info.ID, end)
			if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventRunEnd, End: end}); err != nil {
				return end.ExitCode, fmt.Errorf("writing output: %w", err)
			}
			break
		}
		if !news {
			break
		}
		end = runner.Wake(ctx)
		logRunEnd(ctx, logger, "woken run ended", info.ID, end)
	}
	return end.ExitCode, nil
}

func waitForWatch(ctx context.Context, watch agentports.ShellWatch) (news, stopped bool) {
	for {
		watching := watch.Watching()
		if watch.Pending() {
			return true, false
		}
		if !watching {
			return false, false
		}
		select {
		case <-ctx.Done():
			return false, true
		case <-watch.Ready():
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

var leadingSlashWord = regexp.MustCompile(`^/([a-z0-9][a-z0-9-]*)(?:\s|$)`)

func slashWord(prompt string) string {
	m := leadingSlashWord.FindStringSubmatch(strings.TrimSpace(prompt))
	if m == nil {
		return ""
	}
	return m[1]
}

func onlyInSession(name string) error {
	return fmt.Errorf("/%s is a command of Zest's own and works only in a session, not under --print; nothing was sent", name)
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

func preparedImages(attached []conversation.Prepared) []conversation.Image {
	images := make([]conversation.Image, 0, len(attached))
	for _, p := range attached {
		images = append(images, p.Image)
	}
	return images
}
