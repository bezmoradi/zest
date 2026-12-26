package main

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	usage          = "usage: zest-acp-client SCRIPT [ZEST-ARGUMENT...]"
	maxLineBytes   = 64 << 20
	maxStderrBytes = 256 << 10
	defaultWithin  = 30 * time.Second
	exitWithin     = 20 * time.Second
	filePoll       = 20 * time.Millisecond
	exitUsage      = 64
	jsonrpcVersion = "2.0"
	cancelMethod   = "$/cancel_request"
	permission     = "session/request_permission"
)

type script struct {
	Steps        []step `json:"steps"`
	StderrUnread bool   `json:"stderr_unread,omitzero"`
	StderrClosed bool   `json:"stderr_closed,omitzero"`
}

type step struct {
	Send     jsontext.Value    `json:"send,omitzero"`
	Raw      *string           `json:"raw,omitzero"`
	Wait     map[string]any    `json:"wait,omitzero"`
	Answer   map[string]any    `json:"answer,omitzero"`
	Choose   string            `json:"choose,omitzero"`
	As       string            `json:"as,omitzero"`
	After    string            `json:"after,omitzero"`
	Save     map[string]string `json:"save,omitzero"`
	WithinMS int               `json:"within_ms,omitzero"`
	SleepMS  int               `json:"sleep_ms,omitzero"`
	Close    bool              `json:"close,omitzero"`
	Signal   string            `json:"signal,omitzero"`
	Stop     bool              `json:"stop_reading,omitzero"`
	Exists   string            `json:"exists,omitzero"`
	Holds    string            `json:"holds,omitzero"`
	Said     string            `json:"stderr_holds,omitzero"`
	Times    int               `json:"times,omitzero"`
	Create   string            `json:"create,omitzero"`
}

type report struct {
	Messages   []any          `json:"messages"`
	Unparsed   []string       `json:"unparsed"`
	Got        map[string]any `json:"got"`
	Vars       map[string]any `json:"vars"`
	ExitCode   int            `json:"exit_code"`
	Stderr     string         `json:"stderr"`
	Error      string         `json:"error,omitzero"`
	FailedStep int            `json:"failed_step,omitzero"`
}

type client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *tail

	writeMu sync.Mutex
	closed  bool

	mu       sync.Mutex
	changed  *sync.Cond
	messages []any
	used     []bool
	answered map[string]bool
	unparsed []string
	readErr  error
	done     bool
	marks    map[string]int
	paused   chan struct{}
}

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.add(p)
	return len(p), nil
}

func (t *tail) notef(format string, args ...any) {
	t.add(fmt.Appendf(nil, format, args...))
}

func (t *tail) add(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - maxStderrBytes; over > 0 {
		t.buf = t.buf[over:]
	}
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func (t *tail) await(text string, within time.Duration) error {
	for deadline := time.Now().Add(within); !strings.Contains(t.String(), text); time.Sleep(filePoll) {
		if !time.Now().Before(deadline) {
			return fmt.Errorf("zest's stderr didn't hold %q within %s", text, within)
		}
	}
	return nil
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		return exitUsage
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-acp-client: reading the script: %v\n", err)
		return exitUsage
	}
	var sc script
	if err := json.Unmarshal(data, &sc, json.RejectUnknownMembers(true)); err != nil {
		fmt.Fprintf(os.Stderr, "zest-acp-client: the script isn't valid: %v\n", err)
		return exitUsage
	}
	c, err := start(args[1:], sc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-acp-client: starting zest: %v\n", err)
		return 1
	}
	rep := report{Got: map[string]any{}, Vars: map[string]any{}}
	for i, s := range sc.Steps {
		if err := c.play(s, &rep); err != nil {
			rep.Error = err.Error()
			rep.FailedStep = i + 1
			break
		}
	}
	rep.ExitCode = c.finish()
	c.mu.Lock()
	rep.Messages = append([]any{}, c.messages...)
	rep.Unparsed = append([]string{}, c.unparsed...)
	if c.readErr != nil && rep.Error == "" {
		rep.Error = "reading zest's stdout: " + c.readErr.Error()
	}
	c.mu.Unlock()
	rep.Stderr = c.stderr.String()
	out, err := json.Marshal(rep)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-acp-client: writing the report: %v\n", err)
		return 1
	}
	if _, err := os.Stdout.Write(append(out, '\n')); err != nil {
		return 1
	}
	return 0
}

func start(args []string, sc script) (*client, error) {
	cmd := exec.Command("zest", args...)
	if sc.StderrUnread {
		cmd = exec.Command("zest-mcp-fake", append([]string{"unread-stderr", "zest"}, args...)...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c := &client{cmd: cmd, stdin: stdin, stderr: &tail{}, answered: map[string]bool{}, marks: map[string]int{}}
	c.changed = sync.NewCond(&c.mu)
	cmd.Stderr = c.stderr
	var unread *os.File
	if sc.StderrClosed {
		if unread, cmd.Stderr, err = os.Pipe(); err != nil {
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if unread != nil {
		if err := unread.Close(); err != nil {
			return nil, err
		}
	}
	go c.read(stdout)
	return c, nil
}

func (c *client) read(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	for scanner.Scan() {
		c.mu.Lock()
		paused := c.paused
		c.mu.Unlock()
		if paused != nil {
			<-paused
		}
		line := scanner.Text()
		var msg any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			c.mu.Lock()
			c.unparsed = append(c.unparsed, line)
			c.changed.Broadcast()
			c.mu.Unlock()
			continue
		}
		c.receive(msg)
	}
	c.mu.Lock()
	c.readErr = scanner.Err()
	c.done = true
	c.changed.Broadcast()
	c.mu.Unlock()
}

func (c *client) receive(msg any) {
	c.mu.Lock()
	c.messages = append(c.messages, msg)
	c.used = append(c.used, false)
	var reply any
	if m, ok := msg.(map[string]any); ok && m["method"] == cancelMethod {
		reply = c.cancelled(m)
	}
	c.changed.Broadcast()
	c.mu.Unlock()
	if reply != nil {
		c.writeQuietly(reply)
	}
}

func (c *client) cancelled(m map[string]any) any {
	params, ok := m["params"].(map[string]any)
	if !ok {
		return nil
	}
	id, ok := params["requestId"]
	if !ok {
		return nil
	}
	key := idKey(id)
	for _, earlier := range c.messages {
		req, ok := earlier.(map[string]any)
		if !ok || req["method"] != permission || idKey(req["id"]) != key || c.answered[key] {
			continue
		}
		c.answered[key] = true
		return map[string]any{"jsonrpc": jsonrpcVersion, "id": req["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}}
	}
	return nil
}

func idKey(id any) string {
	out, err := json.Marshal(id)
	if err != nil {
		return ""
	}
	return string(out)
}

func (c *client) play(s step, rep *report) error {
	switch {
	case len(s.Send) > 0:
		var msg any
		if err := json.Unmarshal(s.Send, &msg); err != nil {
			return fmt.Errorf("send: %w", err)
		}
		return c.write(substitute(msg, rep.Vars))
	case s.Raw != nil:
		return c.writeLine([]byte(*s.Raw))
	case s.Wait != nil:
		msg, err := c.await(s, false, rep.Vars)
		if err != nil {
			return err
		}
		return keep(s, msg, rep)
	case s.Answer != nil:
		msg, err := c.await(s, true, rep.Vars)
		if err != nil {
			return err
		}
		if err := keep(s, msg, rep); err != nil {
			return err
		}
		return c.answer(msg, s.Choose)
	case s.SleepMS > 0:
		time.Sleep(time.Duration(s.SleepMS) * time.Millisecond)
		return nil
	case s.Exists != "":
		return awaitFile(s.Exists, s.Holds, max(s.Times, 1), s.within())
	case s.Said != "":
		return c.stderr.await(s.Said, s.within())
	case s.Create != "":
		if err := os.WriteFile(s.Create, nil, 0o600); err != nil {
			return fmt.Errorf("create: %w", err)
		}
		return nil
	case s.Close:
		return c.closeStdin()
	case s.Signal != "":
		return c.signal(s.Signal)
	case s.Stop:
		c.mu.Lock()
		c.paused = make(chan struct{})
		c.mu.Unlock()
		return nil
	}
	return errors.New("the step does nothing")
}

func (s step) within() time.Duration {
	if s.WithinMS > 0 {
		return time.Duration(s.WithinMS) * time.Millisecond
	}
	return defaultWithin
}

func awaitFile(path, text string, times int, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		data, err := os.ReadFile(path)
		switch {
		case err == nil && strings.Count(string(data), text) >= times:
			return nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("exists: %w", err)
		case !time.Now().Before(deadline) && err != nil:
			return fmt.Errorf("exists: %s didn't appear within %s", filepath.Base(path), within)
		case !time.Now().Before(deadline):
			return fmt.Errorf("exists: %s didn't hold %q %d times within %s", filepath.Base(path), text, times, within)
		}
		time.Sleep(filePoll)
	}
}

func keep(s step, msg map[string]any, rep *report) error {
	if s.As != "" {
		rep.Got[s.As] = msg
	}
	for name, path := range s.Save {
		value, ok := lookup(msg, path)
		if !ok {
			return fmt.Errorf("save %s: the message has no %s", name, path)
		}
		rep.Vars[name] = value
	}
	return nil
}

func (c *client) await(s step, request bool, vars map[string]any) (map[string]any, error) {
	match := s.Wait
	if request {
		match = s.Answer
	}
	match = substituteMap(match, vars)
	within := s.within()
	deadline := time.Now().Add(within)
	timer := time.AfterFunc(within, func() {
		c.mu.Lock()
		c.changed.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	from := 0
	if s.After != "" {
		mark, ok := c.marks[s.After]
		if !ok {
			return nil, fmt.Errorf("after: no earlier step is named %s", s.After)
		}
		from = mark + 1
	}
	for {
		for i := from; i < len(c.messages); i++ {
			m, ok := c.messages[i].(map[string]any)
			if !ok || c.used[i] || !matches(m, match) {
				continue
			}
			if request && (m["method"] == nil || m["id"] == nil || c.answered[idKey(m["id"])]) {
				continue
			}
			c.used[i] = true
			if s.As != "" {
				c.marks[s.As] = i
			}
			return m, nil
		}
		if c.done {
			return nil, fmt.Errorf("zest closed its stdout before a message matched %s", describe(match))
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("no message matched %s within %s", describe(match), within)
		}
		c.changed.Wait()
	}
}

func describe(match map[string]any) string {
	out, err := json.Marshal(match)
	if err != nil {
		return "the step's match"
	}
	return string(out)
}

func matches(m map[string]any, match map[string]any) bool {
	for path, want := range match {
		got, ok := lookup(m, path)
		if !ok || !reflect.DeepEqual(got, want) {
			return false
		}
	}
	return true
}

func lookup(v any, path string) (any, bool) {
	for part := range strings.SplitSeq(path, ".") {
		switch node := v.(type) {
		case map[string]any:
			next, ok := node[part]
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(node) {
				return nil, false
			}
			v = node[i]
		default:
			return nil, false
		}
	}
	return v, true
}

func substituteMap(m, vars map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, item := range m {
		out[k] = substitute(item, vars)
	}
	return out
}

func substitute(v any, vars map[string]any) any {
	switch node := v.(type) {
	case map[string]any:
		return substituteMap(node, vars)
	case []any:
		out := make([]any, len(node))
		for i, item := range node {
			out[i] = substitute(item, vars)
		}
		return out
	case string:
		for name, value := range vars {
			ref := "{{" + name + "}}"
			if node == ref {
				return value
			}
			if strings.Contains(node, ref) {
				node = strings.ReplaceAll(node, ref, fmt.Sprint(value))
			}
		}
		return node
	}
	return v
}

func (c *client) answer(req map[string]any, choose string) error {
	c.mu.Lock()
	c.answered[idKey(req["id"])] = true
	c.mu.Unlock()
	if choose == "hold" {
		return nil
	}
	if choose == "error" {
		return c.write(map[string]any{"jsonrpc": jsonrpcVersion, "id": req["id"], "error": map[string]any{"code": -32000, "message": "the editor broke"}})
	}
	if choose == "cancelled" {
		return c.write(map[string]any{"jsonrpc": jsonrpcVersion, "id": req["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}})
	}
	options, ok := lookup(req, "params.options")
	list, isList := options.([]any)
	if !ok || !isList {
		return errors.New("answer: the request has no params.options list")
	}
	for _, o := range list {
		option, ok := o.(map[string]any)
		if ok && (option["kind"] == choose || option["optionId"] == choose) {
			return c.write(map[string]any{"jsonrpc": jsonrpcVersion, "id": req["id"], "result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option["optionId"]}}})
		}
	}
	return fmt.Errorf("answer: the request offers no option of kind or ID %s", choose)
}

func (c *client) write(msg any) error {
	line, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encoding a message: %w", err)
	}
	return c.writeLine(line)
}

func (c *client) writeQuietly(msg any) {
	if err := c.write(msg); err != nil {
		c.stderr.notef("zest-acp-client: answering a cancelled request: %v\n", err)
	}
}

func (c *client) writeLine(line []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return errors.New("zest's stdin is already closed")
	}
	if _, err := c.stdin.Write(append(slices.Clone(line), '\n')); err != nil {
		return fmt.Errorf("writing to zest: %w", err)
	}
	return nil
}

func (c *client) closeStdin() error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.stdin.Close()
}

func (c *client) signal(name string) error {
	signals := map[string]syscall.Signal{"TERM": syscall.SIGTERM, "INT": syscall.SIGINT}
	sig, ok := signals[name]
	if !ok {
		return fmt.Errorf("signal: %s isn't TERM or INT", name)
	}
	return c.cmd.Process.Signal(sig)
}

func (c *client) finish() int {
	if err := c.closeStdin(); err != nil {
		c.stderr.notef("zest-acp-client: closing zest's stdin: %v\n", err)
	}
	c.mu.Lock()
	paused := c.paused
	c.mu.Unlock()
	if paused != nil {
		return c.finishPaused(paused)
	}
	if c.readDone(exitWithin) {
		return exitCode(c.cmd.Wait())
	}
	if err := c.cmd.Process.Kill(); err != nil {
		c.stderr.notef("zest-acp-client: killing zest: %v\n", err)
	}
	c.readDone(exitWithin)
	if err := c.cmd.Wait(); err != nil {
		c.stderr.notef("zest-acp-client: zest was killed after %s: %v\n", exitWithin, err)
	}
	return -1
}

func (c *client) finishPaused(paused chan struct{}) int {
	exited := make(chan int, 1)
	go func() {
		state, err := c.cmd.Process.Wait()
		if err != nil {
			c.stderr.notef("zest-acp-client: waiting for zest: %v\n", err)
			exited <- -1
			return
		}
		exited <- state.ExitCode()
	}()
	timer := time.NewTimer(exitWithin)
	defer timer.Stop()
	select {
	case code := <-exited:
		close(paused)
		return code
	case <-timer.C:
	}
	if err := c.cmd.Process.Kill(); err != nil {
		c.stderr.notef("zest-acp-client: killing zest: %v\n", err)
	}
	<-exited
	close(paused)
	c.stderr.notef("zest-acp-client: zest didn't exit within %s of its stdin closing while its stdout went unread, so it was killed\n", exitWithin)
	return -1
}

func (c *client) readDone(within time.Duration) bool {
	timer := time.AfterFunc(within, func() {
		c.mu.Lock()
		c.changed.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	deadline := time.Now().Add(within)
	c.mu.Lock()
	defer c.mu.Unlock()
	for !c.done && time.Now().Before(deadline) {
		c.changed.Wait()
	}
	return c.done
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode()
	}
	return -1
}
