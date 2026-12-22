package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

const (
	archiveFlag     = "--archive"
	archiveSuffix   = ".tar.gz"
	releasesURLName = "ZEST_RELEASES_URL"
)

type halfBody struct {
	io.Reader
	body  io.Closer
	end   func() error
	bytes int64
}

func (h *halfBody) Read(p []byte) (int, error) {
	n, err := h.Reader.Read(p)
	if errors.Is(err, io.EOF) {
		fmt.Fprintf(os.Stderr, "zest-split-proxy: sent %d bytes of the archive, half of it\n", h.bytes)
		return n, h.end()
	}
	return n, err
}

func (h *halfBody) Close() error { return h.body.Close() }

func breakArchive(args []string) int {
	if len(args) < 3 || (args[0] != "cut" && args[0] != "stall") || args[1] != "--" {
		return fail(errors.New("usage: zest-split-proxy --archive cut|stall -- PROGRAM ARGS"))
	}
	stall := args[0] == "stall"
	releases, err := upstreamURL(releasesURLName)
	if err != nil {
		return fail(err)
	}
	upstream := &url.URL{Scheme: releases.Scheme, Host: releases.Host}
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode != http.StatusOK || !strings.HasSuffix(resp.Request.URL.Path, archiveSuffix) {
				return nil
			}
			half := resp.ContentLength / 2
			ctx := resp.Request.Context()
			resp.Body = &halfBody{Reader: io.LimitReader(resp.Body, half), body: resp.Body, bytes: half, end: func() error {
				if stall {
					<-ctx.Done()
				}
				return io.ErrUnexpectedEOF
			}}
			return nil
		},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(fmt.Errorf("listening: %w", err))
	}
	server := &http.Server{Handler: proxy}
	served := make(chan error, 1)
	go func() { served <- server.Serve(ln) }()
	releases.Scheme, releases.Host = "http", ln.Addr().String()
	code, runErr := runWithInterrupts(args[2:], releases.String())
	closeErr := server.Close()
	if serveErr := <-served; !errors.Is(serveErr, http.ErrServerClosed) {
		return fail(fmt.Errorf("serving the release: %w", serveErr))
	}
	if err := errors.Join(runErr, closeErr); err != nil {
		return fail(err)
	}
	return code
}

func runWithInterrupts(program []string, releasesURL string) (int, error) {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	cmd := exec.Command(program[0], program[1:]...)
	cmd.Env = withVariable(os.Environ(), releasesURLName, releasesURL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("starting %s: %w", program[0], err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case s := <-interrupts:
			if err := cmd.Process.Signal(s); err != nil {
				return 0, fmt.Errorf("passing %s on to %s: %w", s, program[0], err)
			}
		case err := <-done:
			return exitCode(err)
		}
	}
}
