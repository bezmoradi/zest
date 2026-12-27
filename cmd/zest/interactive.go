package main

import (
	"bytes"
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
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/loggers/trace"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	"github.com/bezmoradi/zest/internal/adapters/tools/reportfindings"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	needsTerminal = `the interactive session needs a terminal; use zest --print "<prompt>" to run once`
)

func runInteractive(ctx context.Context, opts options, prompt string, release releaseNotices, stdin io.Reader, stdout, stderr io.Writer, kills *killSwitch) (code int, err error) {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return agentdomain.ExitUsage, usageError{needsTerminal}
	}
	if problem := terminalProblem(os.Getenv); problem != "" {
		return agentdomain.ExitUsage, usageError{"the interactive session needs " + problem + `; use zest --print "<prompt>" to run once`}
	}
	if opts.resume != "" && opts.cont {
		return agentdomain.ExitUsage, usageError{"--resume and --continue can't be used together"}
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
	cfg, welcomed, code, err := offerSetup(ctx, opts.config, cfg, cfg.Model == "" && opts.model == "" && opts.resume == "" && !opts.cont, in, out)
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
	themes := newThemeFiles(cfg.Paths)
	theme, err := themeAtStart(cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	fileModel := cfg.Model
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
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, logger)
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
	sessions := &uiSessions{ctx: ctx, auto: opts.auto, readOnly: opts.readOnly, clean: opts.clean, cwd: cwd, store: store, lifecycle: lifecycle, kills: kills, sanitizer: sanitizer, logger: logger, shells: map[string]shell{}, trace: tw, tell: func(text string) error { return printNotice(stderr, text) }}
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
		if err := providerRefused(h, cfg.Provider, sanitizer); err != nil {
			return agentdomain.ExitUsage, errors.Join(err, old.Journal.Close())
		}
		sessions.first = &old
		root, keep = h.Root, h.SessionID
		cfg.Model = old.Loaded.Model()
		sessions.modelFlag = opts.model
	} else if opts.model != "" {
		cfg.Model = opts.model
	}
	auto, homeNotice, err := autopilotAt(opts.auto, opts.autoSet, rootHoldsHome(root))
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	opts.auto, sessions.auto = auto, auto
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
	sessions.cfg = cfg
	sessions.extensions = extensions
	sessions.mcp = &uiMCP{cfg: cfg, sanitizer: sanitizer, off: opts.isolate, tracer: tracerOf(tw), kills: kills, logger: logger}
	defer func() {
		kills.leave(stderr)
		sessions.mcp.close(ctx)
	}()
	keys, err := newKeyStore(ctx, cfg, &notes)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	secrets := hiddenKeys(ctx, cfg)
	provider, err := buildProvider(cfg, keys, logger, tracerOf(tw), true)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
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

	var notices []string
	firstRun, ok, err := takeFirstRunNotice(cfg.Paths, opts.isolate)
	if err != nil {
		return agentdomain.ExitError, err
	}
	if ok {
		notices = append(notices, firstRun)
	}
	if opts.auto {
		sessions.autopilotNotice = autopilotNotice(opts.autoSet)
	}
	switch {
	case homeNotice != "":
		notices = append(notices, homeNotice)
	case rootHoldsHome(root):
		notices = append(notices, homeFolderNotice)
	}
	if opts.clean {
		notices = append(notices, cleanNotice)
	}
	notices = append(notices, extensions.notices...)
	notices = append(notices, firstShell.isolateNotices(sanitizer)...)
	if opts.isolate && len(cfg.MCPServers) > 0 {
		notices = append(notices, mcpOffNotice)
	}
	notices = append(notices, providerNotices(cfg, sanitizer)...)
	for _, text := range installedNotices(ctx, cfg) {
		notices = append(notices, sanitizer.Sanitize(text))
	}
	for _, text := range hookNotices(cfg, root, opts.isolate) {
		notices = append(notices, sanitizer.Sanitize(text))
	}
	notices = append(notices, release.start...)
	for line := range strings.SplitSeq(strings.TrimSpace(notes.String()), "\n") {
		if line = strings.TrimPrefix(line, "zest: "); line != "" {
			notices = append(notices, sanitizer.Sanitize(line))
		}
	}
	attach, err := newAttachments(ctx, cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	allowlist := newUserConfig(cfg)
	reload := &reloader{sessions: sessions, allowlist: allowlist, themes: themes, configFile: cfg.Paths.File, flagModel: opts.model, fileModel: fileModel, flagEffort: opts.effort, clean: opts.clean}
	sessions.reload = reload

	ui := tui.New(tui.Config{
		HideKeys:      func(text string) string { return agentdomain.HideKeysInProse(text, secrets()) },
		PlainWrite:    osroot.PlainWrite,
		In:            in,
		Out:           out,
		Sanitizer:     sanitizer,
		Version:       zestVersion,
		Model:         cfg.Model,
		Root:          root,
		RootHoldsHome: rootHoldsHome(root),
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
		OfferDefaults: func() (string, error) { return takeAllowlistOffer(cfg.Paths, allowlist.Current()) },
		Theme:         theme,
		Themes:        themes,
		Reload:        reload.reload,
		Uses:          jsonfile.New(cfg.Paths.State),
		SaveModel:     reload.saveModel,
		Models:        uiModels(cfg),
		FindModel:     findModel(wiringOf(cfg), provider),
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
		Providers:     uiProviders(),
		Permissions:   permissionsView(allowlist, sessions, opts.isolate),
		Extensions:    extensionMenu{load: func() (configs.Config, error) { return loadConfig(opts.config) }, sources: func() configs.Sources { return configSources(opts.config) }, edited: reload.extensionsEdited, down: sessions.unavailableExtensions},
		SymbolWidth:   symbolWidth,
		Verbosity:     cfg.Verbosity,
		Web:           cfg.Web,
		Display:       displayOf(cfg),
		PromptHistory: cfg.PromptHistory,
		ProjectFiles: func(ctx context.Context, found func(string)) (bool, error) {
			return read.ProjectFiles(ctx, root, zestFolders(cfg.Paths), found)
		},
		MaxProjectFiles: read.MaxProjectFiles,

		MaxRunCostMicroUSD: cfg.MaxRunCostMicroUSD,
		CostUnseen:         wiringOf(cfg).countless,
		Plan:               wiringOf(cfg).plan,
	})
	kills.onForce(ui.ForceQuit, ui.Done())
	go func() {
		defer restoreTerminalOnPanic()
		<-ui.Done()
		kills.leave(stderr)
	}()
	sessions.chooser = ui.Chooser()
	sessions.allowlist, sessions.prompter, sessions.asker, sessions.sink = allowlist, ui.Prompter(), ui.Questioner(), ui.Sink()
	sessions.tell = func(text string) error { return emitNotices(ui.Sink(), []string{text}) }
	sessions.core = agentservices.NewSessions(agentservices.SessionDeps{
		Sessions:           lifecycle,
		Workspaces:         sessions,
		Instructions:       sessionInstructions(cfg.Paths),
		ReviewInstructions: reviewerInstructions(cfg.Paths),
		Sink:               ui.Sink(),
		Outputs:            store,
		Tracer:             tel.tracer(tracerOf(tw)),
		Changes:            newReviewChanges(cfg),
		Commits:            newCommits(cfg),
		Reviews:            store,
		ReviewPrompts:      reviewPrompts,
		FindingsTool:       reportfindings.Tool{},
		Notes:              store,
		Snapshots:          newSnapshots(cfg, logLeftFiles(ctx, logger)),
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
	configFile     string
	providerTables map[string]map[string]any
	configPath     string
	reload         *reloader

	starting         sync.Mutex
	mu               sync.Mutex
	first            *sessionports.Opened
	hooksChecked     bool
	policy           *services.Policy
	root             string
	shells           map[string]shell
	stoppedAtQuit    int
	autopilotNotice  string
	stopErr          error
	retired          []shell
	savedOutput      savedOutputFolder
	trace            *trace.Writer
	nextProvider     string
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

func (s *uiSessions) settingsFor(cfg configs.Config, client conversationports.Provider, root string) (agentservices.SessionSettings, []string) {
	s.mu.Lock()
	auto, readOnly := s.auto, s.readOnly
	s.mu.Unlock()
	var notices []string
	if auto && rootHoldsHome(root) {
		auto, notices = false, []string{homeFolderNotice}
	}
	return sessionSettings(cfg, client, auto, readOnly, s.isolateOptions), notices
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
	s.mu.Unlock()
	if ok {
		return sh, cfg, nil
	}
	sh, err := selectShell(ctx, s.isolateOptions, cfg, root, s.kills, s.tell, s.logger)
	if err != nil {
		return shell{}, configs.Config{}, err
	}
	sh = sh.withBackground(s.kills)
	s.mu.Lock()
	s.shells[root] = sh
	s.mu.Unlock()
	return sh, cfg, nil
}

func (s *uiSessions) unavailableExtensions() map[string]string {
	s.mu.Lock()
	active := s.extensions.active
	s.mu.Unlock()
	out := map[string]string{}
	for _, e := range active {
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
	fresh, err := loadExtensions(ctx, processExtensions(), cfg, root, s.isolate)
	if err != nil {
		return startedExtensions{}, fmt.Errorf("the extensions in the reloaded config can't start: %w", err)
	}
	if err := fresh.openFolders(cfg, root, s.isolate); err != nil {
		return startedExtensions{}, err
	}
	if err := processExtensions().Keep(ctx, fresh.active); err != nil {
		return startedExtensions{}, err
	}
	if err := emitNotices(s.sink, fresh.notices); err != nil {
		return startedExtensions{}, err
	}
	s.mu.Lock()
	s.extensions, s.reloadExtensions = fresh, false
	s.mu.Unlock()
	return fresh, nil
}

func (s *uiSessions) warnAboutHooks(cfg configs.Config, root string, isolated bool) error {
	s.mu.Lock()
	warned := s.hooksChecked
	s.hooksChecked = true
	s.mu.Unlock()
	if !warned {
		return nil
	}
	return emitNotices(s.sink, hookNotices(cfg, root, isolated))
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
	ws.Extensions = extensions.active
	if !s.clean {
		if ws.Skills, ws.SkillCommands, err = addSkills(ctx, registry, root, cfg.Paths, hiddenKeys(ctx, cfg), s.sanitizer, s.sink); err != nil {
			return agentports.Workspace{}, err
		}
	}
	if err := s.mcp.register(ctx, commandEnv(cfg), registry, s.sink); err != nil {
		return agentports.Workspace{}, err
	}
	if ws, err = withExplore(ctx, ws, cfg, root, s.sanitizer); err != nil {
		return agentports.Workspace{}, err
	}
	if ws, err = withReview(ctx, ws, cfg, root, sh, s.sanitizer, &s.savedOutput); err != nil {
		return agentports.Workspace{}, err
	}
	if !s.clean {
		if ws, err = withAgents(ctx, ws, root, cfg.Paths, hiddenKeys(ctx, cfg), s.sink); err != nil {
			return agentports.Workspace{}, err
		}
	}
	if ws, err = withShells(ws, cfg, sh, s.sanitizer); err != nil {
		return agentports.Workspace{}, err
	}
	return withNotes(ws, s.store, &s.savedOutput, s.sanitizer)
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
	return s.New(ctx, s.config().Model)
}

func (s *uiSessions) New(ctx context.Context, model string) (tui.Session, error) {
	change, err := s.pendingProvider(ctx)
	if err != nil {
		return tui.Session{}, err
	}
	if change == nil {
		return s.create(ctx, model)
	}
	restore := s.adoptProvider(change)
	sess, err := s.create(ctx, change.cfg.Model)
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
	if err := s.sayAutopilot(settings, settings.ReadOnly); err != nil {
		return tui.Session{}, err
	}
	started, err := s.core.Create(ctx, s.cwd, settings)
	if err != nil {
		return tui.Session{}, err
	}
	s.logger.Info(s.ctx, "session started", "session", started.Header.SessionID, "provider", cfg.Provider, "model", cfg.Model)
	sess, err := s.session(started, settings, false, false, notices)
	if err != nil {
		return tui.Session{}, withJournalClosed(started.Journal, err)
	}
	return sess, nil
}

func (s *uiSessions) sayAutopilot(settings agentservices.SessionSettings, readOnly bool) error {
	notice := s.autopilotNotice
	s.autopilotNotice = ""
	if notice == "" || !settings.Autopilot || readOnly {
		return nil
	}
	return emitNotice(s.sink, notice)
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
	s.logger.Info(s.ctx, "session model switched by --model", "session", sess.Info.ID, "model", flag)
	sess.Info.Model = flag
	sess.Notices = append(sess.Notices, note)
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
	if err := s.store.BuilderNotes().Copy(from, id); err != nil {
		return tui.Session{}, withJournalClosed(opened.Journal, fmt.Errorf("copying the builder's notes into the forked session: %w", err))
	}
	s.logger.Info(s.ctx, "session forked", "session", id, "from", from, "at_seq", at)
	forked, err := s.resume(ctx, opened, true)
	forked.CopiedSeqs = session.CopiedSeqs(entries)
	return forked, err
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
		return tui.Session{}, withJournalClosed(opened.Journal, err)
	}
	return resumed, nil
}

func (s *uiSessions) recover(ctx context.Context, opened sessionports.Opened, fork bool) (tui.Session, error) {
	h := opened.Loaded.Header
	id := s.sanitizer.Reveal(h.SessionID)
	if err := errors.Join(rootGone(h, s.sanitizer), providerRefused(h, s.config().Provider, s.sanitizer)); err != nil {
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
	if err := s.sayAutopilot(settings, settings.ReadOnly || opened.Loaded.ReadOnly()); err != nil {
		return tui.Session{}, err
	}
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
	resumed, err := s.session(started, settings, true, !fork, append(notices, homeNotices...))
	resumed.Interrupted = opened.Loaded.LastRunInterrupted()
	return resumed, err
}

func (s *uiSessions) session(started agentservices.Session, settings agentservices.SessionSettings, resumed, recordResume bool, notices []string) (tui.Session, error) {
	folder, err := s.store.OutputFolder(started.Header.SessionID)
	if err != nil {
		return tui.Session{}, err
	}
	s.savedOutput.set(folder, started.Header.SessionID)
	stopped, err := s.stopBackground()
	if err != nil {
		return tui.Session{}, err
	}
	if stopped > 0 {
		notices = append([]string{stoppedShells(stopped)}, notices...)
	}
	if err := startTrace(s.trace, started.Header.SessionID, started.Info.Model, started.Header.Provider, started.Header.Root); err != nil {
		return tui.Session{}, err
	}
	policy := newPolicy(s.prompter, s.allowlist, s.config(), rootHoldsHome(started.Header.Root))
	settings.ExploreApprover = exploreApprover(started.Header.Root)
	settings.Asker = s.asker
	runner, err := s.core.Runner(s.ctx, started, settings, denyFirst(s.allowlist, isolateApprover(s.isolateOptions, policy)))
	if err != nil {
		return tui.Session{}, err
	}
	policy.UseAutopilot(runner)
	policy.UseRecorder(runner)
	if recordResume {
		if err := policy.Record(s.ctx, permission.TriggerResume); err != nil {
			return tui.Session{}, errors.Join(err, runner.Close())
		}
	}
	s.mu.Lock()
	s.policy = policy
	if started.Header.Root != s.root {
		s.root = started.Header.Root
		notices = append(notices, s.shells[s.root].outsideRepoNotices(s.sanitizer)...)
	}
	s.mu.Unlock()
	s.mcp.closeReplaced(s.ctx)
	deleted := &deletedWatch{store: s.store, sink: s.sink, logger: s.logger, session: started.Header.SessionID, seen: recordResume}
	reviewer := loggedReviewer{reviewer: runner, logger: s.logger, session: started.Header.SessionID, deleted: deleted}
	return tui.Session{
		Info:          started.Info,
		ExploreModel:  settings.ExploreModel,
		Skills:        started.Skills,
		SkillCommands: started.SkillCommands,
		Agents:        started.Agents,
		Hooks:         started.Hooks,
		Runner:        loggedRunner{runner: runner, logger: s.logger, session: started.Header.SessionID, deleted: deleted},
		Reviewer:      reviewer,
		AgentRunner:   reviewer,
		Autopilot:     policy,
		ReadOnly:      runner,
		Builder:       runner,
		Limits:        runner,
		Model:         runner,
		Context:       runner,
		Undoer:        runner,
		Notes:         func() (string, error) { return s.store.Notes(started.Header.SessionID) },
		Drafts:        func() ([]session.Draft, error) { return s.store.Drafts(started.Header.SessionID) },
		KeepDrafts:    func(drafts []session.Draft) (bool, error) { return s.store.SetDrafts(started.Header.SessionID, drafts) },
		Watch:         started.Watch(),
		Resumed:       resumed,
		ContextTokens: started.State.Context,
		History:       started.State.History,
		Typed:         started.State.Typed,
		PromptSeqs:    started.State.PromptSeqs,
		FromZest:      started.State.FromZest,
		WebCalls:      started.State.Web,
		Builds:        started.State.Builds,
		Web:           webSwitch(runner, settings.Client),
		Explore:       runner,
		Usage:         started.State.Usage,
		Notices:       notices,
		Close:         s.closer(runner, started.Header.SessionID),
	}, nil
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
	retired := s.retired
	s.retired = nil
	s.mu.Unlock()
	stopped, err := stopAllBackground(shells)
	for _, sh := range retired {
		sh.release()
	}
	return stopped, err
}

func (s *uiSessions) retireShells() {
	s.retired = slices.AppendSeq(s.retired, maps.Values(s.shells))
	s.shells = map[string]shell{}
}

const stoppedByUser = "stopped with /shells stop"

type uiShells struct {
	s *uiSessions
}

var _ tui.BackgroundShells = uiShells{}

func (u uiShells) managers() []backgroundManager {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	var out []backgroundManager
	for _, sh := range slices.AppendSeq(slices.Clone(u.s.retired), maps.Values(u.s.shells)) {
		if sh.background != nil {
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
	return tui.StoppedShell{}, fmt.Errorf("no background shell %s; /shells lists them", id)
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
