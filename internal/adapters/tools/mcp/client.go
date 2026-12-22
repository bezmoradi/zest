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

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	Separator        = "__"
	MaxToolNameBytes = 64
	maxToolPages     = 50
	maxTools         = 500
	stderrTailBytes  = 4096
	outputWait       = 2 * time.Second
	leftoverGrace    = 2 * time.Second
	leftoverPoll     = 50 * time.Millisecond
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
	PerSession     bool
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
	conns  []conn
}

type conn struct {
	session *sdk.ClientSession
	cmd     *exec.Cmd
}

func Connect(ctx context.Context, cfg Config) *Client {
	c := &Client{cfg: cfg, http: newHTTPClient(), states: make([]State, len(cfg.Servers))}
	var wg sync.WaitGroup
	for i, server := range cfg.Servers {
		wg.Go(func() {
			connected, state := c.connect(ctx, server)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.states[i] = state
			if connected.session != nil {
				c.conns = append(c.conns, connected)
			}
		})
	}
	wg.Wait()
	return c
}

func (c *Client) States() []State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]State(nil), c.states...)
}

func (c *Client) Close() error {
	c.mu.Lock()
	conns := c.conns
	c.conns = nil
	c.mu.Unlock()
	errs := make([]error, len(conns))
	var wg sync.WaitGroup
	for i, cn := range conns {
		wg.Go(func() { errs[i] = cn.close() })
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (cn conn) close() error {
	err := cn.session.Close()
	if !unexpectedClose(err) {
		err = nil
	}
	if cn.cmd == nil || cn.cmd.Process == nil {
		return err
	}
	return errors.Join(err, stopLeftovers(cn.cmd.Process.Pid))
}

func stopLeftovers(pgid int) error {
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		return leftoverError(pgid, err)
	}
	deadline := time.Now().Add(leftoverGrace)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err != nil {
			return leftoverError(pgid, err)
		}
		time.Sleep(leftoverPoll)
	}
	return leftoverError(pgid, syscall.Kill(-pgid, syscall.SIGKILL))
}

func leftoverError(pgid int, err error) error {
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return fmt.Errorf("stopping what the server left running in process group %d: %w", pgid, err)
}

func unexpectedClose(err error) bool {
	if err == nil || errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, exec.ErrWaitDelay) {
		return false
	}
	_, exited := errors.AsType[*exec.ExitError](err)
	return !exited
}

func (c *Client) connect(ctx context.Context, server Server) (conn, State) {
	state := State{Server: server}
	ctx, renewing := withRenewal(ctx)
	start, cancel := context.WithTimeout(ctx, server.StartTimeout)
	defer cancel()
	private := newPrivate(server, c.cfg.Sanitizer)
	transport, stderr, cmd, err := c.transport(server, private)
	if err != nil {
		state.Err = err
		return conn{}, state
	}
	stray := &straySink{}
	if server.Command != "" {
		transport = &watchedTransport{inner: transport, stray: stray}
		stopWaiting := context.AfterFunc(start, func() {
			if errors.Is(start.Err(), context.DeadlineExceeded) && cmd.Process != nil {
				stray.leave(stopLeftovers(cmd.Process.Pid))
			}
		})
		defer stopWaiting()
	}
	if c.cfg.Tracer != nil {
		transport = &tracedTransport{inner: transport, server: server.Name, private: private, tracer: c.cfg.Tracer}
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "zest", Version: c.cfg.Version}, nil)
	session, err := client.Connect(start, transport, nil)
	if err == nil {
		state.Tools, state.Skipped, err = c.listTools(start, server, &link{session: session, private: private, stray: stray})
		if err != nil {
			if cerr := (conn{session: session, cmd: cmd}).close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("closing it: %w", cerr))
			}
			return conn{}, State{Server: server, Err: startError(start, server, private, renewing, err, stderr, stray)}
		}
	}
	if err != nil {
		state.Err = startError(start, server, private, renewing, err, stderr, stray)
		if cmd != nil && cmd.Process != nil {
			state.Err = errors.Join(state.Err, stopLeftovers(cmd.Process.Pid))
		}
		return conn{}, state
	}
	return conn{session: session, cmd: cmd}, state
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
	return &sdk.CommandTransport{Command: cmd}, stderr, cmd, nil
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
