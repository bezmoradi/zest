package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bezmoradi/zest/internal/adapters/procgroup"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	Separator        = "__"
	MaxToolNameBytes = 64
	maxToolPages     = 50
	maxTools         = 500
	stderrTailBytes  = 4096
	exitWait         = 5 * time.Second
	outputWait       = 2 * time.Second
	leftoverGrace    = 2 * time.Second
	leftoverPoll     = 50 * time.Millisecond
	LongestStop      = 2*exitWait + outputWait + leftoverGrace
)

var apiToolName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Server struct {
	Name         string
	Command      string
	Args         []string
	Dir          string
	Env          []string
	URL          string
	Headers      []Header
	ClientID     string
	Tools        []string
	StartTimeout time.Duration
	CallTimeout  time.Duration
	Editor       bool
}

type Header struct {
	Name  string
	Value string
}

type Config struct {
	Servers        []Server
	Env            []string
	Tokens         *TokenFile
	Sanitizer      contracts.Sanitizer
	MaxOutputBytes int
	Secrets        []string
	Version        string
	Tracer         contracts.Tracer
	Started        func(position int, server string, kill func() error) Watch
	PerSession     bool
}

type Watch struct {
	Stopping func()
	Gone     func()
}

func (c Config) OffFor() string {
	if c.PerSession {
		return "for this session"
	}
	return "until you start Zest again"
}

func (c *Client) OffFor() string {
	return c.cfg.OffFor()
}

type State struct {
	Server  Server
	Tools   []*Tool
	Skipped []string
	Err     error
}

type Client struct {
	cfg    Config
	http   *http.Client
	mu     sync.Mutex
	states []State
	conns  []*conn
}

type conn struct {
	session *sdk.ClientSession
	group   *group
	once    sync.Once
	err     error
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
	if cn.group == nil {
		return closeError(cn.session.Close())
	}
	cn.group.watch.Stopping()
	defer cn.group.watch.Gone()
	stopped := make(chan error, 1)
	release := context.AfterFunc(ctx, func() { stopped <- cn.group.stopLeftovers() })
	err := closeError(cn.session.Close())
	if !release() {
		return errors.Join(err, <-stopped)
	}
	return errors.Join(err, cn.group.stopLeftovers())
}

type group struct {
	pgid  int
	watch Watch
}

func (g *group) stopLeftovers() error {
	if err := procgroup.Terminate(g.pgid); err != nil {
		return g.stopError(err)
	}
	for deadline := time.Now().Add(leftoverGrace); time.Now().Before(deadline); time.Sleep(leftoverPoll) {
		alive, err := procgroup.Alive(g.pgid)
		if err != nil {
			return g.stopError(err)
		}
		if !alive {
			return nil
		}
	}
	return g.kill()
}

func (g *group) kill() error {
	if err := procgroup.Kill(g.pgid); err != nil {
		return g.stopError(err)
	}
	return nil
}

func (g *group) stopError(err error) error {
	return fmt.Errorf("stopping what the server left running in process group %d: %w", g.pgid, err)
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
	ctx, renewing := withRenewal(ctx)
	start, cancel := context.WithTimeout(ctx, server.StartTimeout)
	defer cancel()
	private := newPrivate(server, c.cfg.Sanitizer)
	transport, stderr, cmd, err := c.transport(server, private)
	if err != nil {
		state.Err = err
		return nil, state
	}
	stray := &straySink{}
	release := func() bool { return true }
	var started *group
	if server.Command != "" {
		transport = &watchedTransport{inner: transport, stray: stray, started: func() {
			started = &group{pgid: cmd.Process.Pid}
			started.watch = c.cfg.Started(position, server.Name, started.kill)
			release = context.AfterFunc(start, func() {
				started.watch.Stopping()
				stray.leave(started.stopLeftovers())
			})
		}}
	}
	if c.cfg.Tracer != nil {
		transport = &tracedTransport{inner: transport, server: server.Name, private: private, tracer: c.cfg.Tracer}
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "zest", Version: c.cfg.Version}, nil)
	session, err := client.Connect(start, transport, nil)
	release()
	if err != nil {
		state.Err = startError(start, server, private, renewing, err, stderr, stray)
		if started != nil {
			started.watch.Stopping()
			state.Err = errors.Join(state.Err, started.stopLeftovers())
			started.watch.Gone()
		}
		return nil, state
	}
	connected := &conn{session: session, group: started}
	state.Tools, state.Skipped, err = c.listTools(start, server, &link{session: session, private: private, stray: stray})
	if err != nil {
		if cerr := connected.close(start); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing it: %w", cerr))
		}
		return nil, State{Server: server, Err: startError(start, server, private, renewing, err, stderr, stray)}
	}
	return connected, state
}

func startError(ctx context.Context, server Server, private *private, renewing *renewal, err error, stderr *tail, stray *straySink) error {
	if signIn, ok := errors.AsType[*SignInError](err); ok {
		return signIn
	}
	switch {
	case stray.printed():
		err = errors.New(straysOnStdout)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		err = fmt.Errorf("it didn't finish starting within %s; start_timeout_seconds in its config entry gives it longer", domain.FormatDuration(server.StartTimeout))
		if renewing.stopped() {
			err = fmt.Errorf("it didn't finish starting within %s: its sign-in couldn't be renewed by then", domain.FormatDuration(server.StartTimeout))
		}
	case folderMissing(server.Dir):
		err = fmt.Errorf("it failed to start: its folder %s doesn't exist", server.Dir)
	case server.Command != "" && (errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)):
		err = fmt.Errorf("it failed to start: its program %s wasn't found", server.Command)
	case server.Command != "" && errors.Is(err, fs.ErrPermission):
		err = fmt.Errorf("it failed to start: its program %s isn't allowed to run", server.Command)
	case closed(err):
		err = errors.New("it closed the connection before it finished starting")
	default:
		err = errors.New("it failed to start: " + plain(err, private))
	}
	if last := stderr.lastLine(); last != "" {
		err = fmt.Errorf("%w; its last error output: %s", err, last)
	}
	return errors.Join(err, stray.leftover())
}

func folderMissing(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

func (c *Client) transport(server Server, private *private) (sdk.Transport, *tail, *exec.Cmd, error) {
	stderr := &tail{}
	if server.URL != "" {
		client, err := c.clientFor(server, private)
		if err != nil {
			return nil, stderr, nil, err
		}
		return &sdk.StreamableClientTransport{
			Endpoint:             server.URL,
			HTTPClient:           client,
			OAuthHandler:         &storedSignIn{server: server.Name, editor: server.Editor},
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
	if c.cfg.Tracer != nil {
		cmd.Stderr = io.MultiWriter(stderr, &stderrLines{server: server.Name, tracer: c.cfg.Tracer})
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = outputWait
	return &sdk.CommandTransport{Command: cmd, TerminateDuration: exitWait}, stderr, cmd, nil
}

func (c *Client) listTools(ctx context.Context, server Server, l *link) ([]*Tool, []string, error) {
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
			if len(server.Tools) > 0 && !slices.Contains(server.Tools, t.Name) {
				continue
			}
			tool, problem := c.newTool(server, l, t)
			if problem == "" && seen[tool.name] {
				problem = "it has two tools of that name"
			}
			if problem == "" && len(tools) == maxTools {
				problem = fmt.Sprintf("Zest takes at most %d tools from one server", maxTools)
			}
			if problem != "" {
				left.add(c.cfg.Sanitizer.Sanitize(fmt.Sprintf("%q", shortName(l.private.hideCredentials(t.Name)))), problem)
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
		shown := strings.Join(names[:min(len(names), shownLeftOutNames)], ", ")
		if more := len(names) - shownLeftOutNames; more > 0 {
			shown += fmt.Sprintf(" and %d more", more)
		}
		out = append(out, fmt.Sprintf("left out %d tools: %s: %s", len(names), problem, shown))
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

func unoffered(listed []string, offered map[string]bool) []string {
	var out []string
	for _, name := range listed {
		if !offered[name] {
			out = append(out, fmt.Sprintf("its tools list names %q, which the server doesn't offer", name))
		}
	}
	return out
}

func ToolName(server, tool string) (string, string) {
	name := server + Separator + tool
	switch {
	case !apiToolName.MatchString(tool):
		return name, "a tool name may hold only letters, digits, _ and -"
	case len(name) > MaxToolNameBytes:
		return name, fmt.Sprintf("%s%s<tool> would be longer than the %d characters a tool name may have", server, Separator, MaxToolNameBytes)
	}
	return name, ""
}

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - stderrTailBytes; extra > 0 {
		t.buf = t.buf[extra:]
	}
	return len(p), nil
}

func (t *tail) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(string(bytes.TrimSpace(t.buf)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
