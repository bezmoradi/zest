package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	crossedKind       = "http-crossed-tunnels"
	tunnelOpen        = "HTTP/1.1 200 OK\r\n\r\n"
	sharedTunnel      = 1
	requestHeldBack   = 2
	requestCutOff     = 3
	tunnelAfterCut    = 3
	longestTunnelWait = 30 * time.Second
)

type crossedTunnels struct {
	unreachable
	mu      sync.Mutex
	tunnels int
	asked   chan struct{}
	failed  chan struct{}
}

func newCrossedTunnels(api unreachable) func(net.Conn) error {
	crossed := &crossedTunnels{unreachable: api, asked: make(chan struct{}), failed: make(chan struct{})}
	return crossed.answer
}

func (c *crossedTunnels) answer(conn net.Conn) error {
	if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
		return err
	}
	tunnel := c.nextTunnel()
	if tunnel != sharedTunnel {
		if err := await(c.failed, "a tunnel to be asked for after the shared one was cut"); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(conn, tunnelOpen); err != nil {
		return err
	}
	inside := tls.Server(conn, c.tls)
	requests := bufio.NewReader(inside)
	for request := 1; ; request++ {
		req, err := http.ReadRequest(requests)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		switch {
		case tunnel == sharedTunnel && request == requestHeldBack:
			if err := await(c.asked, "a second tunnel to be asked for"); err != nil {
				return err
			}
		case tunnel == sharedTunnel && request == requestCutOff:
			return nil
		}
		if err := c.forward(inside, req, body); err != nil {
			return err
		}
	}
}

func (c *crossedTunnels) nextTunnel() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tunnels++
	switch c.tunnels {
	case sharedTunnel + 1:
		close(c.asked)
	case tunnelAfterCut:
		close(c.failed)
	}
	return c.tunnels
}

func await(happened <-chan struct{}, what string) error {
	select {
	case <-happened:
		return nil
	case <-time.After(longestTunnelWait):
		return fmt.Errorf("waited %s for %s", longestTunnelWait, what)
	}
}
