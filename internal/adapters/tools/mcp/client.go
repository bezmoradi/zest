package mcp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Separator        = "__"
	MaxToolNameBytes = 64
	maxToolPages     = 50
	maxTools         = 500
	exitWait         = 5 * time.Second
	outputWait       = 2 * time.Second
	leftoverGrace    = 2 * time.Second
	LongestStop      = 2*exitWait + outputWait + leftoverGrace
)

type Server struct {
	Name         string
	Command      string
	Args         []string
	Dir          string
	Env          []string
	URL          string
	Headers      []Header
	ClientID     string
	Issuer       string
	Tools        conversation.ToolChoice
	StartTimeout time.Duration
	CallTimeout  time.Duration
	Editor       bool
	Problem      error
}

type Header struct {
	Name  string
	Value string
	Key   string
	From  conversation.KeyHeader
}

func (s Server) keyHeaders() []conversation.KeyHeader {
	var named []conversation.KeyHeader
	for _, h := range s.Headers {
		if h.From.Variable != "" {
			named = append(named, h.From)
		}
	}
	return named
}

type KeyError struct {
	Problem string
}

func (e *KeyError) Error() string {
	return e.Problem
}

type Config struct {
	Servers        []Server
	Env            []string
	Tokens         *TokenFile
	Sanitizer      contracts.Sanitizer
	MaxOutputBytes int
	Secrets        func() []string
	Escapes        hide.Escapes
	Version        string
	Tracer         contracts.Tracer
	Started        func(position int, server string, kill func() error) Watch
	Changed        func(server string)
	Life           Life
}

type Life int

const (
	LifeOfZest Life = iota
	LifeOfSession
	LifeOfRun
)

type Watch struct {
	Stopping func()
	Gone     func()
}

func (c Config) hiding(secrets func() []string) hide.Keys {
	return hide.Keys{Secrets: secrets, Mark: domain.HiddenKey, Escapes: c.Escapes}
}

func (c Config) OffFor() string {
	return c.Life.OffFor()
}

func (l Life) OffFor() string {
	switch l {
	case LifeOfSession:
		return "for this session"
	case LifeOfRun:
		return "for this run"
	}
	return "until `/reload` or `/new`"
}

func (l Life) OffAfter(err error) string {
	if _, needsNewStart := errors.AsType[*KeyError](err); needsNewStart && l == LifeOfZest {
		return ""
	}
	return " " + l.OffFor()
}

type State struct {
	Server  Server
	Tools   []*Tool
	Skipped []string
	Err     error
	StopErr error
}

type Client struct {
	cfg    Config
	http   *http.Client
	mu     sync.Mutex
	states []State
	conns  []*conn
}

type conn struct {
	server      string
	private     *private
	session     *sdk.ClientSession
	link        *link
	group       *group
	stopHearing context.CancelFunc
	once        sync.Once
	err         error
}

func Connect(ctx context.Context, cfg Config) *Client {
	c := &Client{cfg: cfg, http: newHTTPClient(), states: make([]State, len(cfg.Servers))}
	var wg sync.WaitGroup
	var stops []func() bool
	for i, server := range cfg.Servers {
		wg.Go(func() {
			connected, state := c.connect(ctx, i, server)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.states[i] = state
			if connected != nil {
				c.conns = append(c.conns, connected)
				stops = append(stops, context.AfterFunc(ctx, func() { connected.stop(ctx) }))
			}
		})
	}
	wg.Wait()
	for _, release := range stops {
		release()
	}
	return c
}

func (c *Client) States() []State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]State(nil), c.states...)
}

func (c *Client) NotStopped() error {
	var errs []error
	for _, state := range c.States() {
		errs = append(errs, state.StopErr)
	}
	return errors.Join(errs...)
}

func (c *Client) Broken() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.conns, func(cn *conn) bool { return cn.link.broken.Load() })
}

func (c *Client) List(ctx context.Context, server Server, maxOutputBytes int) (State, error) {
	c.mu.Lock()
	i := slices.IndexFunc(c.conns, func(cn *conn) bool { return cn.server == server.Name })
	if i < 0 {
		c.mu.Unlock()
		return State{}, fmt.Errorf("the MCP server %s isn't connected", server.Name)
	}
	connected := c.conns[i]
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, server.StartTimeout)
	defer cancel()
	cfg := c.cfg
	cfg.MaxOutputBytes = maxOutputBytes
	tools, skipped, err := listTools(ctx, cfg, server, connected.link)
	if err != nil {
		return State{}, plainError{err: err, private: connected.private}
	}
	return State{Server: server, Tools: tools, Skipped: skipped}, nil
}

func (c *Client) Close(ctx context.Context) error {
	c.mu.Lock()
	conns := c.conns
	c.conns = nil
	c.mu.Unlock()
	errs := make([]error, len(conns))
	var wg sync.WaitGroup
	for i, cn := range conns {
		wg.Go(func() { errs[i] = cn.close(ctx) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (cn *conn) close(ctx context.Context) error {
	cn.stop(ctx)
	return cn.err
}

func (cn *conn) stop(ctx context.Context) {
	cn.once.Do(func() { cn.err = cn.end(ctx) })
}

func (cn *conn) end(ctx context.Context) error {
	if cn.stopHearing != nil {
		cn.stopHearing()
	}
	if cn.group == nil {
		return cn.closeSession()
	}
	cn.group.watch.Stopping()
	release := context.AfterFunc(ctx, cn.group.stop)
	defer release()
	return errors.Join(cn.closeSession(), cn.group.ended())
}

func (cn *conn) closeSession() error {
	if err := closeError(cn.session.Close()); err != nil {
		return fmt.Errorf("ending its session: %w", plainError{err: err, private: cn.private})
	}
	return nil
}

func closeError(err error) error {
	if errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	if _, exited := errors.AsType[*exec.ExitError](err); exited {
		return nil
	}
	return err
}

func (c *Client) connect(ctx context.Context, position int, server Server) (*conn, State) {
	state := State{Server: server}
	asked, renewing := withRenewal(ctx)
	ctx, sending := withDelivery(asked)
	start, cancel := context.WithTimeout(ctx, server.StartTimeout)
	defer cancel()
	if server.Problem != nil {
		state.Err = server.Problem
		return nil, state
	}
	private := &private{keys: c.cfg.hiding(func() []string { return domain.KeysInProse(c.cfg.Secrets()) })}
	private.addKeys(server.Headers)
	transport, stderr, cmd, err := c.transport(server, private)
	if err != nil {
		state.Err = err
		return nil, state
	}
	stray := &straySink{}
	release := func() bool { return true }
	var started *group
	if server.Command != "" {
		transport = &watchedTransport{inner: transport, stray: stray, started: func(closeConn func() error) *group {
			started = newGroup(cmd.Process, func() error {
				defer stderr.end()
				return closeConn()
			})
			started.register(func() Watch { return c.cfg.Started(position, server.Name, started.kill) })
			release = context.AfterFunc(start, func() {
				started.watch.Stopping()
				started.stop()
			})
			return started
		}}
	}
	remote, addressed := transport.(*sdk.StreamableClientTransport)
	if c.cfg.Tracer != nil {
		transport = &tracedTransport{inner: transport, server: server.Name, private: private, tracer: c.cfg.Tracer}
	}
	changes := &toolChanges{server: server.Name, tell: c.cfg.Changed}
	client := sdk.NewClient(&sdk.Implementation{Name: "zest", Version: c.cfg.Version}, changes.options())
	session, err := client.Connect(start, transport, nil)
	release()
	if err != nil {
		state.Err = startError(start, server, private, renewing, sending, err, stderr, stray)
		if started != nil {
			started.watch.Stopping()
			state.StopErr = started.ended()
		}
		return nil, state
	}
	connected := &conn{server: server.Name, private: private, session: session, group: started, link: &link{session: session, private: private, stray: stray}}
	state.Tools, state.Skipped, err = listTools(start, c.cfg, server, connected.link)
	if err != nil {
		stopErr := connected.close(start)
		return nil, State{Server: server, Err: startError(start, server, private, renewing, sending, err, stderr, stray), StopErr: stopErr}
	}
	changes.listed.Store(true)
	if addressed && changes.tell != nil && reportsChanges(session) {
		connected.stopHearing = c.hearChanges(server, remote.HTTPClient, connected, changes)
	}
	if started != nil {
		started.serving.Store(true)
	}
	return connected, state
}

func startError(ctx context.Context, server Server, private *private, renewing *renewal, sending *delivery, err error, stderr *stderrWatch, stray *straySink) error {
	if signIn, ok := errors.AsType[*SignInError](err); ok {
		return signIn
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		err = errors.New("it was stopped while it started")
	case stray.printed():
		err = errors.New(straysOnStdout)
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && renewing.stopped():
		err = fmt.Errorf("it didn't finish starting within %s: its sign-in couldn't be renewed by then%s", domain.FormatDuration(server.StartTimeout), renewing.proxy.clause())
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && sending.proxy.clause() != "":
		err = fmt.Errorf("it didn't finish starting within %s%s", domain.FormatDuration(server.StartTimeout), sending.proxy.clause())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		err = fmt.Errorf("it didn't finish starting within %s; start_timeout_seconds in its config entry gives it longer", domain.FormatDuration(server.StartTimeout))
	case folderMissing(server.Dir):
		err = fmt.Errorf("it failed to start: its folder %s doesn't exist", server.Dir)
	case server.Command != "" && (errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)):
		err = fmt.Errorf("it failed to start: its program %s wasn't found", server.Command)
	case server.Command != "" && errors.Is(err, fs.ErrPermission):
		err = fmt.Errorf("it failed to start: its program %s isn't allowed to run", server.Command)
	case closed(err):
		err = errors.New("it closed the connection before it finished starting")
		if server.Command != "" && stderr.lastLine() == "" {
			err = fmt.Errorf("%w; run its command yourself to see why", err)
		}
	default:
		err = errors.New("it failed to start: " + plain(err, private))
	}
	if last := stderr.lastLine(); last != "" {
		err = fmt.Errorf("%w; its last error output: %s", err, last)
	}
	return err
}

func folderMissing(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

func (c *Client) transport(server Server, private *private) (sdk.Transport, *stderrWatch, *exec.Cmd, error) {
	stderr := newStderrWatch(server.Name, private.keys, c.cfg.Tracer)
	if server.URL != "" {
		client, err := c.clientFor(server, private)
		if err != nil {
			return nil, stderr, nil, err
		}
		return &sdk.StreamableClientTransport{
			Endpoint:             server.URL,
			HTTPClient:           client,
			OAuthHandler:         &storedSignIn{server: server},
			DisableStandaloneSSE: true,
		}, stderr, nil, nil
	}
	dir := server.Dir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, stderr, nil, fmt.Errorf("finding your home folder, which it starts in: %w", err)
		}
		dir = home
	}
	cmd := exec.Command(server.Command, server.Args...)
	cmd.Dir = dir
	cmd.Env = append(append(slices.Clone(c.cfg.Env), "PWD="+dir), server.Env...)
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = outputWait
	return &sdk.CommandTransport{Command: cmd, TerminateDuration: exitWait}, stderr, cmd, nil
}

func listTools(ctx context.Context, cfg Config, server Server, l *link) ([]*Tool, []string, error) {
	var tools []*Tool
	var left leftOut
	seen := map[string]bool{}
	offered := map[string]bool{}
	cursor := ""
	for range maxToolPages {
		page, err := l.session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, nil, fmt.Errorf("listing its tools: %w", err)
		}
		for _, t := range page.Tools {
			if t == nil {
				continue
			}
			offered[t.Name] = true
			if !server.Tools.Offers(t.Name) {
				continue
			}
			tool, problem := newTool(cfg, server, l, t)
			if problem == "" && seen[tool.name] {
				problem = "it has two tools of that name"
			}
			if problem == "" && len(tools) == maxTools {
				problem = fmt.Sprintf("Zest takes at most %d tools from one server", maxTools)
			}
			if problem != "" {
				left.add(cfg.Sanitizer.Sanitize(fmt.Sprintf("%q", shortName(l.private.hide(t.Name)))), problem)
				continue
			}
			seen[tool.name] = true
			tools = append(tools, tool)
		}
		if page.NextCursor == "" {
			return tools, append(left.notices(), unoffered(server.Tools, offered)...), nil
		}
		cursor = page.NextCursor
	}
	return tools, append(left.notices(), fmt.Sprintf("left out the tools after the first %d pages of its list", maxToolPages)), nil
}

const (
	shownToolName     = 128
	shownLeftOutNames = 3
)

type leftOut struct {
	problems []string
	names    map[string][]string
}

func (l *leftOut) add(quoted, problem string) {
	if l.names == nil {
		l.names = map[string][]string{}
	}
	if _, ok := l.names[problem]; !ok {
		l.problems = append(l.problems, problem)
	}
	l.names[problem] = append(l.names[problem], quoted)
}

func (l *leftOut) notices() []string {
	var out []string
	for _, problem := range l.problems {
		names := l.names[problem]
		if len(names) == 1 {
			out = append(out, fmt.Sprintf("left out its tool %s: %s", names[0], problem))
			continue
		}
		out = append(out, fmt.Sprintf("left out %d tools: %s: %s", len(names), problem, domain.FirstNamed(names, shownLeftOutNames)))
	}
	return out
}

func shortName(name string) string {
	runes := []rune(name)
	if len(runes) <= shownToolName {
		return name
	}
	return string(runes[:shownToolName]) + "…"
}

func unoffered(choice conversation.ToolChoice, offered map[string]bool) []string {
	list, named := "tools", choice.Only
	if len(choice.Except) > 0 {
		list, named = "exclude_tools", choice.Except
	}
	var out []string
	for _, name := range named {
		if !offered[name] {
			out = append(out, fmt.Sprintf("its %s list names %q, which the server doesn't offer", list, name))
		}
	}
	return out
}

func ToolName(server, tool string) (string, string) {
	name := server + Separator + tool
	switch {
	case !permission.ValidToolName(tool):
		return name, "a tool name may hold only letters, digits, _ and -"
	case len(name) > MaxToolNameBytes:
		return name, fmt.Sprintf("%s%s<tool> would be longer than the %d characters a tool name may have", server, Separator, MaxToolNameBytes)
	}
	return name, ""
}
