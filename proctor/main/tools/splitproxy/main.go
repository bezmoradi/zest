package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const (
	toolFailed   = 125
	largestWrite = 7
	readSize     = 32 << 10
	baseURLName  = "ANTHROPIC_BASE_URL"
)

var hopHeaders = []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

type summary struct {
	Writes       int `json:"writes"`
	LargestWrite int `json:"largest_write"`
}

type splitter struct {
	upstream  *url.URL
	transport *http.Transport
	mu        sync.Mutex
	stats     summary
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == archiveFlag {
		return breakArchive(args[1:])
	}
	if len(args) > 0 && args[0] == standInFlag {
		return runStandIn(args[1:])
	}
	if len(args) > 0 && args[0] == holdFlag {
		return holdAnswers(args[1:])
	}
	if len(args) > 0 && args[0] == localFlag {
		return answerLocally(args[1:])
	}
	summaryPath, zestArgs, err := parseArgs(args)
	if err != nil {
		return fail(err)
	}
	upstream, err := upstreamURL(baseURLName)
	if err != nil {
		return fail(err)
	}
	zest, err := siblingZest()
	if err != nil {
		return fail(err)
	}
	s := &splitter{
		upstream:  upstream,
		transport: &http.Transport{Proxy: nil, DisableCompression: true, ForceAttemptHTTP2: true},
	}
	code, err := runBehind(s, func(address string) (int, error) {
		cmd := exec.Command(zest, zestArgs...)
		cmd.Env = withVariable(os.Environ(), baseURLName, address)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return exitCode(cmd.Run())
	})
	if err != nil {
		return fail(err)
	}
	if err := s.writeSummary(summaryPath); err != nil {
		return fail(err)
	}
	return code
}

func runBehind(proxy http.Handler, program func(address string) (int, error)) (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("listening: %w", err)
	}
	server := &http.Server{Handler: proxy}
	served := make(chan error, 1)
	go func() { served <- server.Serve(ln) }()
	code, runErr := program("http://" + ln.Addr().String())
	if runErr != nil {
		runErr = fmt.Errorf("running the program: %w", runErr)
	}
	closeErr := server.Close()
	if closeErr != nil {
		closeErr = fmt.Errorf("closing the proxy: %w", closeErr)
	}
	serveErr := <-served
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	} else {
		serveErr = fmt.Errorf("serving the program: %w", serveErr)
	}
	return code, errors.Join(serveErr, runErr, closeErr)
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "zest-split-proxy: %v\n", err)
	return toolFailed
}

func parseArgs(args []string) (string, []string, error) {
	if len(args) < 3 || args[0] != "--summary" || args[1] == "" || args[2] != "--" {
		return "", nil, errors.New("usage: zest-split-proxy --summary FILE -- ZEST-ARGS, zest-split-proxy --archive cut|stall -- PROGRAM ARGS, zest-split-proxy --hold-until FILE -- PROGRAM ARGS, zest-split-proxy --local CONFIG -- PROGRAM ARGS, or zest-split-proxy --stand-in KIND -- PROGRAM ARGS")
	}
	return args[1], args[3:], nil
}

func upstreamURL(name string) (*url.URL, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return nil, fmt.Errorf("%s isn't set", name)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s is %q, not an http or https URL with a host and no query", name, raw)
	}
	return u, nil
}

func siblingZest() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding this program: %w", err)
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return "", fmt.Errorf("resolving this program: %w", err)
	}
	zest := filepath.Join(filepath.Dir(self), "zest")
	info, err := os.Stat(zest)
	if err != nil {
		return "", fmt.Errorf("no zest beside this program: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("%s is not an executable file", zest)
	}
	return zest, nil
}

func withVariable(env []string, name, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return append(out, name+"="+value)
}

func exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 0, err
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal()), nil
	}
	return exit.ExitCode(), nil
}

func (s *splitter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target := *s.upstream
	target.Path = strings.TrimSuffix(target.Path, "/") + r.URL.Path
	target.RawPath = ""
	target.RawQuery = r.URL.RawQuery
	out, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	out.ContentLength = r.ContentLength
	out.Header = r.Header.Clone()
	removeHopHeaders(out.Header)
	resp, err := s.transport.RoundTrip(out)
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "zest-split-proxy: closing the answer to %s %s: %v\n", r.Method, r.URL.Path, err)
		}
	}()
	header := w.Header()
	maps.Copy(header, resp.Header)
	removeHopHeaders(header)
	w.WriteHeader(resp.StatusCode)
	if err := s.split(w, resp.Body); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (s *splitter) refuse(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return
	}
	fmt.Fprintf(os.Stderr, "zest-split-proxy: forwarding %s %s: %v\n", r.Method, r.URL.Path, err)
	http.Error(w, "zest-split-proxy: "+err.Error(), http.StatusBadGateway)
}

func removeHopHeaders(h http.Header) {
	for _, value := range h.Values("Connection") {
		for name := range strings.SplitSeq(value, ",") {
			h.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range hopHeaders {
		h.Del(name)
	}
}

func (s *splitter) split(w http.ResponseWriter, body io.Reader) error {
	rc := http.NewResponseController(w)
	buf := make([]byte, readSize)
	size := 1
	for {
		n, readErr := body.Read(buf)
		for chunk := buf[:n]; len(chunk) > 0; {
			piece := chunk[:min(size, len(chunk))]
			if _, err := w.Write(piece); err != nil {
				return fmt.Errorf("writing to zest: %w", err)
			}
			if err := rc.Flush(); err != nil {
				return fmt.Errorf("flushing to zest: %w", err)
			}
			s.count(len(piece))
			chunk = chunk[len(piece):]
			size = size%largestWrite + 1
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("reading the upstream body: %w", readErr)
		}
	}
}

func (s *splitter) count(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stats.Writes++
	s.stats.LargestWrite = max(s.stats.LargestWrite, n)
}

func (s *splitter) writeSummary(path string) error {
	s.mu.Lock()
	stats := s.stats
	s.mu.Unlock()
	encoded, err := json.Marshal(stats, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encoding the summary: %w", err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing the summary: %w", err)
	}
	return nil
}
