package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/commanduses/jsonfile"
	"github.com/bezmoradi/zest/internal/adapters/files/osroot"
	"github.com/bezmoradi/zest/internal/adapters/frontends/parts"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/loggers/trace"
	"github.com/bezmoradi/zest/internal/adapters/tools/askuser"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	"github.com/bezmoradi/zest/internal/adapters/tools/notes"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	"github.com/bezmoradi/zest/internal/adapters/tools/reportfindings"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	screenservices "github.com/bezmoradi/zest/internal/core/screen/services"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	needsTerminal = "the interactive session needs a terminal; use `zest --print \"<prompt>\"` to run once"
)

func runInteractive(ctx context.Context, opts options, prompt string, release releaseNotices, stdin io.Reader, stdout, stderr io.Writer, kills *killSwitch) (code int, err error) {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return agentdomain.ExitUsage, usageError{needsTerminal}
	}
	if problem := terminalProblem(os.Getenv); problem != "" {
		return agentdomain.ExitUsage, usageError{"the interactive session needs " + problem + "; use `zest --print \"<prompt>\"` to run once"}
	}
	if opts.resume != "" && opts.cont {
		return agentdomain.ExitUsage, usageError{"`--resume` and `--continue` can't be used together"}
	}
	symbolWidth, err := symbolWidthSetting(os.Getenv)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	cwd, err := sessionRoot()
	if err != nil {
		return agentdomain.ExitError, err
	}
	sanitizer := newSanitizer()
	if err := ownFoldersRefused(cfg.Paths, cwd, sanitizer); err != nil {
		return agentdomain.ExitUsage, err
	}
	if _, err := effortFlag(cfg, opts.effort); err != nil {
		return agentdomain.ExitUsage, err
	}
	themes := newThemeFiles(cfg.Paths)
	aboutThemes := themes.rewriteOlder(ctx)
	defer func() {
		for _, text := range aboutThemes {
			failWith(&code, &err, printNotice(stderr, sanitizer.Reveal(text)))
		}
	}()
	closing := setupSettings
	if !opts.clean {
		closing += setupGuide
	}
	cfg, welcomed, code, err := offerSetup(ctx, opts.config, cfg, closing, in, out)
	if err != nil {
		return code, err
	}
	if cfg, err = effortFlag(cfg, opts.effort); err != nil {
		return agentdomain.ExitUsage, err
	}
	if opts.clean {
		cfg = cleanConfig(cfg)
	}
	opts.auto = flagOrConfig(opts.auto, opts.autoSet, cfg.Autopilot)
	opts.readOnly = flagOrConfig(opts.readOnly, opts.readOnlySet, cfg.ReadOnly)
	theme, err := themeAtStart(cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	fileModel, fileConfig := knownModel{id: cfg.Model}, cfg
	opts.isolateOptions = opts.settle(cfg)
	logger, closeLog, err := openLog(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer func() { failWith(&code, &err, closeLog()) }()

	var notes bytes.Buffer
	store, err := newJournalStore(cfg, sanitizer, &notes, logLeftFiles(ctx, logger))
	if err != nil {
		return agentdomain.ExitError, err
	}
	var sessions *uiSessions
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, func() configs.Config { return sessions.config() }, logger)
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
	sessions = &uiSessions{ctx: ctx, auto: opts.auto, readOnly: opts.readOnly, clean: opts.clean, cwd: cwd, store: store, lifecycle: lifecycle, kills: kills, sanitizer: sanitizer, logger: logger, shells: map[string]shell{}, trace: tw, tell: func(text string) error { return printNotice(stderr, text) }}
	sessions.isolateOptions = opts.isolateOptions
	defer sessions.releaseFirst()
	defer func() {
		_, serr := sessions.stopBackground()
		failWith(&code, &err, serr)
	}()
	root, keep := cwd, ""
	if opts.resume != "" || opts.cont {
		old, code, err := findSession(lifecycle, opts, cfg, cwd)
		if err != nil {
			return code, err
		}
		h := old.Loaded.Header
		if err := rootGone(h, sanitizer); err != nil {
			return agentdomain.ExitError, errors.Join(err, old.Journal.Close())
		}
		if err := providerRefused(h, cfg, sanitizer); err != nil {
			return agentdomain.ExitUsage, errors.Join(err, old.Journal.Close())
		}
		sessions.first = &old
		root, keep = h.Root, h.SessionID
		cfg.Model = old.Loaded.Model()
		sessions.modelFlag = opts.model
	} else if opts.model != "" {
		cfg.Model = opts.model
	}
	used := cfg
	used.Model = cmp.Or(opts.model, cfg.Model)
	used, tested, code, err := testedAtStart(ctx, configSources(opts.config), used, closing, in, out)
	if err != nil {
		return code, err
	}
	if tested != nil {
		welcomed = tested
	}
	cfg.Server, cfg.User.Providers = used.Server, used.User.Providers
	fileConfig.Server, fileConfig.User.Providers = used.Server, used.User.Providers
	auto, homeNotice, err := autopilotAt(opts.auto, opts.autoSet, homeRefusesAutopilot(rootHoldsHome(root), cfg.User.AskKinds()))
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	opts.auto, sessions.auto = auto, auto
	if err := ownFoldersRefused(cfg.Paths, root, sanitizer); err != nil {
		return agentdomain.ExitUsage, err
	}
	extensions, err := sessions.loadExtensions(ctx, cfg, root)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if err := checkFirstPrompt(ctx, prompt, cfg, root, opts.clean, extensions.active); err != nil {
		return agentdomain.ExitUsage, err
	}
	if err := extensions.openFolders(cfg, root, opts.isolate); err != nil {
		return agentdomain.ExitUsage, err
	}
	sessions.cfg = cfg
	sessions.extensions = extensions
	sessions.mcp = &uiMCP{sanitizer: sanitizer, off: opts.isolate, tracer: tracerOf(tw), kills: kills, logger: logger}
	defer func() {
		kills.leave(stderr)
		sessions.mcp.close(ctx)
	}()
	keys, err := newKeyStore(ctx, cfg, newKeyAddress(cfg, thenNewSession), &notes)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	secrets := hiddenKeys(ctx, cfg)
	sessions.secrets = secrets
	provider, err := buildProvider(cfg, keys, logger, tracerOf(tw), true)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	sessions.keys = keys
	sessions.provider, sessions.configFile, sessions.configPath = provider, cfg.Paths.File, cfg.Paths.UserConfig()
	sessions.providerTables = make(map[string]map[string]any, len(providerWirings))
	maps.Copy(sessions.providerTables, cfg.User.Providers)
	firstShell, _, err := sessions.shellFor(ctx, root)
	if err != nil {
		return isolateExit(err), err
	}
	sessions.root = root
	if err := applyRetention(ctx, lifecycle, cfg, keep, logger, &notes); err != nil {
		return agentdomain.ExitError, err
	}

	var notices []agentdomain.Notice
	firstRun, ok, err := takeFirstRunNotice(cfg.Paths, opts.isolate)
	if err != nil {
		return agentdomain.ExitError, err
	}
	if ok {
		notices = append(notices, agentdomain.OwnNotices(firstRun)...)
	}
	switch {
	case homeNotice != "":
		notices = append(notices, agentdomain.OwnNotices(homeNotice)...)
	case rootHoldsHome(root):
		notices = append(notices, agentdomain.OwnNotices(homeNoticeWith(cfg.User.AskKinds()))...)
	}
	if opts.clean {
		notices = append(notices, agentdomain.OwnNotices(cleanScreenNotice)...)
	}
	notices, aboutThemes = append(notices, agentdomain.Notices(aboutThemes)...), nil
	notices = append(notices, agentdomain.Notices(extensions.notices)...)
	notices = append(notices, agentdomain.Notices(firstShell.isolateNotices(sanitizer), isolateHints...)...)
	if opts.isolate && len(cfg.EnabledMCPServers()) > 0 {
		notices = append(notices, agentdomain.OwnNotices(mcpOffNotice)...)
	}
	if opts.isolate && len(cfg.User.Items) > 0 {
		notices = append(notices, agentdomain.OwnNotices(screen.ScriptsIsolateNotice)...)
	}
	notices = append(notices, agentdomain.Notices(providerNotices(ctx, cfg, sanitizer))...)
	notices = append(notices, planNotices(ctx, cfg)...)
	notices = append(notices, agentdomain.Notices(slices.Concat(hookNotices(cfg, root, opts.isolate), release.start))...)
	notices = append(notices, printedNotices(notes.String())...)
	attach, err := newAttachments(ctx, cfg, sessions.config)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	watch := newRuleWatch(cfg.Paths, sanitizer, logger)
	allowlist := newUserConfig(cfg, watch)
	sessions.allowlist = allowlist
	rules, changedRules := watch.opens(ctx, ruleView{
		seeAll:  allRulesInUI,
		applies: reloadApplies,
		inUse:   allowlist.named,
		tell:    func(line string) error { return emitNotice(sessions.sink, line, ruleHints...) },
	})
	sessions.rules = rules
	notices = append(notices, agentdomain.Notices(changedRules, ruleHints...)...)
	sessionOnly := &tui.SessionChoices{}
	sessions.setup = newSetupWatch(ctx, fileConfig, theme, setupView{
		fileApplies:    appliedByReload,
		foldersApplies: appliedByReload,
		screen:         true,
		isolated:       opts.isolate,
		clean:          opts.clean,
		fixed:          keysOfFlags(opts.model != "", opts.effort != "", opts.autoSet, opts.readOnlySet),
		kept:           sessionOnly.KeptKeys,
		config:         sessions.config,
		tell: func(line string) error {
			return emitNotice(sessions.sink, line, appliedByReload.One, appliedByReload.Several)
		},
	}, sanitizer, logger)
	allowlist.own.setup, sessions.theme = sessions.setup, &theme
	reload := &reloader{sessions: sessions, allowlist: allowlist, themes: themes, configFile: cfg.Paths.File, flagModel: opts.model, fileModel: fileModel, flagEffort: opts.effort, flagAuto: opts.autoSet, flagRead: opts.readOnlySet, clean: opts.clean}
	sessions.reload = reload

	var ui *tui.UI
	sessions.items = screenservices.NewItems(screenservices.Hooks{
		Clean: sessions.hideKeys,
		Changed: func() {
			if err := ui.ItemsChanged(); err != nil {
				logger.Info(ctx, "an item beside the input answered after the screen closed", "error", err.Error())
			}
		},
		Panic: restoreTerminalOnPanic,
	})
	defer sessions.items.Close()
	sessions.drawers = screenservices.NewDrawers(parts.Conversation(), sessions.hideKeys, restoreTerminalOnPanic)
	defer sessions.drawers.Close()
	ui = tui.New(tui.Config{
		HideKeys:      func(text string) string { return agentdomain.HideKeysInProse(text, secrets()) },
		PlainWrite:    osroot.PlainWrite,
		In:            in,
		Out:           out,
		Sanitizer:     sanitizer,
		Items:         parts.Items(),
		Others:        sessions.items,
		Drawers:       sessions.drawers,
		Conversation:  parts.Conversation(),
		Version:       zestVersion,
		Model:         cfg.Model,
		Root:          root,
		Clean:         opts.clean,
		ConfigFile:    cfg.Paths.UserConfig(),
		ExportFolder:  cfg.Paths.Exports(),
		PromptFolder:  cfg.Paths.Prompts(),
		Welcomed:      welcomed,
		Notices:       notices,
		Prompt:        prompt,
		Kill:          kills.fire,
		OpeningGrace:  openingGrace,
		JobControl:    underJobControl,
		Allowlist:     allowlist,
		AllowlistHint: func() (string, error) { return takePermissionsHint(cfg.Paths) },
		GuideUnused:   func() (bool, error) { return firstTime(cfg.Paths, guideStartedStamp) },
		Theme:         theme,
		Themes:        themes,
		Reload:        reload.reload,
		Uses:          jsonfile.New(cfg.Paths.State),
		SaveModel:     reload.saveModel,
		SessionOnly:   sessionOnly,
		Models:        uiModels(cfg),
		ReadModels:    modelReader(cfg, provider),
		FindModel:     modelFinder(cfg, provider),
		Estimates:     !wiringOf(cfg).anyListed,
		ModelName:     modelDisplayName,
		Settings:      sessions.settings(cfg.Provider),
		EffortLevels:  wiringOf(cfg).efforts,
		Effort:        provider,
		Update: func(ctx context.Context, notify, progress func(string) error) (tui.UpdateOutcome, error) {
			return updateZest(ctx, os.Getenv, notify, progress)
		},
		Attach:        attach,
		Notify:        notifier(cfg.Notify),
		Notifier:      notifier,
		Shells:        uiShellsFor(sessions),
		Leftovers:     leftoverFinder(store, root, logger, opts.isolate),
		StopLeftovers: stopLeftovers,
		Scope:         cfg.SettingsScope,
		Provider:      cfg.Provider,
		Providers:     uiProviders(cfg),
		Permissions:   permissionsView(allowlist, sessions, opts.isolate),
		NoLimits:      allowlist.noLimits,
		Extensions:    extensionMenu{load: func() (configs.Config, error) { return loadConfig(opts.config) }, sources: allowlist.own.sources, down: sessions.unavailableExtensions, inUse: func() []configs.Extension { return allowlist.own.known().Extensions }},
		SymbolWidth:   symbolWidth,
		Verbosity:     cfg.Verbosity,
		Display:       displayOf(cfg),
		PromptHistory: cfg.PromptHistory,
		ProjectFiles: func(ctx context.Context, found func(string)) (bool, error) {
			return read.ProjectFiles(ctx, root, userExcludes(cfg.Paths), trackedFiles, zestFolders(cfg.Paths), found)
		},
		MaxProjectFiles: read.MaxProjectFiles,

		MaxRunCostMicroUSD: cfg.MaxRunCostMicroUSD,
		Plan:               wiringOf(cfg).plan,
	})
	kills.onForce(ui.ForceQuit, ui.Done())
	go func() {
		defer restoreTerminalOnPanic()
		<-ui.Done()
		kills.leave(stderr)
	}()
	sessions.chooser = ui.Chooser()
	sessions.prompter, sessions.asker, sessions.sink = ui.Prompter(), ui.Questioner(), ui.Sink()
	sessions.tell = func(text string) error { return emitNotice(ui.Sink(), text) }
	sessions.core = agentservices.NewSessions(agentservices.SessionDeps{
		Sessions:           lifecycle,
		Workspaces:         sessions,
		Instructions:       keptInstructions{instructionsFor: sessionInstructions(cfg.Paths), sessions: sessions},
		ReviewInstructions: reviewerInstructions(cfg.Paths),
		Sink:               ui.Sink(),
		Outputs:            store,
		OldChats:           store.OldChats(),
		Drafts:             store,
		BuilderOldChats:    builderChats{OldChats: store.BuilderOldChats(), saved: &sessions.savedOutput},
		Tracer:             tel.tracer(tracerOf(tw)),
		Changes:            newReviewChanges(sessions.config),
		Commits:            newCommits(sessions.config),
		Reviews:            store,
		ReviewPrompts:      reviewPrompts,
		FindingsTool:       reportfindings.Tool{},
		Notes:              store,
		Snapshots:          sessionSnapshots(cfg, sessions.config, logLeftFiles(ctx, logger)),
		TypedText:          typedText,
		Filters:            processExtensions(),
		Checks:             processExtensions(),
		Sanitizer:          sanitizer,
	}, agentservices.SessionConfig{
		ZestVersion:   zestVersion,
		HiddenKeys:    secrets,
		WaysOn:        agentdomain.TerminalWays,
		ResumeCommand: opts.resumeCommandOf(cfg),
	})
	hideTelemetryNotices := tel.showIn(ui.Sink())
	defer hideTelemetryNotices()
	withRelease := release.showIn(sessions, ui.Sink(), logger)
	defer withRelease.finish()
	err = withTerminalModes(func() error {
		var runErr error
		code, runErr = ui.Run(ctx, withRelease)
		return runErr
	})
	stopErr := sessions.stopErr
	if err != nil {
		return code, errors.Join(err, stopErr)
	}
	if stopErr != nil && code == agentdomain.ExitSuccess {
		code = agentdomain.ExitError
	}
	if stopped := sessions.stoppedAtQuit; stopped > 0 {
		if err := printNotice(stderr, stoppedShells(stopped)); err != nil {
			return agentdomain.ExitError, errors.Join(stopErr, err)
		}
	}
	last, forkedFrom := ui.LastSession()
	if err := continueLine(out, store, opts.resumeFlags(cfg), last, forkedFrom); err != nil {
		if err := printNotice(stderr, "warning: "+sanitizer.Sanitize(err.Error())); err != nil {
			return agentdomain.ExitError, errors.Join(stopErr, err)
		}
	}
	return code, stopErr
}

func (s *uiSessions) closer(runner *agentservices.Runner, id string) func() error {
	return func() error {
		if err := runner.Close(); err != nil {
			return err
		}
		return forgetUnsavedTrace(s.trace, s.store, s.config().Paths, id)
	}
}

func continueLine(out io.Writer, store *jsonl.Store, flags string, ids ...string) error {
	for _, id := range ids {
		if id == "" {
			continue
		}
		saved, err := store.Exists(id)
		if err != nil {
			return fmt.Errorf("couldn't check whether the journal of session %s was saved, to print how to continue it: %w", id, err)
		}
		if !saved {
			continue
		}
		if _, err := fmt.Fprintf(out, "Continue: %s\n", resumeCommand(flags, id)); err != nil {
			return fmt.Errorf("printing how to continue the session: %w", err)
		}
		return nil
	}
	return nil
}

type openSession struct {
	id      string
	journal sessionports.Journal
	runner  *agentservices.Runner
	loaded  *session.Loaded
}

type uiSessions struct {
	tell           func(string) error
	ctx            context.Context
	cfg            configs.Config
	extensions     startedExtensions
	auto           bool
	readOnly       bool
	clean          bool
	cwd            string
	store          *jsonl.Store
	lifecycle      sessionports.Sessions
	core           *agentservices.Sessions
	kills          *killSwitch
	sanitizer      contracts.Sanitizer
	chooser        sessionports.RecoveryChooser
	allowlist      *userConfig
	prompter       permissionports.Prompter
	asker          agentports.Questioner
	sink           agentports.EventSink
	logger         contracts.Logger
	modelFlag      string
	mcp            *uiMCP
	provider       wiredProvider
	keys           keyports.KeyStore
	configFile     string
	providerTables map[string]map[string]any
	configPath     string
	reload         *reloader
	rules          *sessionRules
	items          *screenservices.Items
	secrets        func() []string
	drawers        *screenservices.Drawers
	setup          *setupWatch

	starting         sync.Mutex
	mu               sync.Mutex
	first            *sessionports.Opened
	reloading        bool
	ownOnly          bool
	theme            *tui.Theme
	reads            sessionReads
	nextReads        sessionReads
	hooksChecked     bool
	hooksTold        []string
	open             openSession
	policy           *services.Policy
	root             string
	shells           map[string]shell
	stoppedAtQuit    int
	stopErr          error
	retired          []shell
	savedOutput      savedOutputFolder
	trace            *trace.Writer
	waiting          waitingProvider
	picked           providerWay
	reloadExtensions bool
	isolateOptions
}

var (
	_ tui.Sessions          = (*uiSessions)(nil)
	_ agentports.Workspaces = (*uiSessions)(nil)
)

func (s *uiSessions) config() configs.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *uiSessions) settingsFor(cfg configs.Config, client conversationports.Provider, root string) (agentservices.SessionSettings, []agentdomain.Notice) {
	s.mu.Lock()
	auto, readOnly := s.auto, s.readOnly
	s.mu.Unlock()
	auto, notices := autopilotIn(root, cfg, auto)
	return sessionSettings(cfg, client, auto, readOnly, s.isolateOptions), notices
}

func autopilotIn(root string, cfg configs.Config, on bool) (bool, []agentdomain.Notice) {
	if on && homeRefusesAutopilot(rootHoldsHome(root), cfg.User.AskKinds()) {
		return false, agentdomain.OwnNotices(homeFolderNotice)
	}
	return on, nil
}

func (s *uiSessions) startAutopilot(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auto = on
}

func (s *uiSessions) startReadOnly(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readOnly = on
}

func (s *uiSessions) releaseFirst() {
	s.mu.Lock()
	first := s.first
	s.first = nil
	s.mu.Unlock()
	if first != nil {
		closeJournal(s.ctx, first.Journal, s.logger)
	}
}

func (s *uiSessions) shellFor(ctx context.Context, root string) (shell, configs.Config, error) {
	s.starting.Lock()
	defer s.starting.Unlock()
	s.mu.Lock()
	sh, ok := s.shells[root]
	cfg := s.cfg
	if !s.reloading {
		sh.watcher = nil
	}
	s.mu.Unlock()
	if ok {
		return sh, cfg, nil
	}
	sh, err := selectShell(ctx, s.isolateOptions, s.config, root, s.kills, s.tell, s.logger)
	if err != nil {
		return shell{}, configs.Config{}, err
	}
	sh = sh.withBackground(s.kills)
	s.mu.Lock()
	s.shells[root] = sh
	s.mu.Unlock()
	return sh, cfg, nil
}

func (s *uiSessions) activeExtensions() []agentdomain.ActiveExtension {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.extensions.active
}

func (s *uiSessions) unavailableExtensions() map[string]string {
	out := map[string]string{}
	for _, e := range s.activeExtensions() {
		if e.Unavailable != "" {
			out[e.Name] = e.Unavailable
		}
	}
	return out
}

func (s *uiSessions) extensionsFor(ctx context.Context, cfg configs.Config, root string) (startedExtensions, error) {
	s.mu.Lock()
	again, current := s.reloadExtensions, s.extensions
	s.mu.Unlock()
	if !again {
		return current, nil
	}
	fresh, err := s.loadExtensions(ctx, cfg, root)
	if err != nil {
		return startedExtensions{}, fmt.Errorf("the extensions in the reloaded config can't start: %w", err)
	}
	if err := fresh.openFolders(cfg, root, s.isolate); err != nil {
		return startedExtensions{}, err
	}
	if err := emitNotices(s.sink, agentdomain.Notices(fresh.notices)); err != nil {
		return startedExtensions{}, err
	}
	s.mu.Lock()
	s.extensions, s.reloadExtensions = fresh, false
	s.mu.Unlock()
	return fresh, nil
}

func (s *uiSessions) warnAboutHooks(cfg configs.Config, root string, isolated bool) error {
	s.mu.Lock()
	warned, told, ownOnly := s.hooksChecked, s.hooksTold, s.ownOnly
	notices := hookNotices(cfg, root, isolated)
	s.hooksChecked, s.hooksTold = true, notices
	s.mu.Unlock()
	if !warned {
		return nil
	}
	if ownOnly {
		notices = slices.DeleteFunc(slices.Clone(notices), func(notice string) bool { return slices.Contains(told, notice) })
	}
	return emitNotices(s.sink, agentdomain.Notices(notices))
}

func (s *uiSessions) For(ctx context.Context, root string) (agentports.Workspace, error) {
	if err := ownFoldersRefused(s.config().Paths, root, s.sanitizer); err != nil {
		return agentports.Workspace{}, err
	}
	sh, cfg, err := s.shellFor(ctx, root)
	if err != nil {
		return agentports.Workspace{}, err
	}
	extensions, err := s.extensionsFor(ctx, cfg, root)
	if err != nil {
		return agentports.Workspace{}, err
	}
	registry, err := newTools(ctx, cfg, root, sh, s.sanitizer, &s.savedOutput, extensions)
	if err != nil {
		return agentports.Workspace{}, err
	}
	if err := s.warnAboutHooks(cfg, root, sh.isolated); err != nil {
		return agentports.Workspace{}, err
	}
	ws := withCommands(newWorkspace(s.isolateOptions, sh, registry), cfg, root, sh, s.sanitizer)
	ws.OwnShell = bash.NewOwnShell(bashConfig(cfg, root, sh, s.sanitizer))
	ws.Extensions = extensions.active
	skills, agents, found := s.foldersFor(ctx, root, cfg)
	if !s.clean {
		if ws.Skills, ws.SkillCommands, err = addSkills(registry, skills, ws.Extensions, cfg.Paths, hiddenKeys(ctx, cfg), s.sanitizer, found); err != nil {
			return agentports.Workspace{}, err
		}
	}
	if err := s.mcp.register(ctx, cfg, registry, s.sink); err != nil {
		return agentports.Workspace{}, err
	}
	if ws, err = withExplore(ctx, ws, cfg, root, s.sanitizer); err != nil {
		return agentports.Workspace{}, err
	}
	if ws, err = withReview(ctx, ws, cfg, root, sh, s.sanitizer, &s.savedOutput); err != nil {
		return agentports.Workspace{}, err
	}
	if !s.clean {
		if ws, err = withAgents(ws, agents, hiddenKeys(ctx, cfg), found); err != nil {
			return agentports.Workspace{}, err
		}
	}
	if ws, err = withShells(ws, cfg, sh, s.sanitizer); err != nil {
		return agentports.Workspace{}, err
	}
	if err := ws.Tools.Register(askuser.Tool{}); err != nil {
		return agentports.Workspace{}, err
	}
	return withNotes(ctx, ws, cfg, root, sh, s.store, &s.savedOutput, s.sanitizer)
}

func (s *uiSessions) Open(ctx context.Context) (tui.Session, error) {
	s.mu.Lock()
	first := s.first
	s.first = nil
	s.mu.Unlock()
	if first != nil {
		sess, err := s.resume(ctx, *first, false)
		if err != nil {
			return sess, err
		}
		return s.switchModel(ctx, sess, s.modelFlag)
	}
	return s.create(ctx, s.config().Model)
}

func (s *uiSessions) newOnWaitingProvider(ctx context.Context, model string, keepEffort bool, fresh configs.Config) (tui.Session, error) {
	change, err := s.pendingProvider(ctx, fresh, keepEffort)
	if err != nil {
		return tui.Session{}, err
	}
	if change == nil {
		return s.create(ctx, model)
	}
	restore := s.adoptProvider(change)
	if !change.view.SameService {
		model = change.cfg.Model
	}
	sess, err := s.create(ctx, model)
	if err != nil {
		restore()
		return tui.Session{}, err
	}
	sess.Provider = change.view
	sess.Notices = append(change.notices, sess.Notices...)
	return sess, nil
}

func (s *uiSessions) create(ctx context.Context, model string) (tui.Session, error) {
	cfg := s.config()
	cfg.Model = model
	settings, notices := s.settingsFor(cfg, s.currentProvider(), s.cwd)
	sh, _, err := s.shellFor(ctx, s.cwd)
	if err != nil {
		return tui.Session{}, err
	}
	if err := sh.checkLeftovers(ctx, nil); err != nil {
		return tui.Session{}, err
	}
	started, err := s.core.Create(ctx, s.cwd, settings)
	if err != nil {
		s.mcp.discard(ctx)
		return tui.Session{}, err
	}
	s.logger.Info(s.ctx, "session started", "session", started.Header.SessionID, "provider", cfg.Provider, "model", cfg.Model)
	sess, err := s.session(started, settings, false, false, notices)
	if err != nil {
		s.mcp.discard(ctx)
		return tui.Session{}, withJournalClosed(started.Journal, err)
	}
	return sess, nil
}

func (s *uiSessions) switchModel(ctx context.Context, sess tui.Session, flag string) (tui.Session, error) {
	note, switching := modelFlagSwitch(sess.Info, flag)
	if !switching {
		return sess, nil
	}
	if err := sess.Model.SetModel(ctx, flag); err != nil {
		if cerr := sess.Close(); cerr != nil {
			s.logger.Error(s.ctx, "closing the session journal failed", "error", cerr.Error())
		}
		return tui.Session{}, err
	}
	s.logger.Info(s.ctx, "session model switched by `--model`", "session", sess.Info.ID, "model", flag)
	sess.Info.Model = flag
	sess.Notices = append(sess.Notices, agentdomain.Notice{Text: note, Own: []string{modelFlagSwitches}})
	return sess, nil
}

func (s *uiSessions) Resume(ctx context.Context, id string) (tui.Session, error) {
	if !session.ValidSessionID(id) {
		return tui.Session{}, fmt.Errorf("%s is %w", quoted(s.sanitizer, id), session.ErrInvalidID)
	}
	opened, err := s.lifecycle.Find(session.FindRequest{ID: id, Runner: runnerChoice(s.isolateOptions, s.config())})
	if err != nil {
		return tui.Session{}, withRunnerHint(err, s.config())
	}
	cfg := s.config()
	if cfg.Model = opened.Loaded.Model(); opened.Loaded.Header.Provider == cfg.Provider && formatNotSet(cfg) != nil {
		return tui.Session{}, withJournalClosed(opened.Journal, &tui.UntestedModelError{Model: cfg.Model})
	}
	return s.resume(ctx, opened, false)
}

func (s *uiSessions) Fork(ctx context.Context, from string, at int64, notice string) (tui.Session, error) {
	loaded, err := s.store.Read(from)
	if err != nil {
		return tui.Session{}, err
	}
	now := time.Now()
	id := agentservices.NewSessionID(now)
	h := loaded.Header
	h.SessionID, h.Created, h.ForkedFrom, h.ForkedAtSeq = id, now, from, at
	entries := session.ForkEntries(loaded.Entries, at, notice, now.UTC())
	opened, err := s.lifecycle.Fork(h, entries)
	if err != nil {
		return tui.Session{}, fmt.Errorf("starting the forked session: %w", err)
	}
	doubts, err := s.forkNotes(loaded.Entries, from, id, at)
	if err != nil {
		return tui.Session{}, withJournalClosed(opened.Journal, err)
	}
	s.logger.Info(s.ctx, "session forked", "session", id, "from", from, "at_seq", at)
	forked, err := s.resume(ctx, opened, true)
	forked.CopiedSeqs = session.CopiedSeqs(entries)
	forked.Notices = append(forked.Notices, agentdomain.OwnNotices(doubts...)...)
	return forked, err
}

func (s *uiSessions) forkNotes(entries []session.Entry, from, to string, at int64) ([]string, error) {
	kept := []struct {
		store       agentports.SessionNotes
		agent, name string
		shownBy     string
	}{
		{store: s.store, name: "the session notes", shownBy: "; `/notes` shows them"},
		{store: s.store.BuilderNotes(), agent: session.AgentBuilder, name: "the builder's notes"},
	}
	var doubts []string
	for _, k := range kept {
		file, err := k.store.Notes(from)
		if err != nil {
			return nil, fmt.Errorf("reading %s for the forked session: %w", k.name, err)
		}
		found, err := session.NotesAt(entries, at, k.agent, file, notes.Text)
		if err != nil {
			return nil, fmt.Errorf("finding %s as they were at the prompt: %w", k.name, err)
		}
		if found.Text != "" {
			if err := k.store.SetNotes(to, found.Text); err != nil {
				return nil, fmt.Errorf("saving %s of the forked session: %w", k.name, err)
			}
		}
		if doubt := notesDoubt(found, k.name, k.shownBy); doubt != "" {
			doubts = append(doubts, doubt)
		}
	}
	return doubts, nil
}

func notesDoubt(found session.ForkedNotes, name, shownBy string) string {
	why := ""
	switch found.Doubt {
	case session.NotesCertain:
		return ""
	case session.NotesCutOff:
		why = "Zest stopped while the model was saving them"
	case session.NotesChangedOutside:
		why = "their file isn't as the model last saved it"
	}
	start := "the fork starts without them"
	if found.Text != "" {
		start = "the fork starts with the last ones the model is known to have saved before that prompt" + shownBy
	}
	return fmt.Sprintf("can't tell what %s were at that prompt: %s, so %s", name, why, start)
}

func (s *uiSessions) List() ([]session.Summary, error) {
	return s.store.List()
}

func (s *uiSessions) Prompts(root string, limit int) ([]session.PastPrompt, error) {
	prompts, skipped, err := s.store.Prompts(root, limit)
	for _, e := range skipped {
		s.logger.Warn(s.ctx, "prompt history left out a session it couldn't read", "error", e.Error())
	}
	return prompts, err
}

func (s *uiSessions) Transcript(id string) (session.Loaded, error) {
	return s.store.Transcript(id)
}

func (s *uiSessions) resume(ctx context.Context, opened sessionports.Opened, fork bool) (tui.Session, error) {
	resumed, err := s.recover(ctx, opened, fork)
	if err != nil {
		s.mcp.discard(ctx)
		return tui.Session{}, withJournalClosed(opened.Journal, err)
	}
	return resumed, nil
}

func (s *uiSessions) recover(ctx context.Context, opened sessionports.Opened, fork bool) (tui.Session, error) {
	h := opened.Loaded.Header
	id := s.sanitizer.Reveal(h.SessionID)
	if err := errors.Join(rootGone(h, s.sanitizer), otherProvider(h, s.config(), s.sanitizer)); err != nil {
		return tui.Session{}, err
	}
	var notices []string
	if h.Root != s.cwd {
		notices = append(notices, fmt.Sprintf("session %s belongs to %s, so its commands run there, not in %s",
			id, s.sanitizer.Reveal(h.Root), s.sanitizer.Reveal(s.cwd)))
	}
	notices = append(notices, resumeNotes(opened, s.sanitizer)...)
	own, _, err := s.shellFor(ctx, h.Root)
	if err != nil {
		return tui.Session{}, err
	}
	if err := own.checkLeftovers(ctx, opened.Loaded.Entries); err != nil {
		return tui.Session{}, err
	}
	settings, homeNotices := s.settingsFor(s.config(), s.currentProvider(), h.Root)
	started, err := s.core.Resume(ctx, opened, s.chooser)
	if err != nil {
		return tui.Session{}, err
	}
	s.mu.Lock()
	sh := s.shells[h.Root]
	s.mu.Unlock()
	sh.reserveShellIDs(opened.Loaded.Entries)
	if b := started.Recovery.Blocked; b != nil {
		return tui.Session{}, fmt.Errorf("recovering session %s: %sthe command \"%s\" may still be running in process group %d",
			id, whose(b.ParentCallID, b.Agent), s.sanitizer.Reveal(session.FirstLine(b.Action.Command, shownActionRunes)), b.Launch.PGID)
	}
	notices = append(notices, recoveredNotes(opened, started.Recovery, s.sanitizer)...)
	s.logger.Info(s.ctx, "session resumed", "session", h.SessionID, "model", started.Info.Model)
	resumed, err := s.session(started, settings, true, !fork, append(agentdomain.Notices(notices), homeNotices...))
	resumed.Interrupted = opened.Loaded.LastRunInterrupted()
	if err == nil {
		s.mu.Lock()
		s.open.loaded = &opened.Loaded
		s.mu.Unlock()
	}
	return resumed, err
}

func (s *uiSessions) session(started agentservices.Session, settings agentservices.SessionSettings, resumed, recordResume bool, notices []agentdomain.Notice) (tui.Session, error) {
	folders, err := sessionFoldersOf(s.store, started.Header.SessionID)
	if err != nil {
		return tui.Session{}, err
	}
	holdsHome := rootHoldsHome(started.Header.Root)
	policy, err := newPolicy(s.prompter, s.allowlist, s.config, holdsHome)
	if err != nil {
		return tui.Session{}, err
	}
	settings.ExploreApprover = exploreApprover(started.Header.Root, s.config().Paths)
	settings.Asker, settings.Turns, settings.BuildsAside = s.asker, policy.Turns(), true
	runner, err := s.core.Runner(s.ctx, started, settings, denyFirst(s.allowlist, isolateApprover(s.isolateOptions, policy)))
	if err != nil {
		return tui.Session{}, err
	}
	live, err := runner.Live()
	if err != nil {
		return tui.Session{}, errors.Join(err, runner.Close())
	}
	policy.UseAutopilot(runner)
	policy.UseRecorder(runner)
	if recordResume {
		if err := policy.Record(s.ctx, permission.TriggerResume); err != nil {
			return tui.Session{}, errors.Join(err, runner.Close())
		}
	}
	stopped, err := s.stopBackground()
	if err != nil {
		return tui.Session{}, errors.Join(err, runner.Close())
	}
	s.keepWatcher(started.Header.Root, started.Watch())
	if stopped > 0 {
		notices = append(agentdomain.OwnNotices(stoppedShells(stopped)), notices...)
	}
	if err := startTrace(s.trace, started.Header.SessionID, started.Info.Model, started.Header.Provider, started.Header.Root); err != nil {
		return tui.Session{}, errors.Join(err, runner.Close())
	}
	s.releaseRetired()
	s.savedOutput.use(folders)
	runner.SnapshotOpening(s.ctx)
	s.mu.Lock()
	active := s.extensions.active
	s.policy = policy
	s.open = openSession{id: started.Header.SessionID, journal: started.Journal, runner: runner}
	if started.Header.Root != s.root {
		s.root = started.Header.Root
		notices = append(notices, agentdomain.Notices(s.shells[s.root].outsideRepoNotices(s.sanitizer), isolateHints...)...)
	}
	s.mu.Unlock()
	s.setup.opens(started, live, s.keepsFolders(started.Header.Root))
	s.usesReads()
	servers := s.mcp.use(s.ctx)
	if err := processExtensions().Keep(s.ctx, active); err != nil {
		s.logger.Error(s.ctx, "releasing the extensions of the previous session failed", "error", err.Error())
	}
	shown := s.shown(started, settings, runner, policy, resumed, recordResume, notices)
	shown.Servers = servers
	s.useItems(started.Header.Root)
	return shown, nil
}

func (s *uiSessions) shown(started agentservices.Session, settings agentservices.SessionSettings, runner *agentservices.Runner, policy *services.Policy, resumed, saved bool, notices []agentdomain.Notice) tui.Session {
	checks := runChecks{
		deleted: &deletedWatch{store: s.store, sink: s.sink, logger: s.logger, session: started.Header.SessionID, seen: saved},
		rules:   s.rules,
		setup:   s.setup,
	}
	reviewer := loggedReviewer{reviewer: runner, logger: s.logger, session: started.Header.SessionID, checks: checks}
	logged := loggedRunner{runner: runner, logger: s.logger, session: started.Header.SessionID, checks: checks}
	return tui.Session{
		Info:               started.Info,
		ExploreModel:       settings.ExploreModel,
		BuilderModel:       settings.BuilderModel,
		Skills:             started.Skills,
		SkillCommands:      started.SkillCommands,
		Agents:             started.Agents,
		Hooks:              started.Hooks,
		Runner:             logged,
		Reviewer:           reviewer,
		AgentRunner:        reviewer,
		OwnCommands:        runner,
		Autopilot:          policy,
		HomeRefusesAuto:    homeRefusesAutopilot(rootHoldsHome(started.Header.Root), s.config().User.AskKinds()),
		ReadOnly:           runner,
		Builder:            runner,
		BuilderAside:       loggedAside{runner: runner, run: logged},
		Questions:          policy.Turns(),
		Limits:             runner,
		Model:              runner,
		Context:            runner,
		Undoer:             runner,
		Notes:              func() (string, error) { return s.store.Notes(started.Header.SessionID) },
		Drafts:             func() ([]session.Draft, error) { return s.store.Drafts(started.Header.SessionID) },
		KeepDrafts:         func(drafts []session.Draft) (bool, error) { return s.core.KeepDrafts(started.Header.SessionID, drafts) },
		Watch:              started.Watch(),
		Resumed:            resumed,
		ContextTokens:      started.State.Context,
		History:            started.State.History,
		Typed:              started.State.Typed,
		PromptSeqs:         started.State.PromptSeqs,
		FromZest:           started.State.FromZest,
		WebCalls:           started.State.Web,
		Builds:             started.State.Builds,
		PendingBuild:       started.State.PendingBuild,
		OwnRuns:            started.State.OwnCommands,
		OwnRunsWaiting:     len(started.State.PendingCommands),
		Web:                webSwitch(runner, settings.Client),
		Explore:            runner,
		BuilderModelSwitch: runner,
		Usage:              started.State.Usage,
		Notices:            notices,
		Close:              s.closer(runner, started.Header.SessionID),
	}
}

func webSwitch(runner *agentservices.Runner, client conversationports.Provider) agentports.WebSwitch {
	if len(client.WebTools()) == 0 {
		return nil
	}
	return runner
}

func (s *uiSessions) stopBackground() (int, error) {
	s.mu.Lock()
	shells := slices.AppendSeq(slices.Clone(s.retired), maps.Values(s.shells))
	s.mu.Unlock()
	return stopAllBackground(shells)
}

func (s *uiSessions) releaseRetired() {
	s.mu.Lock()
	retired := s.retired
	s.retired = nil
	s.mu.Unlock()
	for _, sh := range retired {
		sh.release()
	}
}

func (s *uiSessions) retireShells() {
	s.retired = slices.AppendSeq(s.retired, maps.Values(s.shells))
	s.shells = map[string]shell{}
}

const stoppedByUser = "stopped with `/shells stop`"

type uiShells struct {
	s *uiSessions
}

var _ tui.BackgroundShells = uiShells{}

func (u uiShells) managers() []backgroundManager {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	var out []backgroundManager
	for _, sh := range slices.AppendSeq(slices.Clone(u.s.retired), maps.Values(u.s.shells)) {
		if sh.background != nil && !slices.Contains(out, sh.background) {
			out = append(out, sh.background)
		}
	}
	return out
}

func (u uiShells) List() []tui.BackgroundShell {
	var out []tui.BackgroundShell
	for _, b := range u.managers() {
		for _, s := range b.List() {
			out = append(out, tui.BackgroundShell{ID: s.ID, Command: s.Command, Started: s.Started, Running: s.Running, End: s.End})
		}
	}
	return out
}

func (u uiShells) Stop(id string) (tui.StoppedShell, error) {
	for _, b := range u.managers() {
		if !b.Has(id) {
			continue
		}
		running := slices.ContainsFunc(b.List(), func(s execution.BackgroundShell) bool { return s.ID == id && s.Running })
		out, err := b.StopWith(id, stoppedByUser)
		if err != nil {
			return tui.StoppedShell{}, err
		}
		return tui.StoppedShell{AlreadyEnded: !running || out.Shell.End != stoppedByUser, End: out.Shell.End}, nil
	}
	return tui.StoppedShell{}, conversation.OwnErrorf("no background shell %s; `/shells` lists them", id)
}

func (u uiShells) StopAll() {
	u.s.stoppedAtQuit, u.s.stopErr = u.s.stopBackground()
}

func uiShellsFor(s *uiSessions) tui.BackgroundShells {
	return uiShells{s: s}
}

func terminalProblem(getenv func(string) string) string {
	switch kind := getenv("TERM"); kind {
	case "":
		return "a terminal that can move the cursor, and TERM isn't set"
	case "dumb":
		return "a terminal that can move the cursor, and TERM is dumb"
	}
	locale := firstSet(getenv, "LC_ALL", "LC_CTYPE", "LANG")
	_, codeset, found := strings.Cut(locale, ".")
	codeset, _, _ = strings.Cut(codeset, "@")
	if found && strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(codeset)) != "utf8" {
		return fmt.Sprintf("a UTF-8 terminal, and the locale %s isn't UTF-8: set LC_ALL or LANG to a UTF-8 locale such as en_US.UTF-8", locale)
	}
	return ""
}

func firstSet(getenv func(string) string, names ...string) string {
	for _, name := range names {
		if value := getenv(name); value != "" {
			return value
		}
	}
	return ""
}

const symbolWidthVariable = "ZEST_SYMBOL_WIDTH"

func symbolWidthSetting(getenv func(string) string) (int, error) {
	switch value := getenv(symbolWidthVariable); value {
	case "":
		return tui.SymbolWidthProbe, nil
	case "1":
		return tui.SymbolWidthOne, nil
	case "2":
		return tui.SymbolWidthTwo, nil
	default:
		return 0, usageError{fmt.Sprintf("%s must be 1 or 2, got %q", symbolWidthVariable, value)}
	}
}
