package mcp

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/procgroup"
)

const (
	leaderPoll   = 20 * time.Millisecond
	leftoverPoll = 50 * time.Millisecond
)

type group struct {
	leader     *os.Process
	shut       func()
	shutErr    error
	serving    atomic.Bool
	watch      Watch
	registered chan struct{}
	stopOnce   sync.Once
	stopErr    error
	finished   chan struct{}

	mu        sync.Mutex
	forgotten bool
}

func newGroup(leader *os.Process, closeConn func() error) *group {
	g := &group{leader: leader, registered: make(chan struct{}), finished: make(chan struct{})}
	g.shut = sync.OnceFunc(func() {
		closed := make(chan struct{})
		defer close(closed)
		go g.finish(closed)
		g.shutErr = closeConn()
	})
	return g
}

func (g *group) close() error {
	g.shut()
	return g.shutErr
}

func (g *group) register(started func() Watch) {
	g.watch = started()
	close(g.registered)
}

func (g *group) finish(closed <-chan struct{}) {
	defer close(g.finished)
	g.awaitCollected(closed)
	g.stop()
	g.mu.Lock()
	g.forgotten = true
	g.mu.Unlock()
	<-g.registered
	g.watch.Gone()
}

func (g *group) awaitCollected(closed <-chan struct{}) {
	if !g.serving.Load() {
		<-closed
		return
	}
	for !errors.Is(g.leader.Signal(syscall.Signal(0)), os.ErrProcessDone) {
		select {
		case <-closed:
			return
		case <-time.After(leaderPoll):
		}
	}
}

func (g *group) abandon() {
	g.watch.Stopping()
	go g.shut()
	go g.stop()
}

func (g *group) ended() error {
	<-g.finished
	return g.stopErr
}

func (g *group) stop() {
	g.stopOnce.Do(func() { g.stopErr = g.stopLeftovers() })
}

func (g *group) stopLeftovers() error {
	if err := procgroup.Terminate(g.leader.Pid); err != nil {
		return g.stopError(err)
	}
	for deadline := time.Now().Add(leftoverGrace); time.Now().Before(deadline); time.Sleep(leftoverPoll) {
		alive, err := procgroup.Alive(g.leader.Pid)
		if err != nil {
			return g.stopError(err)
		}
		if !alive {
			return nil
		}
	}
	return g.signalKill()
}

func (g *group) kill() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.forgotten {
		return nil
	}
	go g.shut()
	return g.signalKill()
}

func (g *group) signalKill() error {
	if err := procgroup.Kill(g.leader.Pid); err != nil {
		return g.stopError(err)
	}
	return nil
}

func (g *group) stopError(err error) error {
	return fmt.Errorf("stopping what the server left running in process group %d: %w", g.leader.Pid, err)
}
