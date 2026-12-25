package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"time"
)

const (
	holdFlag  = "--hold-until"
	holdLimit = 45 * time.Second
	holdPoll  = 20 * time.Millisecond
)

func holdAnswers(args []string) int {
	if len(args) < 3 || args[0] == "" || args[1] != "--" {
		return fail(errors.New("usage: zest-split-proxy --hold-until FILE -- PROGRAM ARGS"))
	}
	upstream, err := upstreamURL(baseURLName)
	if err != nil {
		return fail(err)
	}
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
		},
		ModifyResponse: func(*http.Response) error {
			return waitForFile(args[0])
		},
	}
	code, err := runBehind(proxy, func(address string) (int, error) {
		cmd := exec.Command(args[2], args[3:]...)
		cmd.Env = withVariable(os.Environ(), baseURLName, address)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return exitCode(cmd.Run())
	})
	if err != nil {
		return fail(err)
	}
	return code
}

func waitForFile(path string) error {
	for deadline := time.Now().Add(holdLimit); ; time.Sleep(holdPoll) {
		_, err := os.Stat(path)
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s wasn't there after %s", path, holdLimit)
		}
	}
}
