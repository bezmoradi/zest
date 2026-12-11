package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

const (
	needsTerminal = `the interactive session needs a terminal; use zest --print "<prompt>" to run once`
	yesNotice     = "--yes is on: every tool call runs without asking, so the model can run any command with your permissions."
)

func runInteractive(ctx context.Context, opts options, prompt string, release releaseNotices, stdin io.Reader, stdout, stderr io.Writer, kills *killSwitch) (int, error) {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return agentdomain.ExitUsage, usageError{needsTerminal}
	}
	if opts.resume != "" && opts.cont {
		return agentdomain.ExitUsage, usageError{"--resume and --continue can't be used together"}
	}
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	themes := newThemeFiles(cfg.Paths)
	theme, err := loadTheme(themes, cfg.Theme)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	fileModel := cfg.Model
	opts.isolateOptions = opts.settle(cfg)
	if err := configs.EnsureDir(cfg.Paths.State); err != nil {
		return agentdomain.ExitError, fmt.Errorf("creating the state folder: %w", err)
	}
	logger, closeLog := newLogger(cfg.Paths, stderr)
	defer closeLog()

	cwd, err := sessionRoot()
	if err != nil {
		return agentdomain.ExitError, err
	}
	sanitizer := newSanitizer()
	var notes bytes.Buffer
	store, err := newJournalStore(cfg.Paths, sanitizer, &notes)
	if err != nil {
		return agentdomain.ExitError, fmt.Errorf("opening the sessions folder: %w", err)
	}
	sessions := &uiSessions{ctx: ctx, yes: opts.yes, accept: opts.accept, cwd: cwd, store: store, kills: kills, sanitizer: sanitizer, logger: logger, tools: map[string]rootTools{}}
	sessions.isolateOptions = opts.isolateOptions
	defer sessions.releaseFirst()
	root, keep := cwd, ""
	if opts.resume != "" || opts.cont {
		old, code, err := openForResume(store, opts, cwd)
		if err != nil {
			return code, err
		}
		if err := evalSessionRefused(old.header, sanitizer); err != nil {
			_ = old.journal.Close()
			return agentdomain.ExitUsage, err
		}
		sessions.first = &old
		root, keep = old.header.Root, old.header.SessionID
		cfg.Model = old.header.Model
		cfg.Provider = old.header.Provider
	} else if opts.model != "" {
		cfg.Model = opts.model
	}
	sessions.cfg = cfg
	keys, err := newKeyStore(ctx, cfg, &notes)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	provider, err := buildProvider(cfg, keys, logger)
	if err != nil {
		return agentdomain.ExitUsage, err
	}
	sessions.provider = provider
	if _, err := sessions.toolsFor(root); err != nil {
		return agentdomain.ExitError, err
	}
	applyRetention(ctx, store, cfg, keep, logger, &notes)

	var notices []string
	if text, ok := takeFirstRunNotice(cfg.Paths); ok {
		notices = append(notices, text)
	}
	if opts.yes {
		notices = append(notices, yesNotice)
	}
	notices = append(notices, isolateNotices(opts.isolateOptions)...)
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		notices = append(notices, text)
	}
	notices = append(notices, release.start...)
	for line := range strings.SplitSeq(strings.TrimSpace(notes.String()), "\n") {
		if line = strings.TrimPrefix(line, "zest: "); line != "" {
			notices = append(notices, sanitizer.Sanitize(line))
		}
	}
	if text, ok := takeAllowlistOffer(cfg.Paths); ok {
		notices = append(notices, text)
	}
	allowlist := newUserConfig(cfg)
	reload := &reloader{sessions: sessions, allowlist: allowlist, themes: themes, configFile: cfg.Paths.File, flagModel: opts.model, fileModel: fileModel}

	ui := tui.New(tui.Config{
		In:        in,
		Out:       out,
		Sanitizer: sanitizer,
		Version:   VERSION,
		Model:     cfg.Model,
		Root:      root,
		Yes:       opts.yes,
		Notices:   notices,
		Prompt:    prompt,
		Kill:      kills.fire,
		Allowlist: allowlist,
		Theme:     theme,
		Themes:    themes,
		Reload:    reload.reload,
	})
	kills.onForce(ui.ForceQuit)
	sessions.sink = ui.Sink()
	sessions.chooser = ui.Chooser()
	sessions.approver = services.NewPolicy(policyConfig(opts.yes, allowlist), ui.Prompter())
	return ui.Run(ctx, release.showIn(sessions, ui.Sink()))
}

type rootTools struct {
	shell    shell
	registry agentports.ToolRegistry
}

type uiSessions struct {
	ctx       context.Context
	cfg       configs.Config
	yes       bool
	accept    bool
	cwd       string
	store     *jsonl.Store
	kills     *killSwitch
	provider  conversationports.Provider
	sanitizer contracts.Sanitizer
	sink      agentports.EventSink
	chooser   sessionports.RecoveryChooser
	approver  *services.Policy
	logger    contracts.Logger

	mu    sync.Mutex
	first *resumed
	tools map[string]rootTools
	isolateOptions
}

var _ tui.Sessions = (*uiSessions)(nil)

func (s *uiSessions) releaseFirst() {
	s.mu.Lock()
	first := s.first
	s.first = nil
	s.mu.Unlock()
	if first != nil {
		closeJournal(s.ctx, first.journal, s.logger)
	}
}

func (s *uiSessions) toolsFor(root string) (rootTools, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rt, ok := s.tools[root]; ok {
		return rt, nil
	}
	sh, err := selectShell(s.ctx, s.isolateOptions, s.cfg, root, s.kills, nil)
	if err != nil {
		return rootTools{}, err
	}
	registry, err := newTools(s.cfg, root, sh, s.sanitizer)
	if err != nil {
		return rootTools{}, err
	}
	rt := rootTools{shell: sh, registry: registry}
	s.tools[root] = rt
	return rt, nil
}

func (s *uiSessions) Open(ctx context.Context) (tui.Session, error) {
	s.mu.Lock()
	first := s.first
	s.first = nil
	s.mu.Unlock()
	if first != nil {
		return s.resume(ctx, *first)
	}
	return s.New(ctx, s.cfg.Model)
}

func (s *uiSessions) New(_ context.Context, model string) (tui.Session, error) {
	rt, err := s.toolsFor(s.cwd)
	if err != nil {
		return tui.Session{}, err
	}
	started := time.Now()
	header := session.Header{
		SchemaVersion: session.SchemaVersion,
		SessionID:     newSessionID(started),
		Created:       started,
		Root:          s.cwd,
		Model:         model,
		Provider:      s.cfg.Provider,
		ShellPath:     rt.shell.info.Path,
		ShellVersion:  rt.shell.info.Version,
		ZestVersion:   VERSION,
		System: agentdomain.SystemPrompt(agentdomain.PromptFacts{
			OS:             promptOS(s.isolateOptions),
			ShellPath:      rt.shell.info.Path,
			ShellVersion:   rt.shell.info.Version,
			SessionRoot:    s.cwd,
			StartedAt:      started,
			OutputCapBytes: s.cfg.MaxOutputBytes,
		}),
		Tools: rt.registry.Specs(),
	}
	cfg := s.cfg
	cfg.Model = model
	journal := &lazyJournal{store: s.store, header: header, first: configSnapshot(cfg, s.yes)}
	s.logger.Info(s.ctx, "session started", "session", header.SessionID, "model", model)
	logged, runner := s.runner(header, rt, journal, session.Resumed{})
	return tui.Session{
		Info:     s.info(header, rt),
		Runner:   logged,
		EditMode: runner,
		Limits:   runner,
		Close:    journal.Close,
	}, nil
}

func (s *uiSessions) Resume(ctx context.Context, id string) (tui.Session, error) {
	if !session.ValidSessionID(id) {
		return tui.Session{}, fmt.Errorf("%q is %w", s.sanitizer.Reveal(id), session.ErrInvalidID)
	}
	loaded, journal, err := s.store.Open(id)
	if err != nil {
		return tui.Session{}, err
	}
	return s.resume(ctx, resumed{header: loaded.Header, journal: journal, loaded: loaded})
}

func (s *uiSessions) List() ([]session.Summary, error) {
	return s.store.List()
}

func (s *uiSessions) resume(ctx context.Context, r resumed) (tui.Session, error) {
	opened, err := s.recover(ctx, r)
	if err != nil {
		closeJournal(s.ctx, r.journal, s.logger)
		return tui.Session{}, err
	}
	return opened, nil
}

func (s *uiSessions) recover(ctx context.Context, r resumed) (tui.Session, error) {
	h := r.header
	id := s.sanitizer.Reveal(h.SessionID)
	if h.Provider != s.cfg.Provider {
		return tui.Session{}, fmt.Errorf("session %s uses the provider %s, which this session of Zest isn't set up for", id, s.sanitizer.Reveal(h.Provider))
	}
	if err := evalSessionRefused(h, s.sanitizer); err != nil {
		return tui.Session{}, err
	}
	var notices []string
	if h.Root != s.cwd {
		notices = append(notices, fmt.Sprintf("session %s belongs to %s, so its commands run there, not in %s",
			id, s.sanitizer.Reveal(h.Root), s.sanitizer.Reveal(s.cwd)))
	}
	if note, ok := droppedNote(r, s.sanitizer); ok {
		notices = append(notices, note)
	}
	report, err := sessionservices.Recover(ctx, sessionservices.RecoveryConfig{
		Journal:   r.journal,
		Inspector: isolateInspector(s.isolateOptions, s.cfg, h.Root, local.NewInspector()),
		Chooser:   s.chooser,
		Files:     newFileEditor(),
	}, r.loaded.Entries)
	if err != nil {
		return tui.Session{}, fmt.Errorf("recovering session %s: %w", id, err)
	}
	if b := report.Blocked; b != nil {
		return tui.Session{}, fmt.Errorf("recovering session %s: the command of call %s may still be running in process group %d",
			id, s.sanitizer.Reveal(b.CallID), b.Launch.PGID)
	}
	notices = append(notices, recoveredNotes(r, report, s.sanitizer)...)
	if report.Resumed.AcceptEdits {
		notices = append(notices, agentdomain.AcceptEditsResumedNotice)
	}
	rt, err := s.toolsFor(h.Root)
	if err != nil {
		return tui.Session{}, err
	}
	s.logger.Info(s.ctx, "session resumed", "session", h.SessionID, "model", h.Model)
	logged, runner := s.runner(h, rt, r.journal, report.Resumed)
	return tui.Session{
		Info:     s.info(h, rt),
		Runner:   logged,
		EditMode: runner,
		Limits:   runner,
		Resumed:  true,
		History:  report.Resumed.History,
		Notices:  notices,
		Close:    r.journal.Close,
	}, nil
}

func (s *uiSessions) info(h session.Header, rt rootTools) agentdomain.SessionInfo {
	return agentdomain.SessionInfo{
		ID:           h.SessionID,
		Model:        h.Model,
		Provider:     h.Provider,
		Root:         h.Root,
		ZestVersion:  VERSION,
		ShellPath:    rt.shell.info.Path,
		ShellVersion: rt.shell.info.Version,
	}
}

func (s *uiSessions) runner(h session.Header, rt rootTools, journal sessionports.Journal, state session.Resumed) (loggedRunner, *agentservices.Runner) {
	runner := agentservices.NewRunner(agentservices.Deps{
		Provider: s.provider,
		Tools:    rt.registry,
		Approver: isolateApprover(s.isolateOptions, s.approver),
		Sink:     s.sink,
		Journal:  journal,
	}, agentservices.Config{
		Model:           h.Model,
		System:          h.System,
		MaxOutputTokens: s.cfg.MaxOutputTokens,
		Limits: agentdomain.Limits{
			MaxTurns:           s.cfg.MaxTurns,
			MaxToolCalls:       s.cfg.MaxToolCalls,
			MaxRunCostMicroUSD: s.cfg.MaxRunCostMicroUSD,
		},
		SessionRoot:     h.Root,
		Tools:           h.Tools,
		History:         state.History,
		AskAgain:        state.Unknown,
		AcceptEdits:     state.AcceptEdits,
		AcceptEditsFlag: s.accept,
		LastEnd:         state.LastEnd,
		Instructions:    projectInstructions(s.ctx, h.Root, len(state.History) == 0, s.sink),
	})
	return loggedRunner{runner: runner, logger: s.logger, session: h.SessionID}, runner
}

type loggedRunner struct {
	runner  agentports.Runner
	logger  contracts.Logger
	session string
}

func (r loggedRunner) Run(ctx context.Context, prompt string) agentdomain.RunEnd {
	r.logger.Info(ctx, "run started", "session", r.session)
	return r.ended(ctx, "run ended", r.runner.Run(ctx, prompt))
}

func (r loggedRunner) Retry(ctx context.Context) agentdomain.RunEnd {
	r.logger.Info(ctx, "retry started", "session", r.session)
	return r.ended(ctx, "retry ended", r.runner.Retry(ctx))
}

func (r loggedRunner) Compact(ctx context.Context) agentdomain.RunEnd {
	r.logger.Info(ctx, "compaction started", "session", r.session)
	return r.ended(ctx, "compaction ended", r.runner.Compact(ctx))
}

func (r loggedRunner) CanRetry() error {
	return r.runner.CanRetry()
}

func (r loggedRunner) CanCompact() error {
	return r.runner.CanCompact()
}

func (r loggedRunner) ended(ctx context.Context, what string, end agentdomain.RunEnd) agentdomain.RunEnd {
	r.logger.Info(ctx, what, "session", r.session, "exit_code", end.ExitCode, "reason", int(end.Reason), "limit", string(end.Limit))
	return end
}
