package domain

import (
	"fmt"
	"time"
)

const (
	BackgroundBufferBytes = 1 << 20
	BackgroundReadBytes   = 32 << 10
)

const (
	StoppedByTool = "stopped by shell_stop"
	StoppedAtEnd  = "stopped when the session ended"
)

type BackgroundShell struct {
	ID         string
	Command    string
	PGID       int
	Started    time.Time
	Running    bool
	End        string
	Exit       ShellExit
	LastOutput time.Time
}

type ShellExit struct {
	Code    int
	HasCode bool
	Signal  string
}

type ShellOutput struct {
	Shell   BackgroundShell
	Text    string
	Dropped int64
}

func ExitDescription(code int, signal string) string {
	if signal != "" {
		return "killed by " + signal
	}
	return fmt.Sprintf("exit code %d", code)
}
