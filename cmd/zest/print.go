package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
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

var printOutputs = []string{"text", "jsonl"}

func runPrint(ctx context.Context, opts options, prompt printPrompt, stdout, stderr io.Writer, kills *killSwitch) (code int, err error) {
	if !slices.Contains(printOutputs, opts.output) {
		return agentdomain.ExitUsage, usageError{fmt.Sprintf("`--output` must be %s, got %q", conversation.JoinOr(printOutputs), opts.output)}
	}
	if opts.resume != "" && opts.cont {
		return agentdomain.ExitUsage, usageError{"`--resume` and `--continue` can't be used together"}
	}
	if _, err := symbolWidthSetting(os.Getenv); err != nil {
		return agentdomain.ExitUsage, err
	}
	reviewing, reviewRequest, err := reviewAsked(prompt, len(opts.images))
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
	attach, err := newAttachments(ctx, cfg, always(cfg))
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
	if opts.isolate && len(cfg.EnabledMCPServers()) > 0 {
		if err := printNotice(stderr, mcpOffNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}

	store, err := newJournalStore(cfg, sanitizer, stderr, logLeftFiles(ctx, logger))
	if err != nil {
		return agentdomain.ExitError, err
	}
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, always(cfg), logger)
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
		if err := providerRefused(h, cfg, sanitizer); err != nil {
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
	auto, homeNotice, err := autopilotAt(opts.auto, opts.autoSet, homeRefusesAutopilot(home, cfg.User.AskKinds()))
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
	keys, err := newKeyStore(ctx, cfg, newKeyAddress(cfg, thenRunAgain), stderr)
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
	provider, err := newProvider(ctx, cfg, keys, logger, tracerOf(tw), sanitizer, stderr)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if name := slashWord(prompt.text); !reviewing && !asking && nameOwner(extensions.active, name) != "" {
		return agentdomain.ExitUsage, onlyInSession(name, extensions.active)
	}
	if err := agentdomain.CheckPromptSize(agentdomain.Prompt{Text: prompt.text, Images: preparedImages(attached)}, 0, 0, provider.ContextWindow(cfg.Model), cfg.Model); err != nil {
		return agentdomain.ExitUsage, err
	}
	shell, err := selectShell(ctx, opts.isolateOptions, always(cfg), root, kills, func(text string) error { return printNotice(stderr, text) }, logger)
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
	watch := newRuleWatch(cfg.Paths, sanitizer, logger)
	userCfg := newUserConfig(cfg, watch)
	prompter := newLinePrompter(sanitizer, stderr)
	policy, err := newApprover(prompter, userCfg, always(cfg), home)
	if err != nil {
		return agentdomain.ExitError, err
	}
	approver := denyFirst(userCfg, isolateApprover(opts.isolateOptions, policy))
	if homeNotice != "" {
		if err := printNotice(stderr, homeNotice); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if err := showFirstRunNotice(cfg.Paths, opts.isolate, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	rules, changedRules := watch.opens(ctx, ruleView{
		seeAll: allRulesInShell,
		inUse:  userCfg.named,
		tell:   func(line string) error { return printNotice(stderr, line) },
	})
	for _, text := range changedRules {
		if err := printNotice(stderr, text); err != nil {
			return agentdomain.ExitError, err
		}
	}
	defer func() { failWith(&code, &err, rules.printChanged(ctx)) }()
	sink := newSink(opts.output, stdout, stderr, sanitizer, configFlag(cfg))
	if err := emitNotices(sink, agentdomain.Notices(extensions.notices)); err != nil {
		return agentdomain.ExitError, err
	}
	workspace := withCommands(newWorkspace(opts.isolateOptions, shell, tools), cfg, root, shell, sanitizer)
	workspace.Extensions = extensions.active
	if !opts.clean {
		if workspace.Skills, workspace.SkillCommands, err = addSkills(tools, findSkills(ctx, root, cfg, opts.isolate), workspace.Extensions, cfg.Paths, secrets, sanitizer, sink); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if !opts.isolate && len(cfg.EnabledMCPServers()) > 0 {
		defer context.AfterFunc(ctx, func() { kills.leave(stderr) })()
		config := mcpConfig(ctx, cfg, mcpServers(cfg), sanitizer, tracerOf(tw), kills)
		config.Life = mcp.LifeOfRun
		client := mcp.Connect(ctx, tellToolsChanged(config, func(text string) error { return printNotice(stderr, text) }, logger))
		defer func() {
			kills.leave(stderr)
			closeMCP(context.WithoutCancel(ctx), client, logger)
		}()
		if err := emitNotices(sink, mcpNotices(client, config.Life)); err != nil {
			return agentdomain.ExitError, err
		}
		if err := registerMCP(client.States(), tools); err != nil {
			return agentdomain.ExitError, err
		}
	}
	if workspace, err = withExplore(ctx, workspace, cfg, root, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withShells(workspace, cfg, shell, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if workspace, err = withNotes(ctx, workspace, cfg, root, shell, store, saved, sanitizer); err != nil {
		return agentdomain.ExitError, err
	}
	if reviewing || asking {
		if workspace, err = withReview(ctx, workspace, cfg, root, shell, sanitizer, saved); err != nil {
			return agentdomain.ExitError, err
		}
	}
	var agentRequest agentdomain.AgentRequest
	if asking {
		if workspace, err = withAgents(workspace, findAgents(ctx, root, newInstructionRules(cfg.Paths)), secrets, sink); err != nil {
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
		OldChats:           store.OldChats(),
		BuilderOldChats:    builderChats{OldChats: store.BuilderOldChats(), saved: saved},
		Tracer:             tel.tracer(tracerOf(tw)),
		Changes:            newReviewChanges(always(cfg)),
		Commits:            newCommits(always(cfg)),
		Reviews:            store,
		ReviewPrompts:      reviewPrompts,
		FindingsTool:       reportfindings.Tool{},
		Notes:              store,
		Snapshots:          sessionSnapshots(cfg, always(cfg), logLeftFiles(ctx, logger)),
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
	settings.SizeKey = sizeKeyOf(cfg)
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
	folders, err := sessionFoldersOf(store, started.Header.SessionID)
	if err != nil {
		return agentdomain.ExitError, err
	}
	saved.use(folders)

	info := started.Info
	info.ReadOnly = opts.readOnly || started.LeftReadOnly
	var modeNotices []string
	switch {
	case info.ReadOnly:
		modeNotices = append(modeNotices, readOnlyNotice(opts.readOnly && opts.readOnlySet, opts.readOnly))
	case opts.auto:
		modeNotices = append(modeNotices, autopilotNotice(opts.autoSet))
	}
	if warning := agentdomain.AutopilotWithoutUndo(opts.auto, info.ReadOnly, cfg.Undo); warning != "" {
		modeNotices = append(modeNotices, warning)
	}
	for _, text := range modeNotices {
		if err := printNotice(stderr, text); err != nil {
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
	settings.ExploreApprover = exploreApprover(started.Header.Root, cfg.Paths)
	settings.Asker = lineQuestioner{prompter: prompter}
	runner, err := sessions.Runner(ctx, started, settings, approver)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer closeRunnerInto(runner, &code, &err)
	runner.SnapshotOpening(ctx)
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
		logger.Info(ctx, "session model switched by `--model`", "session", info.ID, "model", opts.model)
	}
	panel := printPanel{sink: sink, stderr: stderr, logger: logger, session: info.ID, records: opts.output == "jsonl"}
	if reviewing {
		return panel.run(ctx, reviewCommand, func(ctx context.Context) agentdomain.PanelEnd {
			return runner.Review(ctx, reviewRequest)
		})
	}
	if asking {
		return panel.run(ctx, agentdomain.AgentCommand, func(ctx context.Context) agentdomain.PanelEnd {
			return runner.RunAgent(ctx, agentRequest)
		})
	}
	if name := slashWord(prompt.text); name != "" {
		if _, _, known := started.Skills.Command(prompt.text); !known {
			if tui.SettingName(name) {
				return agentdomain.ExitUsage, onlyInSession(name, extensions.active)
			}
			if err := printNotice(stderr, fmt.Sprintf("no skill is named %s, so the prompt goes to the model as typed", name)); err != nil {
				return agentdomain.ExitError, err
			}
		}
	}
	run, err := sentPrompt(ctx, started, prompt)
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

func onlyInSession(name string, active []agentdomain.ActiveExtension) error {
	return conversation.OwnErrorf("`/%s` is %s and works only in a session, not under `--print`; nothing was sent", name, whoseCommand(name, active))
}

func whoseCommand(name string, active []agentdomain.ActiveExtension) string {
	if extension := agentdomain.CommandOwner(active, name); extension != "" {
		return agentdomain.CommandOf(extension)
	}
	return "a command of Zest's own"
}

func checkFirstPrompt(ctx context.Context, prompt string, cfg configs.Config, root string, clean bool, active []agentdomain.ActiveExtension) error {
	name := slashWord(prompt)
	if name == "" {
		return nil
	}
	starts := false
	if !clean {
		_, _, starts = skillList(findSkills(ctx, root, cfg, false), active).Command(prompt)
	}
	if nameOwner(active, name) == "" && (starts || !tui.SettingName(name)) {
		return nil
	}
	return conversation.OwnErrorf("`/%s` is %s, to type in the session itself: start `zest` without it; nothing was sent", name, whoseCommand(name, active))
}

func sentPrompt(ctx context.Context, started agentservices.Session, prompt printPrompt) (agentdomain.Prompt, error) {
	var byUser []string
	if prompt.typed != "" {
		byUser = []string{prompt.typed}
	}
	name, arguments, ok := started.Skills.Command(prompt.text)
	if !ok {
		return agentdomain.Prompt{Text: prompt.text, ByUser: byUser}, nil
	}
	text, err := started.SkillCommands.Expand(ctx, name, arguments)
	if err != nil {
		return agentdomain.Prompt{}, fmt.Errorf("couldn't start the skill %s: %w", name, err)
	}
	return agentdomain.Prompt{Text: text, Typed: prompt.text, ByUser: byUser, Skill: name}, nil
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
