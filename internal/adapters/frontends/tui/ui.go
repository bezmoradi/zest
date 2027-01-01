package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

const shutdownGrace = 5 * time.Second

var errClosed = errors.New("the terminal UI has closed")

type Session struct {
	Info               agentdomain.SessionInfo
	ExploreModel       string
	BuilderModel       string
	Skills             agentdomain.Skills
	SkillCommands      agentports.SkillCommands
	Agents             agentdomain.Agents
	Hooks              []agentdomain.Hook
	Runner             agentports.Runner
	Reviewer           agentports.Reviewer
	AgentRunner        agentports.AgentRunner
	OwnCommands        agentports.OwnCommands
	Autopilot          permissionports.AutopilotSwitch
	HomeRefusesAuto    bool
	ReadOnly           agentports.ReadOnlySwitch
	Builder            agentports.BuilderSwitch
	BuilderAside       agentports.BuilderAside
	Questions          *permission.Turns
	PendingBuild       *session.PendingBuild
	Web                agentports.WebSwitch
	Explore            agentports.ExploreModelSwitch
	BuilderModelSwitch agentports.BuilderModelSwitch
	Resumed            bool
	ContextTokens      int64
	Interrupted        bool
	History            []conversation.Message
	Typed              map[int]string
	PromptSeqs         map[int]int64
	CopiedSeqs         map[int64]int64
	FromZest           map[int]session.ZestMessage
	WebCalls           map[int][]conversation.WebCall
	Builds             map[int][]session.BuildReport
	OwnRuns            map[int][]session.OwnCommand
	OwnRunsWaiting     int
	Usage              conversation.Usage
	Notices            []agentdomain.Notice
	Close              func() error
	Limits             agentports.LimitsSwitch
	Model              agentports.ModelSwitch
	Context            agentports.ContextView
	Undoer             sessionports.Undoer
	Notes              func() (string, error)
	Drafts             func() ([]session.Draft, error)
	KeepDrafts         func(drafts []session.Draft) (bool, error)
	Watch              agentports.ShellWatch
	Provider           *ProviderSwitch
	Reloaded           *Reloaded
	Servers            string
	Also               []string
	NotReloaded        error
}

type KeptChoices struct {
	KeepModel  bool
	KeepEffort bool
}

type NewSession struct {
	Model string
	Own   bool
	KeptChoices
}

type ProviderSwitch struct {
	Name         string
	SameService  bool
	Models       []ModelChoice
	ReadModels   ReadModels
	FindModel    FindModel
	Estimates    bool
	Settings     Settings
	EffortLevels func(model string) []string
	Effort       agentports.EffortSwitch
	Attach       Attacher
	Plan         Plan
}

type Sessions interface {
	Open(ctx context.Context) (Session, error)
	New(ctx context.Context, want NewSession) (Session, error)
	Reload(ctx context.Context, kept KeptChoices) (Session, error)
	Apply(ctx context.Context, kept KeptChoices) (Session, error)
	Resume(ctx context.Context, id string) (Session, error)
	Fork(ctx context.Context, from string, at int64, notice string) (Session, error)
	List() ([]session.Summary, error)
	Prompts(root string, limit int) ([]session.PastPrompt, error)
	Transcript(id string) (session.Loaded, error)
}

type Config struct {
	In            *os.File
	Out           *os.File
	Sanitizer     contracts.Sanitizer
	Items         []screen.Item
	Others        OtherItems
	Drawers       Drawers
	Conversation  screen.Drawing
	Version       string
	Model         string
	Root          string
	Clean         bool
	ConfigFile    string
	ExportFolder  string
	PromptFolder  string
	Welcomed      *Welcomed
	Notices       []agentdomain.Notice
	Prompt        string
	HideKeys      func(text string) string
	PlainWrite    func(err error) error
	Kill          func()
	OpeningGrace  time.Duration
	JobControl    func() error
	Allowlist     permissionports.AllowlistStore
	AllowlistHint func() (string, error)
	GuideUnused   func() (bool, error)
	Theme         Theme
	Themes        Themes
	Reload        func() (Reloaded, error)
	Uses          agentports.CommandUses
	SaveModel     func(ctx context.Context, id string) error
	SessionOnly   *SessionChoices
	Models        []ModelChoice
	ReadModels    ReadModels
	FindModel     FindModel
	Estimates     bool
	ModelName     func(id string) string
	Settings      Settings
	EffortLevels  func(model string) []string
	Effort        agentports.EffortSwitch
	Update        Updater
	Attach        Attacher
	Notify        Notifier
	Notifier      func(setting string) Notifier
	Shells        BackgroundShells
	Leftovers     func(ctx context.Context) ([]session.Leftover, error)
	StopLeftovers func(ctx context.Context, leftovers []session.Leftover) error
	Scope         string
	Provider      string
	Providers     []ProviderChoice
	Permissions   func() PermissionsView
	NoLimits      func() bool
	Extensions    Extensions
	ProjectFiles  func(ctx context.Context, found func(path string)) (cut bool, err error)
	SymbolWidth   int

	MaxProjectFiles int

	Verbosity     string
	Display       Display
	PromptHistory int

	MaxRunCostMicroUSD int64
	Plan               Plan
}

type UI struct {
	cfg       Config
	mu        sync.Mutex
	program   *tea.Program
	typed     *typedInput
	done      chan struct{}
	approvals atomic.Uint64
	forced    atomic.Bool
	forcing   chan struct{}
	last      string
	origin    string
}

func New(cfg Config) *UI {
	if cfg.Kill == nil {
		cfg.Kill = func() {}
	}
	return &UI{cfg: cfg, done: make(chan struct{}), forcing: make(chan struct{})}
}

func (u *UI) Sink() agentports.EventSink {
	return sink{ui: u}
}

func (u *UI) Prompter() permissionports.Prompter {
	return &prompter{ui: u}
}

func (u *UI) Chooser() sessionports.RecoveryChooser {
	return &chooser{ui: u}
}

func (u *UI) Run(ctx context.Context, sessions Sessions) (int, error) {
	if sessions == nil {
		return agentdomain.ExitError, errors.New("tui: no sessions")
	}
	if u.cfg.Sanitizer == nil {
		return agentdomain.ExitError, errors.New("tui: no sanitizer")
	}
	if u.cfg.Attach == nil {
		return agentdomain.ExitError, errors.New("tui: no image attacher")
	}
	if u.cfg.JobControl == nil {
		return agentdomain.ExitError, errors.New("tui: no job-control check")
	}
	if err := screen.CheckRow(underScreen, u.cfg.Items); err != nil {
		return agentdomain.ExitError, fmt.Errorf("tui: %w", err)
	}
	if err := screen.CheckDrawing(u.cfg.Conversation); err != nil {
		return agentdomain.ExitError, fmt.Errorf("tui: %w", err)
	}
	m := newModel(ctx, u.cfg, sessions)
	m.stops = make(chan os.Signal, 1)
	signal.Notify(m.stops, syscall.SIGTSTP)
	defer signal.Stop(m.stops)
	opts := []tea.ProgramOption{tea.WithoutSignalHandler(), tea.WithEnvironment(programEnviron())}
	if u.cfg.In != nil {
		m.typedInput = newTypedInput(u.cfg.In)
		opts = append(opts, tea.WithInput(m.typedInput), tea.WithFilter(fromTypedInput))
	}
	if u.cfg.Out != nil {
		m.output = &terminalOutput{terminalFile: u.cfg.Out}
		opts = append(opts, tea.WithOutput(m.output))
	}
	p := tea.NewProgram(m, opts...)
	m.holdTerminal(p)
	u.mu.Lock()
	u.program, u.typed = p, m.typedInput
	u.mu.Unlock()

	if m.typedInput != nil {
		go m.typedInput.deliverTo(p)
	}
	watchDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			p.Send(contextDoneMsg{})
		case <-watchDone:
		}
	}()
	stops := m.stops
	go func() {
		for {
			select {
			case <-stops:
				p.Send(suspendMsg{})
			case <-watchDone:
				return
			}
		}
	}()
	final, runErr := p.Run()
	var left []heldMsg
	if m.typedInput != nil {
		var leftErr error
		left, leftErr = m.typedInput.close()
		runErr = errors.Join(runErr, leftErr)
	}
	if m.output != nil {
		runErr = errors.Join(runErr, m.output.clearTab())
	}
	runErr = errors.Join(runErr, m.unicode.putBack(u.cfg.Out))
	if fm, ok := final.(*model); ok {
		m = fm
	}
	code := m.exitCode
	if m.putting != nil {
		code = agentdomain.ExitInterrupted
		m.putting.finish(u.forcing)
	}
	close(watchDone)
	close(u.done)
	if !m.keyFieldOpen() {
		m.late = append(m.late, left...)
	}
	if m.run != nil {
		m.run.cancel()
		code = agentdomain.ExitInterrupted
		if !waitFor(m.run.done, shutdownGrace) {
			u.cfg.Kill()
			waitFor(m.run.done, shutdownGrace)
		}
	}
	var closeErr error
	if o := m.opening; o != nil {
		o.cancel()
		if o.begun && waitFor(o.done, u.cfg.OpeningGrace) && o.result != nil {
			closeErr = closeSession(*o.result)
		}
	}
	keepErr := m.keepUnsent()
	if u.cfg.Shells != nil {
		u.cfg.Shells.StopAll()
	}
	closeErr = errors.Join(closeErr, closeSession(m.session))
	if closeErr != nil {
		closeErr = fmt.Errorf("close the session journal: %w", closeErr)
	}
	u.last, u.origin = m.session.Info.ID, m.forkedFrom
	if u.forced.Load() && errors.Is(runErr, tea.ErrProgramKilled) {
		return agentdomain.ExitInterrupted, errors.Join(keepErr, closeErr)
	}
	if runErr != nil {
		runErr = fmt.Errorf("terminal UI: %w", runErr)
	}
	if err := errors.Join(runErr, keepErr, closeErr); err != nil {
		if code == agentdomain.ExitSuccess {
			code = agentdomain.ExitError
		}
		return code, err
	}
	return code, nil
}

func (u *UI) LastSession() (id, forkedFrom string) {
	return u.last, u.origin
}

func (u *UI) Done() <-chan struct{} {
	return u.done
}

func (u *UI) ForceQuit() {
	u.mu.Lock()
	p := u.program
	u.typed.release()
	u.mu.Unlock()
	if !u.forced.Swap(true) {
		close(u.forcing)
	}
	if p != nil {
		p.Kill()
	}
}

func (u *UI) send(msg tea.Msg) error {
	u.mu.Lock()
	p := u.program
	u.mu.Unlock()
	if p == nil {
		return errClosed
	}
	select {
	case <-u.done:
		return errClosed
	default:
	}
	p.Send(msg)
	return nil
}

func waitFor(done <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

func programEnviron() []string {
	env := os.Environ()
	if os.Getenv("NO_COLOR") == "" {
		return env
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "NO_COLOR=") {
			out = append(out, kv)
		}
	}
	return append(out, "NO_COLOR=1")
}
