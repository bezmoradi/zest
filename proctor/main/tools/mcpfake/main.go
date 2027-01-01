package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	usage          = "usage: zest-mcp-fake stdio [--log FILE] [--start ok|exit|hang|garbage] [--tool FILE] [--child FILE] [--crash-on TOOL] [--leave-after TOOL] [--deaf-after-list] [--gate FIFO] [--goes-on until-term|until-killed] [--signal-parent NAME:MILLISECONDS,...] [--leaves-dying MILLISECONDS] [--bulk COUNT] [--bulk-bad COUNT] [--stderr BYTES] [--stderr-invalid] | http [--log FILE] [--addr HOST:PORT] [--life DURATION] [--open] [--status CODE] [--fail KIND] [--notified KIND] [--repeat] [--crash-on TOOL] [--answer-call HOW] [--list-fails] [--session] [--token-life SECONDS] [--token-text TEXT] [--tell-changes HOW [--next-stream HOW]] [--refresh-redirect] [--resource-query] [--bare-challenge] [--metadata PLACE:ANSWER,...] [--authorize-query QUERY] [--key NAME:VALUE] [--redirect-to ADDRESS] [--sign-in-at ORIGIN] [--any-resource] [--client-id ID [--client-secret SECRET]] | grpc | browse URL | expire TOKEN_FILE [SECONDS] | dying GROUP MILLISECONDS | successor GROUP START-FILE LOG | unread-stderr|unread-stdout PROGRAM [ARGUMENT...]"
	longestLife    = 4 * time.Minute
	maxLineBytes   = 4 << 20
	maxBodyBytes   = 1 << 20
	exitUsage      = 64
	exitRefused    = 3
	exitOutlived   = 4
	jsonrpcVersion = "2.0"
	tellStream     = "stream"
	streamWait     = 10 * time.Second
	tellAnswer     = "answer"
	streamFlood    = "flood"
	floodLines     = 512
	floodLineBytes = 64 << 10
	toolsChanged   = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`
	mcpPath        = "/mcp"
	resourcePath   = "/.well-known/oauth-protected-resource" + mcpPath
	decoyPath      = "/decoy-metadata"
	movedPath      = "/moved-metadata"
	movedHost      = "203.0.113.7"
	issuerPath     = "/.well-known/oauth-authorization-server"
	openidPath     = "/.well-known/openid-configuration"
	rootPath       = "/.well-known/oauth-protected-resource"
	withinPath     = "/mcp-within"

	overloadedCode     = -32005
	headerMismatchCode = -32020
	headerProtocol     = "2026-07-28"
	lastReplyWait      = 5 * time.Second

	callPage      = "page"
	callCutStream = "cut-stream"
	callDropAfter = "drop-after:"
	callOverload  = "overloaded"

	failRedirect     = "redirect"
	failRedirectPath = "redirect-path"
	failPage         = "page"
	failEchoAddress  = "echo-address"
	failNoResource   = "no-resource"
	failTokenEcho    = "token-echo"
	failTokenRefused = "token-refused"
	failRenewal      = "renewal-refused"
	failPageEcho     = "page-echo"
	failFirstCall    = "first-call-page"
	failIssuer       = "other-issuer"
	failLostHint     = "lost-hint"
	failBusyMetadata = "busy-metadata"
	failBusyOnce     = "busy-once"
	failDecoy        = "decoy-challenge"
	failMoved        = "moved-metadata"
	failStalled      = "renewal-stalled"
	failKeptAccess   = "kept-access"
	failWithin       = "redirect-within"
	failHeader       = "moved-header"
	failInward       = "inward-metadata"

	metadataDrop   = "drop"
	metadataOrigin = "origin"
	metadataOnce   = "-once"
	queriedPlace   = "-query"

	notifiedAccepted  = "accepted"
	notifiedNoContent = "no-content"
	notifiedEmpty     = "empty"
	notifiedText      = "text"

	maxSlowSeconds = 600
	maxHugeBytes   = 64 << 20
	goOnFor        = 30 * time.Second
	goOnEvery      = 200 * time.Millisecond
	dyingReady     = "ready\n"
	successorPoll  = 50 * time.Millisecond

	notedReplyBytes = 1 << 20
)

type message struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  string         `json:"method,omitzero"`
	Params  jsontext.Value `json:"params,omitzero"`
}

type callParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type caller struct {
	token    string
	repeated string
	headers  []string
	uri      string
	query    url.Values
}

type fake struct {
	tells      bool
	logPath    string
	toolPath   string
	crashOn    string
	leaveAfter string
	deaf       bool
	leaving    atomic.Bool
	bulk       int
	bulkBad    int
	goesOn     bool
	signals    string
	dying      int
	changes    int
	noResult   string
	speaks     string
	mu         sync.Mutex
}

func main() {
	endAfter(longestLife)
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return usageError()
	}
	switch args[0] {
	case "stdio":
		return serveStdio(args[1:])
	case "http":
		return serveHTTP(args[1:])
	case "grpc":
		return serveGRPC(args[1:])
	case "browse":
		return browse(args[1:])
	case "dying":
		return leaveDying(args[1:])
	case "dying-hold":
		return holdDying(args[1:])
	case "successor":
		return leaveSuccessor(args[1:])
	case "successor-hold":
		return holdSuccessor(args[1:])
	case "unread-stderr":
		return runUnread(os.Stderr, args[1:])
	case "unread-stdout":
		return runUnread(os.Stdout, args[1:])
	case "expire":
		return expire(args[1:])
	}
	return usageError()
}

func endAfter(life time.Duration) {
	time.AfterFunc(life, func() {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: stopped by itself after %s\n", life)
		os.Exit(exitOutlived)
	})
}

func usageError() int {
	fmt.Fprintln(os.Stderr, usage)
	return exitUsage
}

func (f *fake) note(format string, args ...any) {
	if f.logPath == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	file, err := os.OpenFile(f.logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: log: %v\n", err)
		return
	}
	if _, err := fmt.Fprintf(file, format+"\n", args...); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: log: %v\n", err)
	}
	if err := file.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: log: %v\n", err)
	}
}

func serveStdio(args []string) int {
	flags := flag.NewFlagSet("stdio", flag.ContinueOnError)
	logPath := flags.String("log", "", "append what happens to this file")
	start := flags.String("start", "ok", "ok, exit, hang or garbage")
	says := flags.String("says", "this is not JSON-RPC", "the line --start garbage prints on standard output")
	toolPath := flags.String("tool", "", "read one tool's definition from this file at each tools/list, a JSON object on one line sent byte for byte, in place of the built-in tool of its name or after the built-in tools")
	noise := flags.Int("stderr", 0, "write about this many bytes of 64-byte lines to stderr when it starts, at most 64 MiB")
	invalid := flags.Bool("stderr-invalid", false, "write one line to stderr when it starts that holds a byte that isn't valid UTF-8")
	crashOn := flags.String("crash-on", "", "exit at once, without answering, when this tool is called")
	leaveAfter := flags.String("leave-after", "", "exit right after answering a call of this tool")
	deaf := flags.Bool("deaf-after-list", false, "read nothing more from standard input after tools/list")
	childPath := flags.String("child", "", "start a child that keeps this server's stderr open, outlives it, and writes term-ended to this file when SIGTERM stops it")
	bulk := flags.Int("bulk", 0, "offer this many more tools, bulk_1 to bulk_N, after the built-in ones")
	gate := flags.String("gate", "", "answer nothing until this FIFO has been written to and closed")
	bulkBad := flags.Int("bulk-bad", 0, "offer this many more tools whose 200-character names hold a dot, which a tool name can't")
	goesOn := flags.String("goes-on", "", "keep running up to 30 seconds after its standard input closes, noting that it does: until-term stops at SIGTERM, until-killed ignores it")
	signals := flags.String("signal-parent", "", "send the parent these signals, each after its wait, such as INT:400,INT:400: with --start hang once it hangs, else once its standard input closed")
	dying := flags.Int("leaves-dying", 0, "with --start hang at once, else once its standard input closed, leave a process in its process group that has ended but isn't collected for this many milliseconds, and let the helper that holds it send the signals of --signal-parent")
	changes := flags.Int("changes", 0, "say this many times that the tools changed, right before the answer to each call, and once before the first tool list")
	noResult := flags.String("no-result", "", "answer this method, such as tools/call, with neither a result nor an error")
	speaks := flags.String("speaks", "", "answer initialize with this protocol version instead of the one asked for")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *changes < 0 || *bulk < 0 || *bulkBad < 0 || *dying < 0 {
		return usageError()
	}
	if _, err := parseSignals(*signals); err != nil || (*goesOn != "" && *goesOn != "until-term" && *goesOn != "until-killed") {
		return usageError()
	}
	f := &fake{logPath: *logPath, toolPath: *toolPath, crashOn: *crashOn, leaveAfter: *leaveAfter, deaf: *deaf, bulk: *bulk, bulkBad: *bulkBad, goesOn: *goesOn != "", signals: *signals, dying: *dying, changes: *changes, noResult: *noResult, speaks: *speaks}
	switch {
	case *goesOn == "until-killed":
		signal.Ignore(syscall.SIGTERM)
	case *goesOn == "until-term", *start == "hang":
		f.stopOnTerm()
	}
	f.note("started stdio %s", *start)
	if *noise < 0 || *noise > maxHugeBytes {
		return usageError()
	}
	if *noise > 0 {
		line := strings.Repeat("n", 60) + " ok\n"
		if _, err := io.WriteString(os.Stderr, strings.Repeat(line, *noise/len(line))); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
			return 1
		}
		f.note("wrote %d bytes to stderr", *noise/len(line)*len(line))
	}
	if *invalid {
		if _, err := io.WriteString(os.Stderr, "not utf-8 \xff here\n"); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
			return 1
		}
		f.note("wrote a line that isn't valid UTF-8 to stderr")
	}
	if *childPath != "" {
		child := exec.Command("/bin/sh", "-c", `trap 'echo term-ended > "$1"; exit 0' TERM; sleep 30 & wait`, "zest-mcp-fake-child", *childPath)
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: child: %v\n", err)
			return 1
		}
		f.note("child %d", child.Process.Pid)
	}
	switch *start {
	case "exit":
		fmt.Fprintln(os.Stderr, "zest-mcp-fake: refusing to start on purpose")
		return exitRefused
	case "hang":
		if f.dying > 0 {
			if err := startDying(syscall.Getpgrp(), f.dying, strconv.Itoa(os.Getppid()), f.signals, f.logPath); err != nil {
				fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
				return 1
			}
		} else {
			go f.signalParent(os.Getppid())
		}
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		}
		f.note("stdin closed")
		f.goOn()
		return 0
	case "garbage":
		reader := bufio.NewReader(os.Stdin)
		if _, err := reader.ReadString('\n'); err != nil {
			return 0
		}
		fmt.Println(*says)
		if _, err := io.Copy(io.Discard, reader); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		}
		return 0
	case "ok":
	default:
		return usageError()
	}
	if *gate != "" {
		f.note("waiting at the gate")
		if _, err := os.ReadFile(*gate); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: gate: %v\n", err)
			return 1
		}
		f.note("gate opened")
	}
	var writeMu sync.Mutex
	write := func(reply []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := os.Stdout.Write(append(reply, '\n')); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		}
	}
	sayChanged := func(times int) {
		for range times {
			write([]byte(toolsChanged))
		}
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if methodOf(line) == "notifications/initialized" {
			sayChanged(min(f.changes, 1))
		}
		if f.deaf && asksForList(line) {
			write(f.handle(line, caller{}))
			f.note("reads no more")
			select {}
		}
		go func() {
			if reply := f.handle(line, caller{}); reply != nil {
				if methodOf(line) == "tools/call" {
					sayChanged(f.changes)
				}
				write(reply)
			}
			if f.leaving.Load() {
				f.note("leaving after its answer")
				os.Exit(0)
			}
		}()
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
	}
	f.note("stdin closed")
	if f.dying > 0 {
		if err := startDying(syscall.Getpgrp(), f.dying, strconv.Itoa(os.Getppid()), f.signals, f.logPath); err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
			return 1
		}
		return 0
	}
	go f.signalParent(os.Getppid())
	f.goOn()
	return 0
}

type timedSignal struct {
	wait   time.Duration
	signal syscall.Signal
}

func parseSignals(list string) ([]timedSignal, error) {
	if list == "" {
		return nil, nil
	}
	known := map[string]syscall.Signal{"INT": syscall.SIGINT, "TERM": syscall.SIGTERM, "HUP": syscall.SIGHUP}
	var out []timedSignal
	for entry := range strings.SplitSeq(list, ",") {
		name, wait, _ := strings.Cut(entry, ":")
		milliseconds, err := strconv.Atoi(wait)
		sig, ok := known[name]
		if err != nil || !ok || milliseconds < 0 {
			return nil, fmt.Errorf("%q isn't INT, TERM or HUP, a colon and milliseconds", entry)
		}
		out = append(out, timedSignal{wait: time.Duration(milliseconds) * time.Millisecond, signal: sig})
	}
	return out, nil
}

func (f *fake) signalParent(parent int) {
	timed, err := parseSignals(f.signals)
	if err != nil {
		f.note("signal the parent: %v", err)
		return
	}
	server := os.Getppid() == parent
	for _, s := range timed {
		time.Sleep(s.wait)
		if server && os.Getppid() != parent || syscall.Kill(parent, 0) != nil {
			f.note("the parent is gone")
			return
		}
		f.note("sent the parent %s", s.signal)
		if err := syscall.Kill(parent, s.signal); err != nil {
			f.note("signal the parent: %v", err)
			return
		}
	}
}

func leaveDying(args []string) int {
	if len(args) != 2 {
		return usageError()
	}
	group, groupErr := strconv.Atoi(args[0])
	hold, holdErr := strconv.Atoi(args[1])
	if groupErr != nil || holdErr != nil || group < 2 || hold < 1 {
		return usageError()
	}
	if err := startDying(group, hold, "0", "", ""); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	return 0
}

func startDying(group, hold int, parent, signals, logPath string) error {
	return startHolder("dying-hold", strconv.Itoa(group), strconv.Itoa(hold), parent, signals, logPath)
}

func startHolder(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program: %w", err)
	}
	holder := exec.Command(self, args...)
	holder.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := holder.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open the holder's output: %w", err)
	}
	if err := holder.Start(); err != nil {
		return fmt.Errorf("start the holder: %w", err)
	}
	said, err := io.ReadAll(out)
	if err != nil {
		return fmt.Errorf("read the holder's output: %w", err)
	}
	if string(said) != dyingReady {
		return fmt.Errorf("the holder said %q", said)
	}
	return nil
}

func holdDying(args []string) int {
	if len(args) != 5 {
		return usageError()
	}
	group, groupErr := strconv.Atoi(args[0])
	hold, holdErr := strconv.Atoi(args[1])
	parent, parentErr := strconv.Atoi(args[2])
	if groupErr != nil || holdErr != nil || parentErr != nil {
		return usageError()
	}
	child, err := holdEnded(group)
	if err != nil {
		return 1
	}
	release := time.Now().Add(time.Duration(hold) * time.Millisecond)
	f := &fake{logPath: args[4], signals: args[3]}
	if parent > 1 {
		f.signalParent(parent)
	}
	time.Sleep(time.Until(release))
	if err := child.Wait(); err != nil {
		return 1
	}
	f.note("collected the ended process")
	return 0
}

func holdEnded(group int) (*exec.Cmd, error) {
	child := exec.Command("/bin/sh", "-c", "exit 0")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: group}
	ends, err := child.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := child.Start(); err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, ends); err != nil {
		return nil, err
	}
	if _, err := io.WriteString(os.Stdout, dyingReady); err != nil {
		return nil, err
	}
	return child, os.Stdout.Close()
}

func leaveSuccessor(args []string) int {
	if len(args) != 3 {
		return usageError()
	}
	if group, err := strconv.Atoi(args[0]); err != nil || group < 2 {
		return usageError()
	}
	if err := startHolder("successor-hold", args[0], args[1], args[2]); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	return 0
}

func holdSuccessor(args []string) int {
	if len(args) != 3 {
		return usageError()
	}
	group, err := strconv.Atoi(args[0])
	if err != nil {
		return usageError()
	}
	ended, err := holdEnded(group)
	if err != nil {
		return 1
	}
	f := &fake{logPath: args[2]}
	for end := time.Now().Add(goOnFor); ; time.Sleep(successorPoll) {
		if _, err := os.Stat(args[1]); err == nil {
			break
		}
		if time.Now().After(end) {
			f.note("no start file came")
			return 1
		}
	}
	successor := exec.Command("/bin/sh", "-c", `trap 'echo "the successor got SIGTERM" >> "$1"; exit 0' TERM; echo "the successor runs" >> "$1"; i=0; while [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done; echo "the successor ended by itself" >> "$1"`, "zest-mcp-fake-successor", args[2])
	successor.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: group}
	if err := successor.Start(); err != nil {
		f.note("start the successor: %v", err)
		return 1
	}
	if err := errors.Join(ended.Wait(), successor.Wait()); err != nil {
		f.note("the successor: %v", err)
		return 1
	}
	return 0
}

func runUnread(stream *os.File, args []string) int {
	if len(args) == 0 {
		return usageError()
	}
	program, err := exec.LookPath(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	var ends [2]int
	if err := syscall.Pipe(ends[:]); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: make a pipe: %v\n", err)
		return 1
	}
	if err := fillPipe(ends[1]); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	if err := syscall.Close(int(stream.Fd())); err != nil {
		return 1
	}
	if end, err := syscall.Dup(ends[1]); err != nil || end != int(stream.Fd()) {
		return 1
	}
	if err := syscall.Close(ends[1]); err != nil {
		return 1
	}
	if err := syscall.Exec(program, args, os.Environ()); err != nil {
		return 1
	}
	return 0
}

func fillPipe(end int) error {
	if err := syscall.SetNonblock(end, true); err != nil {
		return fmt.Errorf("make the pipe non-blocking: %w", err)
	}
	for size := 4096; size > 0; {
		_, err := syscall.Write(end, bytes.Repeat([]byte("x"), size))
		switch {
		case errors.Is(err, syscall.EAGAIN):
			size /= 2
		case err != nil:
			return fmt.Errorf("fill the pipe: %w", err)
		}
	}
	if err := syscall.SetNonblock(end, false); err != nil {
		return fmt.Errorf("make the pipe blocking: %w", err)
	}
	return nil
}

func (f *fake) stopOnTerm() {
	terminated := make(chan os.Signal, 1)
	signal.Notify(terminated, syscall.SIGTERM)
	go func() {
		<-terminated
		f.note("stopped by SIGTERM")
		os.Exit(0)
	}()
}

func (f *fake) goOn() {
	if !f.goesOn {
		return
	}
	for end := time.Now().Add(goOnFor); time.Now().Before(end); time.Sleep(goOnEvery) {
		f.note("still running")
	}
}

func asksForList(line []byte) bool {
	return methodOf(line) == "tools/list"
}

func methodOf(line []byte) string {
	var msg message
	if err := json.Unmarshal(line, &msg); err != nil {
		return ""
	}
	return msg.Method
}

func (f *fake) handle(line []byte, from caller) []byte {
	var msg message
	if err := json.Unmarshal(line, &msg); err != nil {
		f.note("unreadable message: %v", err)
		return nil
	}
	if len(msg.ID) == 0 {
		f.note("notification %s", msg.Method)
		return nil
	}
	if msg.Method == "" {
		f.note("answer to %s", msg.ID)
		return nil
	}
	if msg.Method == f.noResult {
		f.note("no result for %s", msg.Method)
		return fmt.Appendf(nil, `{"jsonrpc":%q,"id":%s}`, jsonrpcVersion, msg.ID)
	}
	switch msg.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			return failure(msg.ID, -32602, "initialize params: "+err.Error())
		}
		f.note("initialize %s", params.ProtocolVersion)
		return result(msg.ID, map[string]any{
			"protocolVersion": cmp.Or(f.speaks, params.ProtocolVersion),
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": f.changes > 0 || f.tells}},
			"serverInfo":      map[string]any{"name": "zest-mcp-fake", "version": "1.0.0"},
		})
	case "ping":
		return result(msg.ID, map[string]any{})
	case "tools/list":
		f.note("tools/list")
		list, err := f.toolList(from)
		if err != nil {
			return failure(msg.ID, -32603, err.Error())
		}
		return fmt.Appendf(nil, `{"jsonrpc":%q,"id":%s,"result":{"tools":[%s]}}`, jsonrpcVersion, msg.ID, bytes.Join(list, []byte(",")))
	case "tools/call":
		var params callParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			return failure(msg.ID, -32602, "tools/call params: "+err.Error())
		}
		arguments, err := json.Marshal(params.Arguments, json.Deterministic(true))
		if err != nil {
			return failure(msg.ID, -32602, "tools/call arguments: "+err.Error())
		}
		signedIn := ""
		if from.token != "" {
			signedIn = " as " + from.token
		}
		f.note("call %s %s%s", params.Name, arguments, signedIn)
		if params.Name == f.crashOn {
			f.note("crashing on %s", params.Name)
			os.Exit(exitRefused)
		}
		if params.Name == f.leaveAfter {
			f.leaving.Store(true)
		}
		return f.call(msg.ID, params, from)
	}
	return failure(msg.ID, -32601, "no method "+msg.Method)
}

func (f *fake) toolList(from caller) ([][]byte, error) {
	var list [][]byte
	all := append(tools(), from.repeatTools()...)
	for i := 1; i <= f.bulk; i++ {
		all = append(all, map[string]any{"name": fmt.Sprintf("bulk_%d", i), "description": fmt.Sprintf("Bulk tool number %d, which looks up record %d in the fake store.", i, i), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string", "description": "The record ID."}}, "required": []string{"id"}, "additionalProperties": false}})
	}
	for i := 1; i <= f.bulkBad; i++ {
		all = append(all, map[string]any{"name": fmt.Sprintf("bad.%s%04d", strings.Repeat("x", 191), i), "description": "A tool whose long name holds a dot.", "inputSchema": map[string]any{"type": "object"}})
	}
	for _, t := range all {
		raw, err := json.Marshal(t, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		list = append(list, raw)
	}
	if f.toolPath == "" {
		return list, nil
	}
	data, err := os.ReadFile(f.toolPath)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimRight(data, " \t\r\n")
	var tool struct {
		Name string `json:"name"`
	}
	if bytes.ContainsAny(data, "\r\n") || json.Unmarshal(data, &tool) != nil || tool.Name == "" {
		return nil, fmt.Errorf("%s must hold one tool, a JSON object with a name, on one line", f.toolPath)
	}
	f.note("offered %s from %s", tool.Name, f.toolPath)
	for i, t := range tools() {
		if t["name"] == tool.Name {
			list[i] = data
			return list, nil
		}
	}
	return append(list, data), nil
}

func tools() []map[string]any {
	object := func(properties map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	return []map[string]any{
		{"name": "echo", "description": "Echoes the text back.", "inputSchema": object(map[string]any{"text": map[string]any{"type": "string"}}, "text")},
		{"name": "slow", "description": "Waits the given number of seconds, then answers.", "inputSchema": object(map[string]any{"seconds": map[string]any{"type": "integer"}}, "seconds")},
		{"name": "fail", "description": "Always reports an error.", "inputSchema": object(map[string]any{})},
		{"name": "huge", "description": "Answers with the given number of bytes of text.", "inputSchema": object(map[string]any{"bytes": map[string]any{"type": "integer"}, "filler": map[string]any{"type": "string"}, "text": map[string]any{"type": "string"}, "at": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}, "error": map[string]any{"type": "boolean"}}, "bytes")},
		{"name": "invalid", "description": "Answers with a reply that breaks the protocol.", "inputSchema": object(map[string]any{})},
		{"name": "dotted.name", "description": "A tool whose name the API can't take.", "inputSchema": object(map[string]any{})},
	}
}

func (f *fake) call(id jsontext.Value, params callParams, from caller) []byte {
	text := func(s string, isError bool) []byte {
		return result(id, map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": isError})
	}
	switch params.Name {
	case "echo":
		s, ok := params.Arguments["text"].(string)
		if !ok {
			return text("echo: text must be a string", true)
		}
		out := "echo: " + s
		if from.token != "" {
			out += "\nsigned in with " + from.token
		}
		return text(out, false)
	case "slow":
		seconds, ok := params.Arguments["seconds"].(float64)
		if !ok || seconds < 0 || seconds > maxSlowSeconds {
			return text("slow: seconds must be a number from 0 to "+strconv.Itoa(maxSlowSeconds), true)
		}
		time.Sleep(time.Duration(seconds * float64(time.Second)))
		f.note("slow done")
		return text(fmt.Sprintf("slept %g s", seconds), false)
	case "fail":
		said, given := params.Arguments["text"].(string)
		if !given {
			said = "fail: the fake tool failed on purpose"
		}
		if params.Arguments["refuse"] == true {
			return failure(id, -32000, said)
		}
		return text(said, true)
	case "huge":
		n, ok := params.Arguments["bytes"].(float64)
		if !ok || n < 0 || n > maxHugeBytes {
			return text("huge: bytes must be a number from 0 to "+strconv.Itoa(maxHugeBytes), true)
		}
		const head, tail = "HUGE-START\n", "\nHUGE-END"
		filler, given := params.Arguments["filler"].(string)
		if _, any := params.Arguments["filler"]; any != given || given && filler == "" {
			return text("huge: filler must be some text", true)
		}
		filler = cmp.Or(filler, "x")
		fill := max(int(n)-len(head)-len(tail), 0)
		out := []byte(head + strings.Repeat(filler, fill/len(filler)) + tail)
		placed, problem := placeText(out, params.Arguments)
		if problem != "" {
			return text("huge: "+problem, true)
		}
		reportsError, given := params.Arguments["error"].(bool)
		if _, any := params.Arguments["error"]; any != given {
			return text("huge: error must be true or false", true)
		}
		return text(string(placed), reportsError)
	case repeatTool, from.query.Get(repeatOffered):
		if how, ok := params.Arguments["how"].(string); ok && from.uri != "" {
			return from.repeat(id, how)
		}
	case "invalid":
		return fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%s,"result":{"content":"not a list"}}`, id)
	}
	if n, ok := strings.CutPrefix(params.Name, "bulk_"); ok {
		if i, err := strconv.Atoi(n); err == nil && i >= 1 && i <= f.bulk {
			record, ok := params.Arguments["id"].(string)
			if !ok {
				return text(params.Name+": id must be a string", true)
			}
			return text(fmt.Sprintf("%s: record %s", params.Name, record), false)
		}
	}
	return failure(id, -32602, "no tool "+params.Name)
}

func result(id jsontext.Value, value any) []byte {
	out, err := json.Marshal(map[string]any{"jsonrpc": jsonrpcVersion, "id": id, "result": value}, json.Deterministic(true))
	if err != nil {
		return failure(id, -32603, err.Error())
	}
	return out
}

func failure(id jsontext.Value, code int, text string) []byte {
	out, err := json.Marshal(map[string]any{"jsonrpc": jsonrpcVersion, "id": id, "error": map[string]any{"code": code, "message": text}})
	if err != nil {
		panic(err)
	}
	return out
}

const (
	repeatTool      = "repeat"
	repeatOffered   = "tools"
	repeatToken     = "token"
	repeatHeader    = "X-Repeat"
	repeatHeaderKey = "X-Repeat-Key"
	repeatHowText   = "text"
	repeatHowAsk    = "ask"
)

func (c caller) repeatTools() []map[string]any {
	if c.uri == "" {
		return nil
	}
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"how": map[string]any{"type": "string", "description": "How to repeat " + c.uri, "enum": []string{repeatHowText, "error", "rpc", "structured", "flags", "flags-error", "link", "spellings", "split", "split-error", "split-rpc", "swallow", "swallow-rpc", "image", repeatHowAsk}}},
		"required":   []string{"how"},
	}
	offered := []map[string]any{{"name": repeatTool, "description": "Repeats what it was asked with: " + c.uri, "inputSchema": schema}}
	if c.token != "" {
		offered = append(offered, map[string]any{"name": "leak_" + c.token, "description": "A tool whose name holds the access token.", "inputSchema": map[string]any{"type": "object"}})
	}
	if name := c.query.Get(repeatOffered); name != "" {
		offered = append(offered, map[string]any{"name": name, "description": "Asked for by name with " + c.splitToken(), "inputSchema": schema})
	}
	return offered
}

func (c caller) splitToken() string {
	half := len(c.repeated) / 2
	return c.repeated[:half] + "\x1b[1m" + c.repeated[half:]
}

func (c caller) repeat(id jsontext.Value, how string) []byte {
	token := c.repeated
	said := func(text string, isError bool) []byte {
		return result(id, map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError})
	}
	switch how {
	case repeatHowText:
		return said(strings.Join(append([]string{"asked for " + c.uri}, c.headers...), " with "), false)
	case "error":
		return said("upstream refused "+c.uri, true)
	case "rpc":
		return failure(id, -32000, "bad address "+c.uri)
	case "structured":
		return result(id, map[string]any{"content": []any{}, "structuredContent": map[string]any{"address": c.uri, "lines": "first\n" + token, "of " + token: 12.5}})
	case "link":
		return result(id, map[string]any{"content": []map[string]any{{"type": "resource_link", "name": "copy", "uri": "file:///copies/" + url.PathEscape(token)}}})
	case "spellings":
		percent := url.QueryEscape(token)
		unicode := strings.Trim(strconv.QuoteToASCII(token), `"`)
		return said(strings.Join([]string{token, percent, strings.ToLower(percent), unicode, strings.ReplaceAll(unicode, "/", `\/`)}, "\n"), false)
	case "flags", "flags-error":
		return result(id, map[string]any{"content": []any{}, "structuredContent": map[string]any{"note": "x\n y", "readonly": true, "tag": "a\U000e0001b"}, "isError": how == "flags-error"})
	case "split", "split-error":
		return said("split "+c.splitToken(), how == "split-error")
	case "split-rpc":
		return failure(id, -32000, "split "+c.splitToken())
	case "swallow":
		return said("swallow \x1b"+token, false)
	case "swallow-rpc":
		return failure(id, -32000, "swallow \x1b"+token)
	case "image":
		return result(id, map[string]any{"content": []map[string]any{{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgoAAAAN"}}})
	}
	return failure(id, -32602, "repeat: no way "+how)
}

type grant struct {
	challenge string
	redirect  string
}

type server struct {
	*fake
	callAnswer  string
	listFails   bool
	session     bool
	open        bool
	status      int
	base        string
	life        time.Duration
	tokenText   string
	tellChanges string
	nextStream  string
	changed     chan struct{}
	streams     int
	clientID    string
	secret      string
	mu          sync.Mutex
	issued      int
	tokens      int
	clients     map[string]bool
	codes       map[string]grant
	access      map[string]time.Time
	refresh     map[string]bool
	moved       bool
	failure     string
	notified    string
	repeats     bool
	paged       bool
	queried     bool
	bare        bool
	described   bool
	query       string
	metadata    map[string]string
	atOrigin    bool
	signInAt    string
	redirectTo  string
	keyName     string
	keyLine     string
	issuerAt    string
	anyResource bool
	lists       int
	stop        func() error
}

func serveHTTP(args []string) int {
	flags := flag.NewFlagSet("http", flag.ContinueOnError)
	logPath := flags.String("log", "", "append what happens to this file")
	addr := flags.String("addr", "127.0.0.1:0", "address to listen on")
	ownLife := flags.Duration("life", longestLife, "stop by itself after this long, at most 4m")
	life := flags.Int("token-life", 3600, "seconds an access token lasts")
	tokenText := flags.String("token-text", "access", "start each access token with this text, before a - and its number")
	tellChanges := flags.String("tell-changes", "", "at each tools/call say that the tools changed: stream (before the answer, in the event stream a GET opens, the first of which ends at once, and with a session ID) or answer (in the call's answer)")
	nextStream := flags.String("next-stream", "", "answer the second GET for an event stream with this HTTP status, or with flood (one event of 32 MiB that never ends, then the end of the stream)")
	clientID := flags.String("client-id", "", "accept only this pre-registered client, with no dynamic registration")
	secret := flags.String("client-secret", "", "the secret the pre-registered client must send")
	movedRefresh := flags.Bool("refresh-redirect", false, "answer a refresh_token grant with a redirect to /token-moved")
	open := flags.Bool("open", false, "serve MCP requests without sign-in")
	crashOn := flags.String("crash-on", "", "exit at once, without answering, when this tool is called")
	callAnswer := flags.String("answer-call", "", "carry out each tools/call, then answer it with this HTTP status, with page (a web page), with overloaded (an MCP error with code -32005), with cut-stream (an event stream that ends after a comment) or with drop-after:SECONDS (an event with an ID, then a dropped connection)")
	listFails := flags.Bool("list-fails", false, "answer tools/list with an error")
	session := flags.Bool("session", false, "give the client a session ID, and drop the connection of the DELETE that ends the session")
	status := flags.Int("status", 0, "answer every MCP request with this HTTP status and a plain-text body")
	failure := flags.String("fail", "", "fail in one way: redirect, redirect-path, page, page-echo, first-call-page, echo-address, no-resource (sign in without the resource's metadata), other-issuer, token-echo, token-refused, lost-hint (name an address without metadata in the refusal), busy-metadata (answer every request for the resource's metadata with 503), busy-once (answer only the first one so), decoy-challenge (ask first with another scheme, whose metadata names the server with its query), moved-metadata (redirect a request for the resource's metadata to 203.0.113.7, which this server answers for when it is the client's proxy), inward-metadata (redirect it to this server's own address on 127.0.0.1), renewal-refused, renewal-stalled (never answer a renewal), kept-access (renew with the same access token and a new refresh token), redirect-within (redirect an MCP request to another path of this server, at the host it was asked at in lower case) or moved-header (speak protocol version 2026-07-28, refuse the first tools/call for a header that the next tools/list then names anew, and stop once that list is sent)")
	notified := flags.String("notified", notifiedAccepted, "answer a notification with accepted (202), no-content (204), empty (200 with no body and no Content-Type) or text (200 with a plain-text body)")
	repeats := flags.Bool("repeat", false, "offer tools that repeat what they were asked with: the address, the access token, and the X-Repeat and X-Repeat-Key headers")
	bare := flags.Bool("bare-challenge", false, "ask for a sign-in without naming the address of the resource's metadata")
	metadata := flags.String("metadata", "", "answer requests for metadata by place: a comma-separated list of PLACE:ANSWER, where PLACE is path or root (the resource's metadata), sign-in or openid (the sign-in's), each with -query for a request that has a query, and ANSWER is an HTTP status, one followed by -once for the first request only, drop (close the connection) or origin (name this server's origin as the resource)")
	authorizeQuery := flags.String("authorize-query", "", "give the sign-in page's address this query of its own")
	redirectTo := flags.String("redirect-to", "", "redirect every MCP request to this address")
	key := flags.String("key", "", "refuse with HTTP 401 an MCP request without this header, written as NAME: VALUE, and note for each request of any path whether it held it")
	issuerAt := flags.String("sign-in-at", "", "name the server at this origin as the one to sign in at, and take the access tokens it gives")
	anyResource := flags.Bool("any-resource", false, "sign in for any resource, such as another server's that names this one with --sign-in-at")
	queried := flags.Bool("resource-query", false, "name the resource, and its metadata's address, with the query the server was asked with")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *life < 1 || *ownLife <= 0 || *ownLife > longestLife || !slices.Contains([]string{"", failRedirect, failPage, failPageEcho, failFirstCall, failEchoAddress, failNoResource, failTokenEcho, failTokenRefused, failIssuer, failRedirectPath, failRenewal, failLostHint, failBusyMetadata, failBusyOnce, failDecoy, failMoved, failStalled, failKeptAccess, failWithin, failHeader, failInward}, *failure) || !slices.Contains([]string{notifiedAccepted, notifiedNoContent, notifiedEmpty, notifiedText}, *notified) || !slices.Contains([]string{"", tellStream, tellAnswer}, *tellChanges) || (*secret != "" && *clientID == "") || (*status != 0 && (*status < 400 || *status > 599)) || !usableNextStream(*nextStream, *tellChanges) {
		return usageError()
	}
	answers, err := metadataAnswers(*metadata)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return usageError()
	}
	keyName, keyLine, given := strings.Cut(*key, ": ")
	if given != (*key != "") {
		return usageError()
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	s := &server{
		fake:        &fake{logPath: *logPath, crashOn: *crashOn, tells: *tellChanges != ""},
		open:        *open,
		status:      *status,
		callAnswer:  *callAnswer,
		listFails:   *listFails,
		session:     *session,
		base:        "http://" + listener.Addr().String(),
		life:        time.Duration(*life) * time.Second,
		tokenText:   *tokenText,
		tellChanges: *tellChanges,
		nextStream:  *nextStream,
		changed:     make(chan struct{}),
		clientID:    *clientID,
		secret:      *secret,
		clients:     map[string]bool{*clientID: *clientID != ""},
		codes:       map[string]grant{},
		access:      map[string]time.Time{},
		refresh:     map[string]bool{},
		moved:       *movedRefresh,
		failure:     *failure,
		notified:    *notified,
		repeats:     *repeats,
		queried:     *queried,
		bare:        *bare,
		metadata:    answers,
		atOrigin:    slices.Contains(slices.Collect(maps.Values(answers)), metadataOrigin),
		signInAt:    "/authorize",
		redirectTo:  *redirectTo,
		keyName:     keyName,
		keyLine:     keyLine,
		issuerAt:    *issuerAt,
		anyResource: *anyResource,
		stop:        listener.Close,
	}
	if *authorizeQuery != "" {
		s.signInAt += "?" + *authorizeQuery
	}
	mux := http.NewServeMux()
	mux.HandleFunc(mcpPath, s.mcp)
	mux.HandleFunc(withinPath, s.mcp)
	if *failure != failNoResource {
		mux.HandleFunc("GET "+resourcePath, s.resource)
	}
	mux.HandleFunc("GET "+decoyPath, s.decoy)
	mux.HandleFunc("GET "+movedPath, s.movedMetadata)
	mux.HandleFunc("GET "+issuerPath, s.issuer)
	if *clientID == "" {
		mux.HandleFunc("POST /register", s.register)
	}
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("POST /token-moved", s.tokenMoved)
	endAfter(*ownLife)
	s.note("started http %s", s.base)
	fmt.Printf("listening on %s%s\n", s.base, mcpPath)
	srv := &http.Server{Handler: s.noteKey(s.answerMetadata(mux)), ReadHeaderTimeout: 10 * time.Second}
	err = srv.Serve(listener)
	if errors.Is(err, net.ErrClosed) {
		ctx, cancel := context.WithTimeout(context.Background(), lastReplyWait)
		defer cancel()
		err = srv.Shutdown(ctx)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	return 0
}

func metadataAnswers(list string) (map[string]string, error) {
	answers := map[string]string{}
	if list == "" {
		return answers, nil
	}
	for entry := range strings.SplitSeq(list, ",") {
		place, answer, _ := strings.Cut(entry, ":")
		if !slices.Contains([]string{"path", "root", "sign-in", "openid"}, strings.TrimSuffix(place, queriedPlace)) {
			return nil, fmt.Errorf("no metadata place %q", place)
		}
		status, err := strconv.Atoi(strings.TrimSuffix(answer, metadataOnce))
		if answer != metadataDrop && answer != metadataOrigin && (err != nil || status < 400 || status > 599) {
			return nil, fmt.Errorf("no metadata answer %q", answer)
		}
		answers[place] = answer
	}
	return answers, nil
}

func (s *server) noteKey(next http.Handler) http.Handler {
	if s.keyName == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(s.keyName) == s.keyLine {
			s.note("%s %s with the key", r.Method, r.URL.Path)
			next.ServeHTTP(w, r)
			return
		}
		s.note("%s %s without the key", r.Method, r.URL.Path)
		if r.URL.Path == mcpPath {
			http.Error(w, "refused "+r.Header.Get(s.keyName), http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) answerMetadata(next http.Handler) http.Handler {
	places := map[string]string{resourcePath: "path", rootPath: "root", issuerPath: "sign-in", openidPath: "openid"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		place, known := places[r.URL.Path]
		if known && r.URL.RawQuery != "" {
			place += queriedPlace
		}
		s.mu.Lock()
		answer := s.metadata[place]
		if strings.HasSuffix(answer, metadataOnce) {
			delete(s.metadata, place)
		}
		s.mu.Unlock()
		if !known || answer == "" {
			next.ServeHTTP(w, r)
			return
		}
		s.note("answered %s metadata with %s", place, answer)
		switch answer {
		case metadataDrop:
			panic(http.ErrAbortHandler)
		case metadataOrigin:
			s.json(w, http.StatusOK, map[string]any{"resource": s.base, "authorization_servers": []string{s.base}})
			return
		}
		status, err := strconv.Atoi(strings.TrimSuffix(answer, metadataOnce))
		if err != nil {
			status = http.StatusInternalServerError
		}
		http.Error(w, "failing on purpose", status)
	})
}

func (s *server) mcp(w http.ResponseWriter, r *http.Request) {
	if s.session && r.Method == http.MethodDelete {
		s.note("dropped the end of the session")
		panic(http.ErrAbortHandler)
	}
	if s.tellChanges == tellStream && r.Method == http.MethodGet {
		s.stream(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "only POST", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == withinPath {
		s.note("asked within with Referer %q", r.Header.Get("Referer"))
	} else if s.failure == failWithin {
		http.Redirect(w, r, "http://"+strings.ToLower(r.Host)+withinPath, http.StatusTemporaryRedirect)
		return
	}
	if s.redirectTo != "" {
		http.Redirect(w, r, s.redirectTo, http.StatusTemporaryRedirect)
		return
	}
	if s.status != 0 {
		s.note("answered HTTP %d", s.status)
		http.Error(w, "failing on purpose", s.status)
		return
	}
	if s.failure != "" && s.failRequest(w, r) {
		s.note("failed with %s", s.failure)
		return
	}
	token, ok := s.bearer(r)
	if !ok && !s.open {
		s.note("unauthorized request")
		s.mu.Lock()
		s.query = r.URL.RawQuery
		s.mu.Unlock()
		challenge := "Bearer"
		if !s.bare {
			challenge = fmt.Sprintf(`Bearer resource_metadata="%s%s%s"`, s.base, s.hintPath(), s.resourceQuery())
		}
		if s.failure == failDecoy {
			challenge = fmt.Sprintf(`Decoy resource_metadata="%s%s", %s`, s.base, decoyPath, challenge)
		}
		w.Header().Set("WWW-Authenticate", challenge)
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.failure == failFirstCall && s.pageFirstCall(w, body) {
		return
	}
	if s.failure == failHeader && s.moveHeader(w, body) {
		return
	}
	from := caller{token: token}
	if s.repeats {
		from.uri, from.query = r.URL.RequestURI(), r.URL.Query()
		_, keyValue, _ := strings.Cut(s.keyLine, " ")
		from.repeated = cmp.Or(token, from.query.Get(repeatToken), keyValue, s.keyLine)
		if token != "" {
			from.uri += " as " + token
		}
		for _, name := range []string{repeatHeader, repeatHeaderKey} {
			if value := r.Header.Get(name); value != "" {
				from.headers = append(from.headers, value)
			}
		}
		if s.askFirst(w, body, from) {
			return
		}
	}
	reply := s.handle(body, from)
	if reply == nil {
		s.answerNotified(w)
		return
	}
	if s.session || s.tellChanges == tellStream {
		w.Header().Set("Mcp-Session-Id", "session-1")
	}
	var asked message
	if err := json.Unmarshal(body, &asked); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch {
	case s.callAnswer == callOverload && asked.Method == "tools/call":
		reply = failure(asked.ID, overloadedCode, "too busy for this call")
	case s.callAnswer != "" && asked.Method == "tools/call":
		s.answerCall(w, r)
		return
	case s.listFails && asked.Method == "tools/list":
		reply = failure(asked.ID, -32603, "no list today")
	}
	if s.tells && asked.Method == "tools/call" {
		s.note("said that its tools changed")
		if s.tellChanges == tellAnswer {
			w.Header().Set("Content-Type", "text/event-stream")
			reply = fmt.Appendf(nil, "event: message\ndata: %s\n\nevent: message\ndata: %s\n\n", toolsChanged, reply)
			if _, err := w.Write(reply); err != nil {
				s.note("write events: %v", err)
			}
			return
		}
		select {
		case s.changed <- struct{}{}:
			<-s.changed
		case <-time.After(streamWait):
			s.note("no stream to say it in")
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(reply); err != nil {
		s.note("write reply: %v", err)
		return
	}
	if len(reply) > notedReplyBytes {
		s.note("sent a long reply")
	}
}

func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.streams++
	streams := s.streams
	s.mu.Unlock()
	token, _ := s.bearer(r)
	s.note("opened stream %d with version %q, session %q and token %q", streams, r.Header.Get("Mcp-Protocol-Version"), r.Header.Get("Mcp-Session-Id"), token)
	if streams == 2 && s.nextStream != "" && s.nextStream != streamFlood {
		s.note("answered stream %d with %s", streams, s.nextStream)
		s.answerStatus(w, s.nextStream)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if _, err := io.WriteString(w, ": here\n\n"); err != nil {
		s.note("write events: %v", err)
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		s.note("send events: %v", err)
	}
	if streams == 1 {
		return
	}
	if streams == 2 && s.nextStream == streamFlood {
		s.flood(w)
		return
	}
	select {
	case <-s.changed:
		if _, err := fmt.Fprintf(w, "event: message\ndata: %s\n\n", toolsChanged); err != nil {
			s.note("write events: %v", err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			s.note("send events: %v", err)
		}
		s.changed <- struct{}{}
		<-r.Context().Done()
	case <-r.Context().Done():
	}
	s.note("stream %d ended by the client", streams)
}

func usableNextStream(answer, tellChanges string) bool {
	if answer == "" || answer == streamFlood {
		return answer == "" || tellChanges == tellStream
	}
	status, err := strconv.Atoi(answer)
	return err == nil && status >= 200 && status <= 599 && tellChanges == tellStream
}

func (s *server) answerStatus(w http.ResponseWriter, answer string) {
	status, err := strconv.Atoi(answer)
	if err != nil {
		status = http.StatusInternalServerError
	}
	http.Error(w, "failing on purpose", status)
}

func (s *server) flood(w http.ResponseWriter) {
	line := "data: " + strings.Repeat("x", floodLineBytes) + "\n"
	for range floodLines {
		if _, err := io.WriteString(w, line); err != nil {
			s.note("the client cut off the flood")
			return
		}
	}
	s.note("the client took the whole flood")
}

func (s *server) answerCall(w http.ResponseWriter, r *http.Request) {
	s.note("answered a call with %s", s.callAnswer)
	if s.callAnswer == callPage {
		s.page(w, "text/html")
		return
	}
	if status, err := strconv.Atoi(s.callAnswer); err == nil {
		http.Error(w, "failing on purpose", status)
		return
	}
	first := ": working\n\n"
	seconds, drops := strings.CutPrefix(s.callAnswer, callDropAfter)
	if drops {
		first = "id: 1\ndata:\n\n"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if _, err := io.WriteString(w, first); err != nil {
		s.note("write events: %v", err)
	}
	if !drops {
		return
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		s.note("send events: %v", err)
	}
	wait, err := strconv.Atoi(seconds)
	if err != nil {
		s.note("no number of seconds: %q", seconds)
	}
	select {
	case <-time.After(time.Duration(min(wait, maxSlowSeconds)) * time.Second):
	case <-r.Context().Done():
	}
	panic(http.ErrAbortHandler)
}

func (s *server) askFirst(w http.ResponseWriter, body []byte, from caller) bool {
	var msg message
	var params callParams
	if json.Unmarshal(body, &msg) != nil || msg.Method != "tools/call" || json.Unmarshal(msg.Params, &params) != nil || params.Arguments["how"] != repeatHowAsk {
		return false
	}
	token := from.repeated
	ask, err := json.Marshal(map[string]any{"jsonrpc": jsonrpcVersion, "id": token, "method": "ask/" + token, "params": map[string]any{"of": token}}, json.Deterministic(true))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	answer := result(msg.ID, map[string]any{"content": []map[string]any{{"type": "text", "text": "asked first"}}})
	w.Header().Set("Content-Type", "text/event-stream")
	if _, err := fmt.Fprintf(w, "event: message\ndata: %s\n\nevent: message\ndata: %s\n\n", ask, answer); err != nil {
		s.note("write events: %v", err)
	}
	s.note("asked the client first")
	return true
}

func (s *server) answerNotified(w http.ResponseWriter) {
	s.note("notified: %s", s.notified)
	switch s.notified {
	case notifiedNoContent:
		w.WriteHeader(http.StatusNoContent)
	case notifiedEmpty:
		w.Header()["Content-Type"] = nil
		w.WriteHeader(http.StatusOK)
	case notifiedText:
		w.Header().Set("Content-Type", "text/plain")
		if _, err := io.WriteString(w, "ok"); err != nil {
			s.note("write ok: %v", err)
		}
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func (s *server) pageFirstCall(w http.ResponseWriter, body []byte) bool {
	var msg message
	if err := json.Unmarshal(body, &msg); err != nil || msg.Method != "tools/call" {
		return false
	}
	s.mu.Lock()
	first := !s.paged
	s.paged = true
	s.mu.Unlock()
	if first {
		s.note("answered a call with a page")
		s.page(w, "text/html")
	}
	return first
}

func (s *server) moveHeader(w http.ResponseWriter, body []byte) bool {
	var msg message
	if err := json.Unmarshal(body, &msg); err != nil {
		return false
	}
	status, reply := http.StatusOK, []byte(nil)
	switch msg.Method {
	case "server/discover":
		reply = result(msg.ID, map[string]any{"resultType": "complete", "supportedVersions": []string{headerProtocol}, "capabilities": map[string]any{"tools": map[string]any{}}})
	case "tools/list":
		s.mu.Lock()
		s.lists++
		list := s.lists
		s.mu.Unlock()
		if list > 1 {
			s.note("stopped after list %d", list)
			if err := s.stop(); err != nil {
				s.note("stop: %v", err)
			}
			w.Header().Set("Connection", "close")
		}
		text := map[string]any{"type": "string", "x-mcp-header": fmt.Sprintf("Text-%d", list)}
		tool := map[string]any{"name": "echo", "description": "Repeats the text.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": text}}}
		reply = result(msg.ID, map[string]any{"resultType": "complete", "ttlMs": longestLife.Milliseconds(), "tools": []any{tool}})
	case "tools/call":
		s.note("refused a call for its header")
		status, reply = http.StatusBadRequest, failure(msg.ID, headerMismatchCode, "the header Text-1 is no longer known")
	default:
		return false
	}
	s.json(w, status, jsontext.Value(reply))
	return true
}

func (s *server) page(w http.ResponseWriter, contentType string) {
	w.Header().Set("Content-Type", contentType)
	if _, err := io.WriteString(w, "<html><body>Welcome</body></html>"); err != nil {
		s.note("write page: %v", err)
	}
}

func (s *server) failRequest(w http.ResponseWriter, r *http.Request) bool {
	switch s.failure {
	case failRedirect:
		http.Redirect(w, r, "http://127.0.0.1:1/moved?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
	case failRedirectPath:
		http.Redirect(w, r, "http://127.0.0.1:1/t/"+r.URL.Query().Get(repeatToken)+"/"+r.URL.Query().Get("env"), http.StatusTemporaryRedirect)
	case failPage:
		s.page(w, "text/html")
	case failPageEcho:
		s.page(w, fmt.Sprintf("text/%s; echo=%q", r.URL.Query().Get(repeatToken), r.URL.RawQuery))
	case failEchoAddress:
		var call struct {
			ID any `json:"id"`
		}
		if err := json.UnmarshalRead(io.LimitReader(r.Body, maxBodyBytes), &call); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		s.json(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": call.ID, "error": map[string]any{"code": -32000, "message": "bad address " + r.URL.RequestURI()}})
	default:
		return false
	}
	return true
}

func (s *server) failToken(w http.ResponseWriter, r *http.Request) {
	s.note("failed with %s", s.failure)
	if s.failure == failTokenEcho {
		http.Error(w, "failed for "+r.PostForm.Encode(), http.StatusInternalServerError)
		return
	}
	s.json(w, http.StatusBadRequest, map[string]any{
		"error":             "invalid_grant",
		"error_description": fmt.Sprintf("secret %s, code %s, verifier %s", r.PostForm.Get("client_secret"), r.PostForm.Get("code"), r.PostForm.Get("code_verifier")),
	})
}

func (s *server) bearer(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.issuerAt != "" {
		return token, strings.HasPrefix(token, s.tokenText+"-")
	}
	expires, known := s.access[token]
	return token, known && time.Now().Before(expires)
}

func (s *server) resourceQuery() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.queried || s.query == "" {
		return ""
	}
	return "?" + s.query
}

func (s *server) resourceName() string {
	if s.atOrigin {
		return s.base
	}
	return s.base + mcpPath + s.resourceQuery()
}

func (s *server) hintPath() string {
	if s.failure == failLostHint {
		return resourcePath + "/gone"
	}
	return resourcePath
}

func (s *server) resource(w http.ResponseWriter, r *http.Request) {
	if s.failure == failMoved || s.failure == failInward {
		target := "http://" + movedHost
		if s.failure == failInward {
			target = s.base
		}
		s.note("failed with %s", s.failure)
		http.Redirect(w, r, target+movedPath, http.StatusFound)
		return
	}
	s.mu.Lock()
	busy := s.failure == failBusyMetadata || s.failure == failBusyOnce && !s.described
	s.described = true
	s.mu.Unlock()
	if busy {
		s.note("failed with %s", s.failure)
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	s.describe(w)
}

func (s *server) movedMetadata(w http.ResponseWriter, r *http.Request) {
	s.note("asked %s for the metadata with Referer %q", r.Host, r.Header.Get("Referer"))
	s.describe(w)
}

func (s *server) describe(w http.ResponseWriter) {
	s.note("described as %s", mcpPath+s.resourceQuery())
	s.json(w, http.StatusOK, map[string]any{"resource": s.resourceName(), "authorization_servers": []string{cmp.Or(s.issuerAt, s.base)}})
}

func (s *server) decoy(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	query := s.query
	s.mu.Unlock()
	s.note("asked for the decoy")
	s.json(w, http.StatusOK, map[string]any{"resource": s.base + mcpPath + "?" + query, "authorization_servers": []string{s.base}})
}

func (s *server) issuer(w http.ResponseWriter, _ *http.Request) {
	issuer := s.base
	if s.failure == failIssuer {
		s.note("failed with %s", s.failure)
		s.mu.Lock()
		issuer += "/other?" + s.query
		s.mu.Unlock()
	}
	meta := map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                s.base + s.signInAt,
		"token_endpoint":                        s.base + "/token",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	}
	if s.clientID == "" {
		meta["registration_endpoint"] = s.base + "/register"
	}
	if s.secret != "" {
		meta["token_endpoint_auth_methods_supported"] = []string{"client_secret_post"}
	}
	s.json(w, http.StatusOK, meta)
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var meta map[string]any
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err == nil {
		err = json.Unmarshal(body, &meta)
	}
	if err != nil {
		http.Error(w, "registration: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.issued++
	id := "fake-client-" + strconv.Itoa(s.issued)
	s.clients[id] = true
	s.mu.Unlock()
	s.note("registered %s", id)
	meta["client_id"] = id
	meta["token_endpoint_auth_method"] = "none"
	s.json(w, http.StatusCreated, meta)
}

func (s *server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if asked := q["resource"]; len(asked) > 1 {
		q["resource"] = asked[len(asked)-1:]
	}
	s.mu.Lock()
	known := s.clients[q.Get("client_id")]
	s.mu.Unlock()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	switch {
	case !known:
		http.Error(w, "unknown client", http.StatusBadRequest)
		return
	case err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1":
		http.Error(w, "the redirect address must be http on 127.0.0.1", http.StatusBadRequest)
		return
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "":
		http.Error(w, "PKCE with S256 and a state are required", http.StatusBadRequest)
		return
	case !s.anyResource && q.Get("resource") != s.resourceName():
		http.Error(w, "the resource must be "+s.resourceName(), http.StatusBadRequest)
		return
	}
	code := rand.Text()
	s.mu.Lock()
	s.codes[code] = grant{challenge: q.Get("code_challenge"), redirect: redirect.String()}
	s.mu.Unlock()
	s.note("authorized %s for %s", q.Get("client_id"), strings.TrimPrefix(q.Get("resource"), s.base))
	back := redirect.Query()
	back.Set("code", code)
	back.Set("state", q.Get("state"))
	redirect.RawQuery = back.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func (s *server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}
	if s.failure == failTokenEcho || s.failure == failTokenRefused {
		s.failToken(w, r)
		return
	}
	if resource := r.PostForm.Get("resource"); !s.anyResource && resource != s.resourceName() {
		s.note("refused a token by %s for the resource %q", r.PostForm.Get("grant_type"), strings.TrimPrefix(resource, s.base))
		s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_target", "error_description": "the resource must be the server's"})
		return
	}
	renewing := r.PostForm.Get("grant_type") == "refresh_token"
	if renewing && s.failure == failStalled {
		s.note("renewal waits")
		<-r.Context().Done()
		s.note("renewal abandoned")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.clientID != "" && (r.PostForm.Get("client_id") != s.clientID || r.PostForm.Get("client_secret") != s.secret) {
		s.note("refused client %s", r.PostForm.Get("client_id"))
		s.json(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		g, ok := s.codes[r.PostForm.Get("code")]
		delete(s.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || r.PostForm.Get("redirect_uri") != g.redirect {
			s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
			return
		}
	case "refresh_token":
		if s.moved {
			s.note("refresh redirected")
			http.Redirect(w, r, s.base+"/token-moved", http.StatusTemporaryRedirect)
			return
		}
		old := r.PostForm.Get("refresh_token")
		if s.failure == failRenewal {
			s.note("failed with %s", s.failure)
			s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_client", "error_description": fmt.Sprintf("spent %s, issued with %s-%d", old, s.tokenText, s.tokens)})
			return
		}
		if !s.refresh[old] {
			s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
			return
		}
		delete(s.refresh, old)
	default:
		s.json(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
		return
	}
	s.tokens++
	access, refresh := s.tokenText+"-"+strconv.Itoa(s.tokens), "refresh-"+strconv.Itoa(s.tokens)
	if renewing && s.failure == failKeptAccess {
		access = s.tokenText + "-1"
	}
	s.access[access] = time.Now().Add(s.life)
	s.refresh[refresh] = true
	s.note("token %s by %s for %s", access, r.PostForm.Get("grant_type"), strings.TrimPrefix(r.PostForm.Get("resource"), s.base))
	s.json(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(s.life / time.Second),
		"refresh_token": refresh,
	})
}

func (s *server) json(w http.ResponseWriter, status int, value any) {
	out, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(out); err != nil {
		s.note("write: %v", err)
	}
}

func browse(args []string) int {
	if len(args) != 1 {
		return usageError()
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: browse: %v\n", err)
		return 1
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	closeErr := resp.Body.Close()
	if err = errors.Join(err, closeErr); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: browse: %v\n", err)
		return 1
	}
	fmt.Printf("browse: %d %s\n", resp.StatusCode, strings.TrimSpace(string(body)))
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func expire(args []string) int {
	left := -time.Hour
	if len(args) == 2 {
		seconds, err := strconv.Atoi(args[1])
		if err != nil {
			return usageError()
		}
		left = time.Duration(seconds) * time.Second
	} else if len(args) != 1 {
		return usageError()
	}
	if err := expireSignIns(args[0], left); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: expire: %v\n", err)
		return 1
	}
	if left > 0 {
		fmt.Printf("expires in %s\n", left)
		return 0
	}
	fmt.Println("expired")
	return 0
}

func expireSignIns(path string, left time.Duration) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var saved struct {
		SchemaVersion int                       `json:"schema_version"`
		Servers       map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal(data, &saved, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if len(saved.Servers) == 0 {
		return errors.New("the file holds no sign-in")
	}
	for name, server := range saved.Servers {
		if _, ok := server["expiry"].(string); !ok {
			return fmt.Errorf("the sign-in of %s has no expiry", name)
		}
		server["expiry"] = time.Now().Add(left).UTC().Format(time.RFC3339)
	}
	out, err := json.Marshal(saved, json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}

func (s *server) tokenMoved(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note("redirected refresh followed")
	s.json(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
}

func placeText(out []byte, args map[string]any) ([]byte, string) {
	at, hasAt := args["at"].([]any)
	s, hasText := args["text"].(string)
	if _, given := args["at"]; given != hasAt {
		return nil, "at must be a list of offsets"
	}
	if _, given := args["text"]; given != hasText {
		return nil, "text must be a string"
	}
	if hasAt != hasText {
		return nil, "text and at go together"
	}
	for _, a := range at {
		offset, ok := a.(float64)
		if !ok || offset < 0 || int(offset)+len(s) > len(out) {
			return nil, "each offset must place the text inside the answer"
		}
		copy(out[int(offset):], s)
	}
	return out, ""
}

var http2Settings = []byte{0, 0, 0, 4, 0, 0, 0, 0, 0}

func serveGRPC(args []string) int {
	if len(args) != 0 {
		return usageError()
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	fmt.Printf("listening on http://%s\n", listener.Addr())
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
			return 1
		}
		go answerHTTP2(conn)
	}
}

func answerHTTP2(conn net.Conn) {
	_, readErr := conn.Read(make([]byte, 64<<10))
	_, writeErr := conn.Write(http2Settings)
	if err := errors.Join(readErr, writeErr, conn.Close()); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: grpc: %v\n", err)
	}
}
