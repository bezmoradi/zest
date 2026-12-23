package main

import (
	"cmp"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
)

type serverStop struct {
	position int
	name     string
	kill     func() error
	stopping bool
}

func (k *killSwitch) serverStarted(position int, name string, kill func() error) mcp.Watch {
	s := &serverStop{position: position, name: name, kill: kill}
	if !k.keepServer(s) {
		k.noteFailure(kill())
		return mcp.Watch{Stopping: func() {}, Gone: func() {}}
	}
	return mcp.Watch{
		Stopping: func() { k.serverStopping(s) },
		Gone: func() {
			k.mu.Lock()
			defer k.mu.Unlock()
			k.servers = slices.DeleteFunc(k.servers, func(other *serverStop) bool { return other == s })
		},
	}
}

func (k *killSwitch) keepServer(s *serverStop) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.endServers {
		return false
	}
	k.servers = append(k.servers, s)
	return true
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
	stderr, names := k.startOffer()
	if len(names) == 0 {
		return
	}
	err := printNotice(stderr, newSanitizer().Sanitize(stoppingServers(names)))
	k.mu.Lock()
	defer k.mu.Unlock()
	k.offered = err == nil
	k.noticeErr = err
}

func (k *killSwitch) startOffer() (io.Writer, []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.offering || k.endServers {
		return nil, nil
	}
	stopping := slices.DeleteFunc(slices.Clone(k.servers), func(s *serverStop) bool { return !s.stopping })
	slices.SortStableFunc(stopping, func(a, b *serverStop) int { return cmp.Compare(a.position, b.position) })
	var names []string
	for _, s := range stopping {
		if !slices.Contains(names, s.name) {
			names = append(names, s.name)
		}
	}
	k.offering = len(names) > 0
	return k.leaving, names
}

func (k *killSwitch) takeOffer() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.offered || k.endServers {
		return false
	}
	k.endServers = true
	k.tookOffer = true
	return true
}

func (k *killSwitch) endedByOffer() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tookOffer
}

func (k *killSwitch) fireServers() {
	k.mu.Lock()
	kills := make([]func() error, 0, len(k.servers))
	for _, s := range k.servers {
		kills = append(kills, s.kill)
	}
	k.mu.Unlock()
	k.start(kills)
}

func stoppingServers(names []string) string {
	if len(names) == 1 {
		return "stopping the MCP server " + names[0] + "; press Ctrl+C to end it at once"
	}
	last := len(names) - 1
	return "stopping the MCP servers " + strings.Join(names[:last], ", ") + " and " + names[last] + "; press Ctrl+C to end them at once"
}

type loggedNotices struct {
	w      io.Writer
	failed func(error)
}

func (l loggedNotices) Write(p []byte) (int, error) {
	if _, err := l.w.Write(p); err != nil {
		l.failed(err)
	}
	return len(p), nil
}
