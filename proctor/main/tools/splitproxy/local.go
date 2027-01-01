package main

import (
	"errors"
	"fmt"
	"net/http/httputil"
	"os"
	"os/exec"
	"strings"
)

const (
	localFlag    = "--local"
	localAddress = "LOCAL"
	settingsMode = 0o600
)

func answerLocally(args []string) int {
	if len(args) < 3 || args[0] == "" || args[1] != "--" {
		return fail(errors.New("usage: zest-split-proxy --local CONFIG -- PROGRAM ARGS"))
	}
	upstream, err := upstreamURL(baseURLName)
	if err != nil {
		return fail(err)
	}
	settings, err := os.ReadFile(args[0])
	if err != nil {
		return fail(fmt.Errorf("reading the config file: %w", err))
	}
	if !strings.Contains(string(settings), localAddress) {
		return fail(fmt.Errorf("%s has no %s to put the address in", args[0], localAddress))
	}
	proxy := &httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(upstream) }}
	code, err := runBehind(proxy, func(address string) (int, error) {
		if err := os.WriteFile(args[0], []byte(strings.ReplaceAll(string(settings), localAddress, address)), settingsMode); err != nil {
			return 0, fmt.Errorf("writing the config file: %w", err)
		}
		cmd := exec.Command(args[2], args[3:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return exitCode(cmd.Run())
	})
	if err != nil {
		return fail(err)
	}
	return code
}
