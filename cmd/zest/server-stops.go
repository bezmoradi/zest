package main

import (
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
)

type serverStop struct {
	name     string
	kill     func() error
	stopping bool
}

func (k *killSwitch) serverStarted(name string, kill func() error) mcp.Watch {
	s := &serverStop{name: name, kill: kill}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.exiting {
		if err := kill(); err != nil {
			k.failed = append(k.failed, err)
		}
		return mcp.Watch{Stopping: func() {}, Gone: func() {}}
	}
	k.servers = append(k.servers, s)
	return mcp.Watch{
		Stopping: func() { k.serverStopping(s) },
		Gone: func() {
			k.mu.Lock()
			defer k.mu.Unlock()
			k.servers = slices.DeleteFunc(k.servers, func(other *serverStop) bool { return other == s })
		},
	}
}

func (k *killSwitch) serverStopping(s *serverStop) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if s.stopping {
		return
	}
	s.stopping = true
	if k.leaving != nil {
		time.AfterFunc(stoppingNoticeAfter, k.offerForce)
	}
}

func (k *killSwitch) leave(stderr io.Writer) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.leaving != nil {
		return
	}
	k.leaving = stderr
	if slices.ContainsFunc(k.servers, func(s *serverStop) bool { return s.stopping }) {
		time.AfterFunc(stoppingNoticeAfter, k.offerForce)
	}
}

func (k *killSwitch) offerForce() {
	defer restoreTerminalOnPanic()
	k.mu.Lock()
	defer k.mu.Unlock()
	var names []string
	for _, s := range k.servers {
		if s.stopping && !slices.Contains(names, s.name) {
			names = append(names, s.name)
		}
	}
	if k.forceOffered || k.exiting || len(names) == 0 {
		return
	}
	k.forceOffered = true
	if err := printNotice(k.leaving, newSanitizer().Sanitize(stoppingServers(names))); err != nil {
		k.noticeErr = errors.Join(k.noticeErr, err)
	}
}

func stoppingServers(names []string) string {
	if len(names) == 1 {
		return "stopping the MCP server " + names[0] + "; press Ctrl+C to end it at once"
	}
	last := len(names) - 1
	return "stopping the MCP servers " + strings.Join(names[:last], ", ") + " and " + names[last] + "; press Ctrl+C to end them at once"
}

func (k *killSwitch) offeredForce() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.forceOffered
}
