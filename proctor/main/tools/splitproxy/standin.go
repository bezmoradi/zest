package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
)

const (
	standInFlag      = "--stand-in"
	proxyName        = "HTTPS_PROXY"
	openAIBaseName   = "OPENAI_BASE_URL"
	releasesName     = "ZEST_RELEASES_URL"
	aroundName       = "NO_PROXY"
	unreachableAPI   = "https://api.invalid"
	unreachableSite  = "https://releases.invalid/latest"
	proxyLogin       = "stand-in-user:stand-in-password@"
	socksRequestSize = 512
	tunnelRefused    = "HTTP/1.1 502 Bad Gateway\r\n\r\n"
)

type standIn struct {
	proxy    string
	login    string
	certFile string
	apiAside bool
	plain    bool
	answer   func(conn net.Conn) error
}

var standIns = map[string]standIn{
	"socks-login-refused": {proxy: "socks5", login: proxyLogin, answer: socks("\x05\x02", "\x01\x01")},
	"socks-wants-login":   {proxy: "socks5", answer: socks("\x05\xff")},
	"socks-not-allowed":   {proxy: "socks5h", answer: socks("\x05\x00", "\x05\x02\x00\x01\x00\x00\x00\x00\x00\x00")},
	"socks-unreachable":   {proxy: "socks5", answer: socks("\x05\x00", "\x05\x04\x00\x01\x00\x00\x00\x00\x00\x00")},
	"socks-speaks-http":   {proxy: "socks5", answer: socks("HTTP/1.1 400 Bad Request\r\n\r\n")},
	"socks-silent":        {proxy: "socks5", answer: silent},
	"http-silent":         {proxy: "http", answer: silent},
	"http-silent-aside":   {proxy: "http", answer: silent, apiAside: true},
	"http-wants-login":    {proxy: "http", answer: overHTTP("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")},
	"http-login-refused":  {proxy: "http", login: proxyLogin, answer: overHTTP("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")},
	"http-unreachable":    {proxy: "http", answer: overHTTP(tunnelRefused)},
	"http-speaks-junk":    {proxy: "http", answer: overHTTP("HTTP/1.1 \x1b[31m\r\n\r\n")},
	"http-bad-length":     {proxy: "http", answer: overHTTP("HTTP/1.1 200 OK\r\nContent-Length: x\r\n\r\n")},
	"http-fails-once":     {proxy: "http", answer: failsOnce()},
	"http-hangs-up":       {proxy: "http", answer: overHTTP("")},
	"http-hangs-up-aside": {proxy: "http", answer: overHTTP(""), apiAside: true},
	"http-sites":          {plain: true, answer: newSites()},
	"api-late-key":        {answer: echoKeyAfterNotModified},
	"api-long-event":      {answer: longEvent(3 << 20)},
	"api-endless-event":   {answer: longEvent(17 << 20)},
}

func socks(answers ...string) func(net.Conn) error {
	return func(conn net.Conn) error {
		request := make([]byte, socksRequestSize)
		for _, answer := range answers {
			if _, err := conn.Read(request); err != nil {
				return err
			}
			if _, err := io.WriteString(conn, answer); err != nil {
				return err
			}
		}
		return nil
	}
}

func overHTTP(answer string) func(net.Conn) error {
	return func(conn net.Conn) error {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return err
		}
		_, err := io.WriteString(conn, answer)
		return err
	}
}

func failsOnce() func(net.Conn) error {
	var failed atomic.Bool
	refuse, open := overHTTP(tunnelRefused), overHTTP(tunnelOpen)
	return func(conn net.Conn) error {
		if !failed.Swap(true) {
			return refuse(conn)
		}
		if err := open(conn); err != nil {
			return err
		}
		return silent(conn)
	}
}

func silent(conn net.Conn) error {
	_, err := io.Copy(io.Discard, conn)
	return err
}

func echoKeyAfterNotModified(conn net.Conn) error {
	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, req.Body); err != nil {
		return err
	}
	key := req.Header.Get("X-Api-Key") + strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	_, err = fmt.Fprintf(conn, "HTTP/1.1 304 Not Modified\r\n\r\n{\"queued\": %q}", key)
	return err
}

func longEvent(size int) func(net.Conn) error {
	return func(conn net.Conn) error {
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			return err
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n"); err != nil {
			return err
		}
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_long","type":"message","role":"assistant","model":"claude-opus-5-6","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":12,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"` + strings.Repeat("x", size) + `"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Read the long event."}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":9}}`,
			`{"type":"message_stop"}`,
		} {
			if _, err := io.WriteString(conn, "data: "+event+"\n\n"); err != nil {
				return err
			}
		}
		return nil
	}
}

func runStandIn(args []string) int {
	if len(args) < 3 || args[1] != "--" {
		return fail(errors.New("usage: zest-split-proxy --stand-in KIND -- PROGRAM ARGS"))
	}
	kind, known := standIns[args[0]]
	answerer, tunnels := tunnelled[args[0]]
	switch {
	case tunnels:
		made, remove, err := newTunnelled(answerer)
		if err != nil {
			return fail(err)
		}
		defer func() {
			if err := remove(); err != nil {
				fmt.Fprintf(os.Stderr, "zest-split-proxy: removing the certificate file: %v\n", err)
			}
		}()
		kind = made
	case !known:
		return fail(fmt.Errorf("no stand-in %q; they are %s, %s", args[0], strings.Join(slices.Sorted(maps.Keys(standIns)), ", "), strings.Join(slices.Sorted(maps.Keys(tunnelled)), ", ")))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(fmt.Errorf("listening: %w", err))
	}
	served := make(chan error, 1)
	go func() { served <- kind.serve(ln) }()
	cmd := exec.Command(args[2], args[3:]...)
	env, err := kind.environment(ln.Addr().String())
	if err != nil {
		return fail(errors.Join(err, ln.Close()))
	}
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	code, runErr := exitCode(cmd.Run())
	closeErr := ln.Close()
	if serveErr := <-served; !errors.Is(serveErr, net.ErrClosed) {
		return fail(fmt.Errorf("accepting a connection: %w", serveErr))
	}
	if runErr != nil {
		return fail(fmt.Errorf("running %s: %w", args[2], runErr))
	}
	if closeErr != nil {
		return fail(fmt.Errorf("closing the stand-in: %w", closeErr))
	}
	return code
}

func (s standIn) environment(address string) ([]string, error) {
	base, env := "http://"+address, os.Environ()
	if s.plain {
		return withVariable(env, plainProxyName, base), nil
	}
	if s.proxy != "" {
		base = unreachableAPI
		env = withVariable(withVariable(env, proxyName, s.proxy+"://"+s.login+address), releasesName, unreachableSite)
	}
	if s.certFile != "" {
		env = withVariable(env, certFileName, s.certFile)
	}
	if s.apiAside {
		api, err := upstreamURL(baseURLName)
		if err != nil {
			return nil, err
		}
		return withVariable(env, aroundName, api.Hostname()), nil
	}
	return withVariable(withVariable(env, baseURLName, base), openAIBaseName, base), nil
}

func (s standIn) serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			if err := errors.Join(s.answer(conn), conn.Close()); err != nil {
				fmt.Fprintf(os.Stderr, "zest-split-proxy: answering %s: %v\n", conn.RemoteAddr(), err)
			}
		}()
	}
}
