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
)

const (
	standInFlag      = "--stand-in"
	proxyName        = "HTTPS_PROXY"
	openAIBaseName   = "OPENAI_BASE_URL"
	unreachableAPI   = "https://api.invalid"
	proxyLogin       = "stand-in-user:stand-in-password@"
	socksRequestSize = 512
)

type standIn struct {
	proxy  string
	login  string
	answer func(conn net.Conn) error
}

var standIns = map[string]standIn{
	"socks-login-refused": {proxy: "socks5", login: proxyLogin, answer: socks("\x05\x02", "\x01\x01")},
	"socks-wants-login":   {proxy: "socks5", answer: socks("\x05\xff")},
	"socks-not-allowed":   {proxy: "socks5h", answer: socks("\x05\x00", "\x05\x02\x00\x01\x00\x00\x00\x00\x00\x00")},
	"socks-unreachable":   {proxy: "socks5", answer: socks("\x05\x00", "\x05\x04\x00\x01\x00\x00\x00\x00\x00\x00")},
	"socks-speaks-http":   {proxy: "socks5", answer: socks("HTTP/1.1 400 Bad Request\r\n\r\n")},
	"http-wants-login":    {proxy: "http", answer: overHTTP("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")},
	"http-login-refused":  {proxy: "http", login: proxyLogin, answer: overHTTP("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")},
	"http-unreachable":    {proxy: "http", answer: overHTTP("HTTP/1.1 502 Bad Gateway\r\n\r\n")},
	"http-speaks-junk":    {proxy: "http", answer: overHTTP("HTTP/1.1 \x1b[31m\r\n\r\n")},
	"http-hangs-up":       {proxy: "http", answer: overHTTP("")},
	"api-late-key":        {answer: echoKeyAfterNotModified},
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

func runStandIn(args []string) int {
	if len(args) < 3 || args[1] != "--" {
		return fail(errors.New("usage: zest-split-proxy --stand-in KIND -- PROGRAM ARGS"))
	}
	kind, known := standIns[args[0]]
	if !known {
		return fail(fmt.Errorf("no stand-in %q; they are %s", args[0], strings.Join(slices.Sorted(maps.Keys(standIns)), ", ")))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(fmt.Errorf("listening: %w", err))
	}
	served := make(chan error, 1)
	go func() { served <- kind.serve(ln) }()
	cmd := exec.Command(args[2], args[3:]...)
	cmd.Env = kind.environment(ln.Addr().String())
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

func (s standIn) environment(address string) []string {
	base, env := "http://"+address, os.Environ()
	if s.proxy != "" {
		base = unreachableAPI
		env = withVariable(env, proxyName, s.proxy+"://"+s.login+address)
	}
	return withVariable(withVariable(env, baseURLName, base), openAIBaseName, base)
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
