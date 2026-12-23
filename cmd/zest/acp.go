package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/acp"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/mergedfindings"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/services"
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
		Long:  "zest acp is the agent an editor starts: it speaks the Agent Client Protocol\n(ACP), version 2, as newline-delimited JSON-RPC on stdin and stdout, and logs\nto its log file and stderr. Prompts, approvals, sessions, the model, the effort\nand the edit mode come from the editor. zest acp setup is the sign-in an\neditor runs in a terminal.",
		Args:  exactArgs(0, "zest acp takes no arguments other than setup"),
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
	flags.StringVar(&opts.effort, "effort", "", "effort level, such as low, medium or high")
	flags.BoolVar(&opts.readOnly, "read-only", false, readOnlyUsage)
	cmd.SetFlagErrorFunc(acpFlagError)
	cmd.AddCommand(newSetupCommand(exitCode, load, sources))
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
}

func acpFlagError(_ *cobra.Command, err error) error {
	unknown, ok := errors.AsType[*pflag.NotExistError](err)
	if !ok {
		return flagError(nil, err)
	}
	name := unknown.GetSpecifiedName()
	reason, terminal := acpTerminalFlags[name]
	if !terminal {
		return flagError(nil, err)
	}
	shown := "--" + name
	if len(name) == 1 {
		shown = "-" + name
	}
	return usageError{fmt.Sprintf("zest acp doesn't take %s: %s", shown, reason)}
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
	if err := configs.MakeStatePrivate(cfg.Paths); err != nil {
		return agentdomain.ExitError, fmt.Errorf("preparing the state folder: %w", err)
	}
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return agentdomain.ExitError, fmt.Errorf("checking the config folder: %w", err)
	}
	logger, closeLog, err := newLogger(ctx, cfg, stderr)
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
	attach, err := newAttachments(ctx, cfg)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	wiring := providerWirings[cfg.Provider]
	lifecycle := newSessionLifecycle(ctx, store, opts.isolateOptions, cfg, logger)
	if err := applyRetention(ctx, lifecycle, cfg, "", logger, stderr); err != nil {
		return agentdomain.ExitError, err
	}
	var start []string
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		start = append(start, text)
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
		readOnly:     opts.readOnly,
		readOnlySet:  opts.readOnlySet,
		store:        store,
		lifecycle:    lifecycle,
		sanitizer:    sanitizer,
		logger:       logger,
		kills:        kills,
		allowlist:    newUserConfig(cfg),
		startNotices: start,
		shells:       map[string]shell{},
		starting:     map[string]chan struct{}{},
		tracer:       tel.tracer(nil),
	}
	var models []acp.Model
	for _, m := range wiring.models() {
		models = append(models, acp.Model{ID: m.id, Name: m.name, Description: m.strength + "; " + m.price})
	}
	agent := acp.New(acp.Config{
		In:           stdin,
		Out:          out,
		Host:         host,
		Images:       acpImages{limits: wiring.images(), check: attach.Check},
		Sanitizer:    sanitizer,
		HiddenKeys:   hiddenKeys(ctx, cfg),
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
	readOnly     bool
	readOnlySet  bool
	store        *jsonl.Store
	lifecycle    *sessionservices.Sessions
	sanitizer    contracts.Sanitizer
	logger       contracts.Logger
	kills        *killSwitch
	allowlist    *userConfig
	startNotices []string

	mu       sync.Mutex
	shells   map[string]shell
	starting map[string]chan struct{}
}

var _ acp.Host = (*acpHost)(nil)

func (h *acpHost) Key(ctx context.Context) acp.KeyState {
	store, err := newKeySources(h.cfg).selectStore(ctx, h.cfg)
	if err != nil {
		return acp.KeyState{Problem: err.Error()}
	}
	return acp.KeyState{Present: true, Source: store.Describe()}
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
	sh, err = selectShell(ctx, h.iso, h.cfg, root, h.kills, func(text string) error {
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
	provider conversationports.Provider
	client   *mcp.Client
	notices  []string
	saved    *savedOutputFolder
	shell    shell
	auto     bool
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
	auto, homeNotice := configuredAutopilot(cfg.Autopilot, rootHoldsHome(root))
	switch {
	case auto:
		notices = append(notices, autopilotNotice(false, h.readOnly))
	case homeNotice != "":
		notices = append(notices, homeNotice)
	}
	sh, err := h.shellFor(ctx, root)
	if err != nil {
		return acpWorkspace{}, err
	}
	sh = sh.freshBackground()
	keys, err := newKeySources(cfg).selectStore(ctx, cfg)
	if err != nil {
		return acpWorkspace{}, err
	}
	secrets := hiddenKeys(ctx, cfg)
	provider, err := buildProvider(cfg, keys, secrets, h.logger, nil, true)
	if err != nil {
		return acpWorkspace{}, err
	}
	registry, err := newTools(ctx, cfg, root, sh, h.sanitizer, saved, extensions)
	if err != nil {
		return acpWorkspace{}, err
	}
	ws := withCommands(newWorkspace(h.iso, sh, registry), cfg, root, sh, h.sanitizer)
	ws.Extensions = extensions.active
	if ws.Skills, ws.SkillCommands, err = addSkills(ctx, registry, root, cfg.Paths, secrets, h.sanitizer, setup.Sink); err != nil {
		return acpWorkspace{}, err
	}
	var client *mcp.Client
	if len(servers) > 0 {
		config := mcpConfig(ctx, cfg, servers, h.sanitizer, nil, h.kills)
		config.PerSession = true
		if client, err = startServers(ctx, config); err != nil {
			return acpWorkspace{}, err
		}
		notices = append(notices, mcpNotices(client)...)
		if err := registerMCP(client, registry); err != nil {
			closeMCP(ctx, client, h.logger)
			return acpWorkspace{}, err
		}
	}
	if ws, err = withExplore(ctx, ws, cfg, root, h.sanitizer, saved); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withShells(ws, cfg, sh, h.sanitizer); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withNotes(ws, h.store, saved, h.sanitizer); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	if ws, err = withReview(ctx, ws, cfg, root, sh, h.sanitizer, saved); err != nil {
		closeMCP(ctx, client, h.logger)
		return acpWorkspace{}, err
	}
	prompts, err := reviewPrompts()
	if err != nil {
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
		Changes:            newReviewChanges(cfg),
		Reviews:            h.store,
		Notes:              h.store,
		Snapshots:          newSnapshots(cfg, logLeftFiles(ctx, h.logger)),
		ReviewPrompts:      prompts,
		MergeTool:          mergedfindings.Tool{},
		TypedText:          typedText,
		Tracer:             h.tracer,
		Filters:            processExtensions(),
		Checks:             processExtensions(),
		Sanitizer:          h.sanitizer,
	}, agentservices.SessionConfig{ZestVersion: zestVersion, Autopilot: auto, HiddenKeys: hiddenKeys(ctx, cfg), WaysOn: agentdomain.EditorWays})
	return acpWorkspace{core: core, provider: provider, client: client, notices: notices, saved: saved, shell: sh, auto: auto}, nil
}

func (h *acpHost) servers(fromEditor []acp.MCPServer) ([]mcp.Server, []string, error) {
	if h.iso.isolate {
		if len(h.cfg.MCPServers) > 0 || len(fromEditor) > 0 {
			return nil, []string{mcpOffNotice}, nil
		}
		return nil, nil, nil
	}
	servers := mcpServers(h.cfg)
	for _, s := range fromEditor {
		if !configs.ValidMCPServerName(s.Name) {
			return nil, nil, &acp.InvalidError{Err: fmt.Errorf("MCP server name %s must be 1 to 32 letters, digits or hyphens", quoted(h.sanitizer, s.Name))}
		}
		if slices.ContainsFunc(h.cfg.MCPServers, func(c configs.MCPServer) bool { return c.Name == s.Name }) {
			return nil, nil, &acp.InvalidError{Err: fmt.Errorf("MCP server %q is already in the user's config; give the editor's server another name", s.Name)}
		}
		server := mcp.Server{Name: s.Name, Command: s.Command, Args: s.Args, URL: s.URL, StartTimeout: configs.DefaultMCPStartTimeout, CallTimeout: configs.DefaultMCPCallTimeout, Editor: true}
		if s.URL != "" {
			if problem := configs.MCPURLProblem(s.URL); problem != "" {
				return nil, nil, &acp.InvalidError{Err: fmt.Errorf("MCP server %q: url %s", s.Name, problem)}
			}
		}
		for _, e := range s.Env {
			if strings.ContainsAny(e.Name, "=\x00") {
				return nil, nil, &acp.InvalidError{Err: fmt.Errorf("MCP server %q: %s isn't an environment variable name", s.Name, quoted(h.sanitizer, e.Name))}
			}
			server.Env = append(server.Env, e.Name+"="+e.Value)
		}
		for _, hd := range s.Headers {
			server.Headers = append(server.Headers, mcp.Header{Name: hd.Name, Value: hd.Value})
		}
		servers = append(servers, server)
	}
	return servers, nil, nil
}

func (h *acpHost) New(ctx context.Context, setup acp.Setup) (acp.Session, error) {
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
	return resumeCommand(h.iso.resumeFlag(h.cfg), id)
}

func (h *acpHost) resume(ctx context.Context, opened sessionports.Opened, setup acp.Setup) (acp.Session, error) {
	hdr := opened.Loaded.Header
	id := h.sanitizer.Reveal(hdr.SessionID)
	if hdr.Root != setup.Root {
		return acp.Session{}, &acp.InvalidError{Err: fmt.Errorf("session %s belongs to %s, not %s", id, h.sanitizer.Reveal(hdr.Root), h.sanitizer.Reveal(setup.Root))}
	}
	if err := errors.Join(rootGone(hdr, h.sanitizer), providerRefused(hdr, h.cfg.Provider, h.sanitizer)); err != nil {
		return acp.Session{}, &acp.InvalidError{Err: err}
	}
	cfg := h.cfg
	cfg.Model = opened.Loaded.Model()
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
	folder, err := h.store.OutputFolder(w.Header.SessionID)
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
	w.saved.set(folder, w.Header.SessionID)
	policy := services.NewPolicy(policyConfig(h.allowlist, rootHoldsHome(w.Header.Root), h.cfg), setup.Prompter)
	settings.ExploreApprover = exploreApprover(w.Header.Root)
	settings.Asker = setup.Asker
	runner, err := w.core.Runner(ctx, w.Session, settings, denyFirst(h.allowlist, isolateApprover(h.iso, policy)))
	if err != nil {
		closeMCP(ctx, w.client, h.logger)
		return acp.Session{}, err
	}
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
	if info.ReadOnly {
		w.notices = append(w.notices, readOnlyNotice(h.readOnly && h.readOnlySet, h.readOnly))
	}
	if note, switching := modelFlagSwitch(info, h.flagModel); resumed && switching {
		if err := runner.SetModel(ctx, h.flagModel); err != nil {
			return fail(err)
		}
		info.Model = h.flagModel
		w.notices = append(w.notices, note)
	}
	effort, ok := w.provider.(agentports.EffortSwitch)
	if !ok {
		return fail(fmt.Errorf("the provider %s can't change its effort level", h.cfg.Provider))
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
	client, sh := w.client, w.shell
	forgetBackground := sh.registerBackground(h.kills)
	deleted := &deletedWatch{store: h.store, sink: setup.Sink, logger: h.logger, session: w.Header.SessionID, seen: resumed}
	return acp.Session{
		Info:          info,
		Skills:        w.Skills,
		SkillCommands: w.SkillCommands,
		Runner:        loggedRunner{runner: runner, logger: h.logger, session: w.Header.SessionID, deleted: deleted},
		Reviewer:      loggedReviewer{reviewer: runner, logger: h.logger, session: w.Header.SessionID, deleted: deleted},
		Autopilot:     policy,
		Model:         runner,
		Effort:        effort,
		Entries:       entries,
		Usage:         w.State.Usage,
		Notices:       append(notices, w.notices...),
		Close: func() error {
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
