package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/acp"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/tools/askuser"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/reportfindings"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

type acpOptions struct {
	isolateOptions
	model       string
	effort      string
	readOnly    bool
	readOnlySet bool
}

func newACPCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader, sources func() configs.Sources) *cobra.Command {
	var opts acpOptions
	cmd := &cobra.Command{
		Use:   "acp",
		Short: "Serve an editor over ACP version 2 on stdin and stdout",
		Long:  "`zest acp` is the agent an editor starts: it speaks the Agent Client Protocol\n(ACP), version 2, as newline-delimited JSON-RPC on stdin and stdout, and logs\nto its log file and stderr. Prompts, approvals, sessions, the model, the effort\nand the edit mode come from the editor. `zest acp setup` is the sign-in an\neditor runs in a terminal.",
		Args:  subcommandArgs("`zest acp` takes no arguments other than setup"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.isolateSet = cmd.Flags().Changed("isolate")
			opts.readOnlySet = cmd.Flags().Changed("read-only")
			if err := modelEffortFlags(cmd.Flags().Changed, opts.model, opts.effort); err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			code, err := runACP(cmd.Context(), opts, load, stdin, stdout, stderr, kills)
			*exitCode = code
			return err
		},
	}
	flags := cmd.Flags()
	flags.BoolVar(&opts.isolate, "isolate", false, isolateFlagUsage)
	flags.StringVar(&opts.model, "model", "", "model for new sessions (default: the config's model.id)")
	flags.StringVar(&opts.effort, "effort", "", effortUsage())
	flags.BoolVar(&opts.readOnly, "read-only", false, readOnlyUsage)
	cmd.SetFlagErrorFunc(acpFlagError)
	cmd.AddCommand(newSetupCommand(stderr, exitCode, load, sources))
	return cmd
}

var acpTerminalFlags = map[string]string{
	"print":     "the editor sends each prompt",
	"p":         "the editor sends each prompt",
	"output":    "the editor reads Zest's answers over ACP",
	"image":     "the editor attaches images to its prompts",
	"autopilot": "the editor turns autopilot on for each session with its mode option",
	"resume":    "the editor opens and resumes sessions",
	"continue":  "the editor opens and resumes sessions",
	"trace":     "to get a trace file, run the task with `zest --trace` in a terminal",
	"clean":     "to run without your additions, start `zest --clean` in a terminal, or give `zest acp` a config file of its own with `--config`",
}

func acpFlagError(cmd *cobra.Command, err error) error {
	unknown, ok := errors.AsType[*pflag.NotExistError](err)
	if !ok {
		return flagError(cmd, err)
	}
	name := unknown.GetSpecifiedName()
	reason, terminal := acpTerminalFlags[name]
	if !terminal {
		return flagError(cmd, err)
	}
	shown := "--" + name
	if len(name) == 1 {
		shown = "-" + name
	}
	return usageError{fmt.Sprintf("`zest acp` doesn't take `%s`: %s", shown, reason)}
}

func protocolOutput(stdout io.Writer) (io.Writer, func() error, error) {
	if stdout != io.Writer(os.Stdout) {
		return stdout, func() error { return nil }, nil
	}
	fd, err := unix.FcntlInt(uintptr(unix.Stdout), unix.F_DUPFD_CLOEXEC, 3)
	if err != nil {
		return nil, nil, fmt.Errorf("keeping stdout for the protocol: %w", err)
	}
	if err := unix.Dup2(unix.Stderr, unix.Stdout); err != nil {
		closeErr := unix.Close(fd)
		return nil, nil, errors.Join(fmt.Errorf("pointing stdout at stderr: %w", err), closeErr)
	}
	if err := pollable(fd); err != nil {
		closeErr := unix.Close(fd)
		return nil, nil, errors.Join(err, closeErr)
	}
	out := os.NewFile(uintptr(fd), "acp-protocol")
	return out, out.Close, nil
}

func pollable(fd int) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("checking what stdout is: %w", err)
	}
	if kind := st.Mode & unix.S_IFMT; kind != unix.S_IFIFO && kind != unix.S_IFSOCK {
		return nil
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return fmt.Errorf("making the protocol output non-blocking: %w", err)
	}
	return nil
}

func runACP(ctx context.Context, opts acpOptions, load configLoader, stdin io.Reader, stdout, stderr io.Writer, kills *killSwitch) (code int, err error) {
	out, closeOut, err := protocolOutput(stdout)
	if err != nil {
		return agentdomain.ExitError, err
	}
	cfg, err := load()
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	if cfg, err = effortFlag(cfg, opts.effort); err != nil {
		return agentdomain.ExitUsage, err
	}
	if opts.model != "" {
		cfg.Model = opts.model
	}
	opts.isolateOptions = opts.settle(cfg)
	opts.readOnly = flagOrConfig(opts.readOnly, opts.readOnlySet, cfg.ReadOnly)
	logger, closeLog, err := openLog(ctx, cfg, stderr)
	if err != nil {
		return agentdomain.ExitError, err
	}
	defer func() { failWith(&code, &err, closeLog()) }()
	defer func() {
		if err := closeOut(); err != nil {
			logger.Error(ctx, "closing the protocol output failed", "error", err.Error())
		}
	}()
	sanitizer := newSanitizer()
	store, err := newJournalStore(cfg, sanitizer, stderr, logLeftFiles(ctx, logger))
	if err != nil {
		return agentdomain.ExitError, err
	}
	attach, err := newAttachments(ctx, cfg, always(cfg))
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	wiring := wiringOf(cfg)
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, always(cfg), logger)
	if err := applyRetention(ctx, lifecycle, cfg, "", logger, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	var start []string
	start = append(start, providerNotices(ctx, cfg, sanitizer)...)
	if err := readServerList(ctx, cfg); err != nil {
		start = append(start, sanitizer.Sanitize("the model list of "+cfg.Provider+" can't be read, so the editor offers only the models named in the config file: "+err.Error()))
	}
	unlisted := planNotices(ctx, cfg)
	for _, notice := range unlisted {
		start = append(start, sanitizer.Sanitize(notice.Text))
	}
	if onPlan(cfg) && len(unlisted) == 0 {
		notice, err := firstPlanNotice(cfg)
		if err != nil {
			return agentdomain.ExitError, err
		}
		if notice != "" {
			start = append(start, notice)
		}
	}
	tel, err := startTelemetry(ctx, cfg, stderr, sanitizer, logger)
	if err != nil {
		return telemetryExit(err), err
	}
	defer tel.finish(ctx)
	host := &acpHost{
		ctx:          ctx,
		cfg:          cfg,
		iso:          opts.isolateOptions,
		flagModel:    opts.model,
		fixedKeys:    keysOfFlags(opts.model != "", opts.effort != "", false, opts.readOnlySet),
		readOnly:     opts.readOnly,
		readOnlySet:  opts.readOnlySet,
		store:        store,
		lifecycle:    lifecycle,
		sanitizer:    sanitizer,
		logger:       logger,
		kills:        kills,
		allowlist:    newUserConfig(cfg, newRuleWatch(cfg.Paths, sanitizer, logger)),
		startNotices: start,
		keyAddress:   newKeyAddress(cfg, thenNewServer),
		shells:       map[string]shell{},
		starting:     map[string]chan struct{}{},
		tracer:       tel.tracer(nil),
	}
	var models []acp.Model
	for _, m := range modelsOfKnownFormat(cfg, wiring.models()) {
		models = append(models, acp.Model{ID: m.ID, Name: m.Name, Description: m.Strength})
	}
	agent := acp.New(acp.Config{
		In:           stdin,
		Out:          out,
		Host:         host,
		Images:       acpImages{limits: wiring.images(), check: attach.Check},
		Sanitizer:    sanitizer,
		HiddenKeys:   hiddenKeys(ctx, cfg),
		SignIn:       signInOffer(cfg),
		Logger:       logger,
		Version:      zestVersion,
		Models:       models,
		EffortLevels: wiring.efforts,
		Provider:     providerLabel(cfg.Provider),
		RequestGrace: openingGrace,
		Closing: func() {
			kills.leave(loggedNotices{w: stderr, failed: func(err error) {
				logger.Error(ctx, "saying which MCP servers are slow to stop failed", "error", err.Error())
			}})
		},

		TerminalCommand: tui.BuiltIn,
		SettingName:     tui.SettingName,
		NoLimits:        host.allowlist.noLimits,
		ResumeCommand:   host.resumeCommand,
	})
	logger.Info(ctx, "acp started", "isolate", opts.isolate)
	if err := agent.Serve(ctx); err != nil {
		return agentdomain.ExitError, err
	}
	logger.Info(ctx, "acp ended")
	return agentdomain.ExitSuccess, nil
}

type acpImages struct {
	limits conversation.ImageLimits
	check  func([]conversation.Image) error
}

func (i acpImages) Prepare(name string, data []byte) (conversation.Image, error) {
	p, err := conversation.PrepareImage(name, data, i.limits)
	if err != nil {
		return conversation.Image{}, fmt.Errorf("%s %w", name, err)
	}
	return p.Image, nil
}

func (i acpImages) Check(images []conversation.Image) error {
	return i.check(images)
}

type acpHost struct {
	tracer       contracts.Tracer
	ctx          context.Context
	cfg          configs.Config
	iso          isolateOptions
	flagModel    string
	fixedKeys    []string
	readOnly     bool
	readOnlySet  bool
	store        *jsonl.Store
	lifecycle    *sessionservices.Sessions
	sanitizer    contracts.Sanitizer
	logger       contracts.Logger
	kills        *killSwitch
	allowlist    *userConfig
	startNotices []string
	keyAddress   *keyAddress

	mu       sync.Mutex
	shells   map[string]shell
	starting map[string]chan struct{}
}

var _ acp.Host = (*acpHost)(nil)

func (h *acpHost) keySources(cfg configs.Config) keySources {
	sources := newKeySources(cfg)
	sources.address = h.keyAddress
	return sources
}

func (h *acpHost) Key(ctx context.Context) acp.KeyState {
	store, err := h.keySources(h.cfg).selectStore(ctx, h.cfg)
	if err != nil {
		return acp.KeyState{Problem: err.Error(), OldAddress: errors.Is(err, errOldAddress)}
	}
	return acp.KeyState{Present: true, Source: store.Describe(), Plan: wiringOf(h.cfg).plan.Name}
}

func (h *acpHost) List() ([]session.Summary, error) {
	return h.store.List()
}

func (h *acpHost) Transcript(id string) (session.Loaded, error) {
	return h.store.Transcript(id)
}

func (h *acpHost) Delete(id string) error {
	if !session.ValidSessionID(id) {
		return fmt.Errorf("%s is %w", quoted(h.sanitizer, id), session.ErrInvalidID)
	}
	if err := h.store.Remove(id); err != nil {
		return err
	}
	return removeTrace(h.cfg.Paths, id)
}

func (h *acpHost) shellFor(ctx context.Context, root string) (shell, error) {
	for {
		h.mu.Lock()
		if sh, ok := h.shells[root]; ok {
			h.mu.Unlock()
			return sh, nil
		}
		started, busy := h.starting[root]
		if !busy {
			started = make(chan struct{})
			h.starting[root] = started
		}
		h.mu.Unlock()
		if !busy {
			return h.startShell(ctx, root, started)
		}
		h.logger.Info(ctx, "acp session waits for the request that starts its folder")
		select {
		case <-started:
		case <-ctx.Done():
			return shell{}, ctx.Err()
		}
	}
}

func (h *acpHost) startShell(ctx context.Context, root string, started chan struct{}) (_ shell, err error) {
	var sh shell
	defer func() {
		h.mu.Lock()
		delete(h.starting, root)
		if err == nil {
			h.shells[root] = sh
		}
		h.mu.Unlock()
		close(started)
	}()
	sh, err = selectShell(ctx, h.iso, always(h.cfg), root, h.kills, func(text string) error {
		h.logger.Info(h.ctx, text)
		return nil
	}, h.logger)
	if err != nil {
		return shell{}, err
	}
	if !h.iso.isolate {
		leftovers, err := findLeftovers(ctx, h.store, root, h.logger)
		if err != nil {
			sh.release()
			return shell{}, err
		}
		if len(leftovers) > 0 {
			h.logger.Warn(h.ctx, leftoverLine(leftovers, h.sanitizer))
		}
	}
	return sh, nil
}

type acpWorkspace struct {
	agentservices.Session
	core     *agentservices.Sessions
	provider wiredProvider
	client   *mcp.Client
	notices  []string
	saved    *savedOutputFolder
	shell    shell
	auto     bool

	extensions []agentdomain.ActiveExtension
}

func (h *acpHost) build(ctx context.Context, cfg configs.Config, root string, setup acp.Setup, saved *savedOutputFolder) (acpWorkspace, error) {
	if err := ownFoldersRefused(cfg.Paths, root, h.sanitizer); err != nil {
		return acpWorkspace{}, &acp.InvalidError{Err: err}
	}
	servers, notices, err := h.servers(setup.MCPServers)
	if err != nil {
		return acpWorkspace{}, err
	}
	extensions, err := loadExtensions(ctx, processExtensions(), cfg, root, h.iso.isolate)
	if refused, ok := errors.AsType[*refusedExtension](err); ok {
		refused.noClean = true
	}
	if err != nil {
		return acpWorkspace{}, &acp.InvalidError{Err: err}
	}
	if err := extensions.openFolders(cfg, root, h.iso.isolate); err != nil {
		return acpWorkspace{}, &acp.InvalidError{Err: err}
	}
	notices = append(notices, extensions.notices...)
	auto, homeNotice := configuredAutopilot(cfg.Autopilot, homeRefusesAutopilot(rootHoldsHome(root), cfg.User.AskKinds()))
	if homeNotice != "" {
		notices = append(notices, homeNotice)
	}
	sh, err := h.shellFor(ctx, root)
	if err != nil {
		return acpWorkspace{}, err
	}
	sh = sh.freshBackground()
	keys, err := h.keySources(cfg).selectStore(ctx, cfg)
	if err != nil {
		return acpWorkspace{}, err
	}
	secrets := hiddenKeys(ctx, cfg)
	provider, err := buildProvider(cfg, keys, h.logger, nil, true)
	if err != nil {
		return acpWorkspace{}, err
	}
	registry, err := newTools(ctx, cfg, root, sh, h.sanitizer, saved, extensions)
	if err != nil {
		return acpWorkspace{}, err
	}
	ws := withCommands(newWorkspace(h.iso, sh, registry), cfg, root, sh, h.sanitizer)
	ws.Extensions = extensions.active
	if ws.Skills, ws.SkillCommands, err = addSkills(registry, findSkills(ctx, root, cfg, h.iso.isolate), ws.Extensions, cfg.Paths, secrets, h.sanitizer, setup.Sink); err != nil {
		return acpWorkspace{}, err
	}
	var client *mcp.Client
	if len(servers) > 0 {
		config := mcpConfig(ctx, cfg, servers, h.sanitizer, nil, h.kills)
		config.Life = mcp.LifeOfSession
		config = tellToolsChanged(config, func(text string) error { return emitNotice(setup.Sink, text) }, h.logger)
		if client, err = startServers(ctx, config); err != nil {
			return acpWorkspace{}, err
		}
		notices = append(notices, agentdomain.NoticeTexts(mcpNotices(client, config.Life))...)
		if err := registerMCP(client.States(), registry); err != nil {
			closeMCP(ctx, client, h.logger)
			return acpWorkspace{}, err
		}
	}
	if ws, err = withExplore(ctx, ws, cfg, root, h.sanitizer); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withShells(ws, cfg, sh, h.sanitizer); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if setup.TakesForms {
		if err := ws.Tools.Register(askuser.Tool{}); err != nil {
			closeMCP(ctx, client, h.logger)
			return acpWorkspace{}, err
		}
	}
	if ws, err = withNotes(ctx, ws, cfg, root, sh, h.store, saved, h.sanitizer); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withReview(ctx, ws, cfg, root, sh, h.sanitizer, saved); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withAgents(ws, findAgents(ctx, root, newInstructionRules(cfg.Paths)), secrets, setup.Sink); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	core := agentservices.NewSessions(agentservices.SessionDeps{
		Sessions:           h.lifecycle,
		Workspaces:         fixedWorkspace(ws),
		Instructions:       sessionInstructions(cfg.Paths),
		ReviewInstructions: reviewerInstructions(cfg.Paths),
		Sink:               setup.Sink,
		Outputs:            h.store,
		OldChats:           h.store.OldChats(),
		BuilderOldChats:    builderChats{OldChats: h.store.BuilderOldChats(), saved: saved},
		Changes:            newReviewChanges(always(cfg)),
		Commits:            newCommits(always(cfg)),
		Reviews:            h.store,
		Notes:              h.store,
		Snapshots:          sessionSnapshots(cfg, always(cfg), logLeftFiles(ctx, h.logger)),
		ReviewPrompts:      reviewPrompts,
		FindingsTool:       reportfindings.Tool{},
		TypedText:          typedText,
		Tracer:             h.tracer,
		Filters:            processExtensions(),
		Checks:             processExtensions(),
		Sanitizer:          h.sanitizer,
	}, agentservices.SessionConfig{ZestVersion: zestVersion, HiddenKeys: hiddenKeys(ctx, cfg), WaysOn: agentdomain.EditorWays, ResumeCommand: h.resumeCommand})
	return acpWorkspace{core: core, provider: provider, client: client, notices: notices, saved: saved, shell: sh, auto: auto, extensions: extensions.active}, nil
}

func (h *acpHost) New(ctx context.Context, setup acp.Setup) (acp.Session, error) {
	if err := formatNotSet(h.cfg); err != nil {
		return acp.Session{}, err
	}
	w, err := h.build(ctx, h.cfg, setup.Root, setup, &savedOutputFolder{})
	if err != nil {
		return acp.Session{}, err
	}
	if err := w.shell.checkLeftovers(ctx, nil); err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	settings := sessionSettings(h.cfg, w.provider, w.auto, h.readOnly, h.iso)
	started, err := w.core.Create(ctx, setup.Root, settings)
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	h.logger.Info(ctx, "acp session started", "session", started.Header.SessionID, "model", started.Info.Model)
	w.Session = started
	finished, err := h.finish(ctx, w, settings, setup, false)
	if err != nil {
		return acp.Session{}, withJournalClosed(started.Journal, err)
	}
	return finished, nil
}

func (h *acpHost) Resume(ctx context.Context, id string, setup acp.Setup) (acp.Session, error) {
	if !session.ValidSessionID(id) {
		return acp.Session{}, fmt.Errorf("%s is %w", quoted(h.sanitizer, id), session.ErrInvalidID)
	}
	opened, err := h.lifecycle.Find(session.FindRequest{ID: id, Runner: runnerChoice(h.iso, h.cfg)})
	if err != nil {
		return acp.Session{}, withRunnerHint(err, h.cfg)
	}
	resumed, err := h.resume(ctx, opened, setup)
	if err != nil {
		return acp.Session{}, withJournalClosed(opened.Journal, err)
	}
	return resumed, nil
}

func (h *acpHost) resumeCommand(id string) string {
	return h.iso.resumeCommandOf(h.cfg)(id)
}

func (h *acpHost) resume(ctx context.Context, opened sessionports.Opened, setup acp.Setup) (acp.Session, error) {
	hdr := opened.Loaded.Header
	id := h.sanitizer.Reveal(hdr.SessionID)
	if hdr.Root != setup.Root {
		return acp.Session{}, &acp.InvalidError{Err: fmt.Errorf("session %s belongs to %s, not %s", id, h.sanitizer.Reveal(hdr.Root), h.sanitizer.Reveal(setup.Root))}
	}
	if err := errors.Join(rootGone(hdr, h.sanitizer), providerRefused(hdr, h.cfg, h.sanitizer)); err != nil {
		return acp.Session{}, &acp.InvalidError{Err: err}
	}
	cfg := h.cfg
	cfg.Model = opened.Loaded.Model()
	used := cfg
	used.Model = cmp.Or(h.flagModel, cfg.Model)
	if err := formatNotSet(used); err != nil {
		return acp.Session{}, err
	}
	w, err := h.build(ctx, cfg, hdr.Root, setup, &savedOutputFolder{})
	if err != nil {
		return acp.Session{}, err
	}
	if err := w.shell.checkLeftovers(ctx, opened.Loaded.Entries); err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	w.shell.reserveShellIDs(opened.Loaded.Entries)
	w.notices = append(w.notices, resumeNotes(opened, h.sanitizer)...)
	started, err := w.core.Resume(ctx, opened, nil)
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	if b := started.Recovery.Blocked; b != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, fmt.Errorf("recovering session %s: %sthe command \"%s\" may still be running in process group %d; resume it in the terminal (%s) to wait for it, stop it or carry on", id, whose(b.ParentCallID, b.Agent), h.sanitizer.Reveal(session.FirstLine(b.Action.Command, shownActionRunes)), b.Launch.PGID, h.resumeCommand(id))
	}
	w.notices = append(w.notices, recoveredNotes(opened, started.Recovery, h.sanitizer)...)
	h.logger.Info(ctx, "acp session resumed", "session", hdr.SessionID, "model", started.Info.Model)
	settings := sessionSettings(cfg, w.provider, w.auto, h.readOnly, h.iso)
	w.Session = started
	return h.finish(ctx, w, settings, setup, true)
}

func (h *acpHost) finish(ctx context.Context, w acpWorkspace, settings agentservices.SessionSettings, setup acp.Setup, resumed bool) (acp.Session, error) {
	folders, err := sessionFoldersOf(h.store, w.Header.SessionID)
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	w.saved.use(folders)
	policy, err := newPolicy(setup.Prompter, h.allowlist, always(h.cfg), rootHoldsHome(w.Header.Root))
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	settings.ExploreApprover = exploreApprover(w.Header.Root, h.cfg.Paths)
	settings.Asker = setup.Asker
	settings.SizeKey = sizeKeyOf(h.cfg)
	runner, err := w.core.Runner(ctx, w.Session, settings, denyFirst(h.allowlist, isolateApprover(h.iso, policy)))
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	runner.SnapshotOpening(ctx)
	fail := func(err error) (acp.Session, error) {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, errors.Join(err, runner.Close())
	}
	policy.UseAutopilot(runner)
	policy.UseRecorder(runner)
	if resumed {
		if err := policy.Record(ctx, permission.TriggerResume); err != nil {
			return fail(err)
		}
	}
	info := w.Info
	info.ReadOnly = runner.ReadOnly()
	switch {
	case info.ReadOnly:
		w.notices = append(w.notices, readOnlyNotice(h.readOnly && h.readOnlySet, h.readOnly))
	case w.auto:
		w.notices = append(w.notices, autopilotNotice(false))
		if warning := runner.AutopilotWithoutUndo(); warning != "" {
			w.notices = append(w.notices, warning)
		}
	}
	if note, switching := modelFlagSwitch(info, h.flagModel); resumed && switching {
		if err := runner.SetModel(ctx, h.flagModel); err != nil {
			return fail(err)
		}
		info.Model = h.flagModel
		w.notices = append(w.notices, note)
	}
	var entries []session.Entry
	if resumed {
		loaded, err := h.store.Transcript(w.Header.SessionID)
		if err != nil {
			return fail(err)
		}
		entries = loaded.Entries
	}
	notices := slices.Concat(w.shell.isolateNotices(h.sanitizer), h.startNotices)
	for _, text := range hookNotices(h.cfg, w.Header.Root, w.shell.isolated) {
		notices = append(notices, h.sanitizer.Sanitize(text))
	}
	firstRun, ok, err := takeFirstRunNotice(h.cfg.Paths, h.iso.isolate)
	if err != nil {
		return fail(err)
	}
	if ok {
		notices = slices.Insert(notices, 0, firstRun)
	}
	live, err := runner.Live()
	if err != nil {
		return fail(err)
	}
	news := newSetupWatch(ctx, h.cfg, tui.Theme{}, setupView{
		fileApplies:    appliedByNewServer,
		foldersApplies: appliedByNewSession,
		isolated:       h.iso.isolate,
		fixed:          h.fixedKeys,
		kept:           func(string) []string { return nil },
		config:         always(h.cfg),
		tell:           func(line string) error { return emitNotice(setup.Sink, line) },
	}, h.sanitizer, h.logger)
	news.opens(w.Session, live, false)
	client, sh := w.client, w.shell
	forgetBackground := sh.registerBackground(h.kills)
	rules, changedRules := h.allowlist.own.rules.opens(ctx, ruleView{
		seeAll:  allRulesInShell,
		applies: newServerApplies,
		inUse:   h.allowlist.named,
		tell:    func(line string) error { return emitNotice(setup.Sink, line) },
	})
	w.notices = append(w.notices, changedRules...)
	checks := runChecks{
		deleted: &deletedWatch{store: h.store, sink: setup.Sink, logger: h.logger, session: w.Header.SessionID, seen: resumed},
		rules:   rules,
		setup:   news,
	}
	reviewer := loggedReviewer{reviewer: runner, logger: h.logger, session: w.Header.SessionID, checks: checks}
	return acp.Session{
		Info:          info,
		Skills:        w.Skills,
		SkillCommands: w.SkillCommands,
		Extensions:    w.extensions,
		Agents:        w.Agents,
		Runner:        loggedRunner{runner: runner, logger: h.logger, session: w.Header.SessionID, checks: checks},
		Reviewer:      reviewer,
		AgentRunner:   reviewer,
		Autopilot:     policy,
		Model:         runner,
		Effort:        w.provider,
		Entries:       entries,
		Usage:         w.State.Usage,
		Notices:       append(notices, w.notices...),
		Close: func() error {
			rules.closes()
			_, shellsErr := sh.stopBackground()
			forgetBackground()
			var mcpErr error
			if client != nil {
				mcpErr = client.Close(context.WithoutCancel(ctx))
			}
			return errors.Join(shellsErr, mcpErr, runner.Close())
		},
	}, nil
}
