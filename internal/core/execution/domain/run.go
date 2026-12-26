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
	CaptureBytes   int
	SaveOutput     func([]byte)
	Ended          func()
}

type Launch struct {
	CallID    string
	ShellID   string
	PGID      int
	StartTime time.Time
}

type Captured struct {
	Head  []byte
	Tail  []byte
	Total int64
	Lines int64
}

func (c Captured) Truncated() bool {
	return c.Total > int64(len(c.Head)+len(c.Tail))
}

func (c Captured) CutTo(limit int) Captured {
	quarter := limit / 4
	if c.Total <= int64(2*quarter) {
		return Captured{Head: append(append([]byte(nil), c.Head...), c.Tail...), Total: c.Total, Lines: c.Lines}
	}
	rest := c.Tail
	if !c.Truncated() {
		rest = append(append([]byte(nil), c.Head...), c.Tail...)
	}
	return Captured{Head: c.Head[:quarter], Tail: rest[len(rest)-quarter:], Total: c.Total, Lines: c.Lines}
}

type RunResult struct {
	ExitCode  int
	Signal    string
	Stdout    Captured
	Stderr    Captured
	TimedOut  bool
	StillRuns bool
	Cancelled bool
	Duration  time.Duration

	StoppedLeftovers bool
}

type ShellInfo struct {
	Path    string
	Version string
}
