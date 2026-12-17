package domain

import (
	"fmt"
	"time"
)

const (
	BackgroundBufferBytes = 1 << 20
	BackgroundReadBytes   = 32 << 10
)

type BackgroundShell struct {
	ID         string
	Command    string
	PGID       int
	Started    time.Time
	Running    bool
	End        string
	LastOutput time.Time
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
