package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	usage          = "usage: zest-mcp-fake stdio [--log FILE] [--start ok|exit|hang|garbage] [--tool FILE] [--child FILE] [--crash-on TOOL] [--gate FIFO] [--goes-on until-term|until-killed] [--signal-parent NAME:MILLISECONDS,...] [--leaves-dying MILLISECONDS] [--stderr BYTES] [--stderr-invalid] | http [--log FILE] [--addr HOST:PORT] [--token-life SECONDS] [--client-id ID [--client-secret SECRET]] | grpc | browse URL | dying GROUP MILLISECONDS | successor GROUP START-FILE LOG | unread-stderr|unread-stdout PROGRAM [ARGUMENT...]"
	maxLineBytes   = 4 << 20
	maxBodyBytes   = 1 << 20
	exitUsage      = 64
	exitRefused    = 3
	jsonrpcVersion = "2.0"
	mcpPath        = "/mcp"
	resourcePath   = "/.well-known/oauth-protected-resource" + mcpPath
	issuerPath     = "/.well-known/oauth-authorization-server"
	maxSlowSeconds = 600
	maxHugeBytes   = 64 << 20
	goOnFor        = 30 * time.Second
	goOnEvery      = 200 * time.Millisecond
	dyingReady     = "ready\n"
	successorPoll  = 50 * time.Millisecond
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

type fake struct {
	logPath  string
	toolPath string
	crashOn  string
	bulk     int
	bulkBad  int
	goesOn   bool
	signals  string
	dying    int
	mu       sync.Mutex
}

func main() {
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
	}
	return usageError()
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
	toolPath := flags.String("tool", "", "read one tool's definition from this file at each tools/list, a JSON object on one line sent byte for byte, in place of the built-in tool of its name or after the built-in tools")
	noise := flags.Int("stderr", 0, "write about this many bytes of 64-byte lines to stderr when it starts, at most 64 MiB")
	invalid := flags.Bool("stderr-invalid", false, "write one line to stderr when it starts that holds a byte that isn't valid UTF-8")
	crashOn := flags.String("crash-on", "", "exit at once, without answering, when this tool is called")
	childPath := flags.String("child", "", "start a child that keeps this server's stderr open, outlives it, and writes term-ended to this file when SIGTERM stops it")
	bulk := flags.Int("bulk", 0, "offer this many more tools, bulk_1 to bulk_N, after the built-in ones")
	gate := flags.String("gate", "", "answer nothing until this FIFO has been written to and closed")
	bulkBad := flags.Int("bulk-bad", 0, "offer this many more tools whose 200-character names hold a dot, which a tool name can't")
	goesOn := flags.String("goes-on", "", "keep running up to 30 seconds after its standard input closes, noting that it does: until-term stops at SIGTERM, until-killed ignores it")
	signals := flags.String("signal-parent", "", "send the parent these signals, each after its wait, such as INT:400,INT:400: with --start hang once it hangs, else once its standard input closed")
	dying := flags.Int("leaves-dying", 0, "once its standard input closed, leave a process in its process group that has ended but isn't collected for this many milliseconds, and let the helper that holds it send the signals of --signal-parent")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *bulk < 0 || *bulkBad < 0 || *dying < 0 {
		return usageError()
	}
	if _, err := parseSignals(*signals); err != nil || (*goesOn != "" && *goesOn != "until-term" && *goesOn != "until-killed") {
		return usageError()
	}
	f := &fake{logPath: *logPath, toolPath: *toolPath, crashOn: *crashOn, bulk: *bulk, bulkBad: *bulkBad, goesOn: *goesOn != "", signals: *signals, dying: *dying}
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
		go f.signalParent(os.Getppid())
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
		fmt.Println("this is not JSON-RPC")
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
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		go func() {
			if reply := f.handle(line, ""); reply != nil {
				write(reply)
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
		if err := syscall.Kill(parent, s.signal); err != nil {
			f.note("signal the parent: %v", err)
			return
		}
		f.note("sent the parent %s", s.signal)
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

func (f *fake) handle(line []byte, token string) []byte {
	var msg message
	if err := json.Unmarshal(line, &msg); err != nil {
		f.note("unreadable message: %v", err)
		return nil
	}
	if len(msg.ID) == 0 {
		f.note("notification %s", msg.Method)
		return nil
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
			"protocolVersion": params.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "zest-mcp-fake", "version": "1.0.0"},
		})
	case "ping":
		return result(msg.ID, map[string]any{})
	case "tools/list":
		f.note("tools/list")
		list, err := f.toolList()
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
		f.note("call %s %s", params.Name, arguments)
		if params.Name == f.crashOn {
			f.note("crashing on %s", params.Name)
			os.Exit(exitRefused)
		}
		return f.call(msg.ID, params, token)
	}
	return failure(msg.ID, -32601, "no method "+msg.Method)
}

func (f *fake) toolList() ([][]byte, error) {
	var list [][]byte
	all := tools()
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
		{"name": "huge", "description": "Answers with the given number of bytes of text.", "inputSchema": object(map[string]any{"bytes": map[string]any{"type": "integer"}, "text": map[string]any{"type": "string"}, "at": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}}, "bytes")},
		{"name": "invalid", "description": "Answers with a reply that breaks the protocol.", "inputSchema": object(map[string]any{})},
		{"name": "dotted.name", "description": "A tool whose name the API can't take.", "inputSchema": object(map[string]any{})},
	}
}

func (f *fake) call(id jsontext.Value, params callParams, token string) []byte {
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
		if token != "" {
			out += "\nsigned in with " + token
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
		return text("fail: the fake tool failed on purpose", true)
	case "huge":
		n, ok := params.Arguments["bytes"].(float64)
		if !ok || n < 0 || n > maxHugeBytes {
			return text("huge: bytes must be a number from 0 to "+strconv.Itoa(maxHugeBytes), true)
		}
		const head, tail = "HUGE-START\n", "\nHUGE-END"
		fill := max(int(n)-len(head)-len(tail), 0)
		out := []byte(head + strings.Repeat("x", fill) + tail)
		placed, problem := placeText(out, params.Arguments)
		if problem != "" {
			return text("huge: "+problem, true)
		}
		return text(string(placed), false)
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

type grant struct {
	challenge string
	redirect  string
}

type server struct {
	*fake
	open     bool
	status   int
	base     string
	life     time.Duration
	clientID string
	secret   string
	mu       sync.Mutex
	issued   int
	tokens   int
	clients  map[string]bool
	codes    map[string]grant
	access   map[string]time.Time
	refresh  map[string]bool
	moved    bool
}

func serveHTTP(args []string) int {
	flags := flag.NewFlagSet("http", flag.ContinueOnError)
	logPath := flags.String("log", "", "append what happens to this file")
	addr := flags.String("addr", "127.0.0.1:0", "address to listen on")
	life := flags.Int("token-life", 3600, "seconds an access token lasts")
	clientID := flags.String("client-id", "", "accept only this pre-registered client, with no dynamic registration")
	secret := flags.String("client-secret", "", "the secret the pre-registered client must send")
	movedRefresh := flags.Bool("refresh-redirect", false, "answer a refresh_token grant with a redirect to /token-moved")
	open := flags.Bool("open", false, "serve MCP requests without sign-in")
	crashOn := flags.String("crash-on", "", "exit at once, without answering, when this tool is called")
	status := flags.Int("status", 0, "answer every MCP request with this HTTP status and a plain-text body")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *life < 1 || (*secret != "" && *clientID == "") || (*status != 0 && (*status < 400 || *status > 599)) {
		return usageError()
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	s := &server{
		fake:     &fake{logPath: *logPath, crashOn: *crashOn},
		open:     *open,
		status:   *status,
		base:     "http://" + listener.Addr().String(),
		life:     time.Duration(*life) * time.Second,
		clientID: *clientID,
		secret:   *secret,
		clients:  map[string]bool{*clientID: *clientID != ""},
		codes:    map[string]grant{},
		access:   map[string]time.Time{},
		refresh:  map[string]bool{},
		moved:    *movedRefresh,
	}
	mux := http.NewServeMux()
	mux.HandleFunc(mcpPath, s.mcp)
	mux.HandleFunc("GET "+resourcePath, s.resource)
	mux.HandleFunc("GET "+issuerPath, s.issuer)
	if *clientID == "" {
		mux.HandleFunc("POST /register", s.register)
	}
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("POST /token-moved", s.tokenMoved)
	s.note("started http %s", s.base)
	fmt.Printf("listening on %s%s\n", s.base, mcpPath)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(listener); err != nil {
		fmt.Fprintf(os.Stderr, "zest-mcp-fake: %v\n", err)
		return 1
	}
	return 0
}

func (s *server) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "only POST", http.StatusMethodNotAllowed)
		return
	}
	if s.status != 0 {
		s.note("answered HTTP %d", s.status)
		http.Error(w, "failing on purpose", s.status)
		return
	}
	token, ok := s.bearer(r)
	if !ok && !s.open {
		s.note("unauthorized request")
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s%s"`, s.base, resourcePath))
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	reply := s.handle(body, token)
	if reply == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(reply); err != nil {
		s.note("write reply: %v", err)
	}
}

func (s *server) bearer(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, known := s.access[token]
	return token, known && time.Now().Before(expires)
}

func (s *server) resource(w http.ResponseWriter, _ *http.Request) {
	s.json(w, http.StatusOK, map[string]any{"resource": s.base + mcpPath, "authorization_servers": []string{s.base}})
}

func (s *server) issuer(w http.ResponseWriter, _ *http.Request) {
	meta := map[string]any{
		"issuer":                                s.base,
		"authorization_endpoint":                s.base + "/authorize",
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
	case q.Get("resource") != s.base+mcpPath:
		http.Error(w, "the resource must be "+s.base+mcpPath, http.StatusBadRequest)
		return
	}
	code := rand.Text()
	s.mu.Lock()
	s.codes[code] = grant{challenge: q.Get("code_challenge"), redirect: redirect.String()}
	s.mu.Unlock()
	s.note("authorized %s", q.Get("client_id"))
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
	access, refresh := "access-"+strconv.Itoa(s.tokens), "refresh-"+strconv.Itoa(s.tokens)
	s.access[access] = time.Now().Add(s.life)
	s.refresh[refresh] = true
	s.note("token %s by %s", access, r.PostForm.Get("grant_type"))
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
