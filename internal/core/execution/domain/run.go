package domain

import (
	"errors"
	"time"
)

var (
	ErrIsolationBroken = errors.New("isolation stopped")
	ErrCleanupFailed   = errors.New("cleaning up its processes failed")
)

type RunOptions struct {
	CallID         string
	Command        string
	Args           []string
	Stdin          []byte
	Dir            string
	Env            []string
	Timeout        time.Duration
	MaxOutputBytes int
	SaveOutput     func([]byte)
	Ended          func()
}

type Launch struct {
	CallID    string
	PGID      int
	StartTime time.Time
}

type Captured struct {
	Head  []byte
	Tail  []byte
	Total int64
}

func (c Captured) Truncated() bool {
	return c.Total > int64(len(c.Head)+len(c.Tail))
}

type RunResult struct {
	ExitCode  int
	Signal    string
	Stdout    Captured
	Stderr    Captured
	TimedOut  bool
	Cancelled bool
	Duration  time.Duration
}

type ShellInfo struct {
	Path    string
	Version string
}
