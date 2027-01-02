package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	prompter "github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const terminalModesOff = "\x1b[m\x1b[?25h\x1b[?2004l\x1b[?1004l\x1b[<u\x1b[>4;0m\x1b[0 q\x1b]7501;state=clear\x1b\\\r\n"

type terminalState struct {
	fd    int
	saved *unix.Termios
	out   io.Writer
}

var (
	savedTerminal atomic.Pointer[terminalState]
	terminalModes atomic.Bool
	promptOpen    atomic.Bool
)

type failureRecorder struct {
	to  io.Writer
	err error
}

func (r *failureRecorder) Write(p []byte) (int, error) {
	n, err := r.to.Write(p)
	if err != nil && r.err == nil {
		r.err = err
	}
	return n, err
}

func failedWrite(err error) bool {
	pathErr, ok := errors.AsType[*fs.PathError](err)
	return ok && pathErr.Op == "write"
}

func readerGone(err error) bool {
	return failedWrite(err) && errors.Is(err, syscall.EPIPE)
}

func endEchoedKeyLine(stderr, out io.Writer) error {
	f, ok := stderr.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) || terminalModes.Load() || promptOpen.Load() {
		return nil
	}
	now, err := unix.IoctlGetTermios(int(f.Fd()), getTermios)
	if err != nil {
		return fmt.Errorf("reading the terminal's settings: %w", err)
	}
	if now.Lflag&unix.ECHO == 0 {
		return nil
	}
	_, err = io.WriteString(out, "\n")
	return err
}

func openTerminal(what, otherwise string) (*os.File, error) {
	tty, err := prompter.Open()
	switch {
	case errors.Is(err, permission.ErrInBackground):
		return nil, usageError{what + ", and it is running in the background here; run it in the foreground" + otherwise}
	case errors.Is(err, permission.ErrNoChannel):
		return nil, usageError{what + ", and there is none here; run it in a terminal" + otherwise}
	}
	return tty, err
}

func terminalAtHand() bool {
	tty, err := prompter.Open()
	return err == nil && tty.Close() == nil
}

func isTerminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

func windowColumns(out io.Writer) (columns int, ok bool) {
	f, isFile := out.(*os.File)
	if !isFile || !isTerminal(f) {
		return 0, false
	}
	size, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 {
		return 0, false
	}
	return int(size.Col), true
}

func saveTerminal(stdin io.Reader, stdout io.Writer) error {
	in, ok := stdin.(*os.File)
	if !ok || !term.IsTerminal(in.Fd()) {
		return nil
	}
	fd := int(in.Fd())
	saved, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return fmt.Errorf("reading the terminal's settings: %w", err)
	}
	state := &terminalState{fd: fd, saved: saved}
	if out, ok := stdout.(*os.File); ok && term.IsTerminal(out.Fd()) {
		state.out = out
	}
	savedTerminal.Store(state)
	return nil
}

func withTerminalModes(run func() error) error {
	terminalModes.Store(true)
	defer terminalModes.Store(false)
	return run()
}

func restoreTerminal() error {
	state := savedTerminal.Load()
	if state == nil {
		return nil
	}
	var err error
	if serr := unix.IoctlSetTermios(state.fd, setTermios, state.saved); serr != nil {
		err = fmt.Errorf("restoring the terminal's settings: %w", serr)
	}
	if state.out != nil && terminalModes.Load() {
		if _, werr := io.WriteString(state.out, terminalModesOff); werr != nil {
			err = errors.Join(err, fmt.Errorf("turning off the terminal UI's modes: %w", werr))
		}
	}
	return err
}

func hurriedRestore() error {
	restored := make(chan error, 1)
	go func() { restored <- restoreTerminal() }()
	select {
	case err := <-restored:
		return err
	case <-time.After(unreadAfter):
		return fmt.Errorf("giving the terminal back: %w", errUnread)
	}
}

func restoreTerminalOnPanic() {
	r := recover()
	if r == nil {
		return
	}
	if err := restoreTerminal(); err != nil {
		fmt.Fprintf(os.Stderr, "zest: %v\n", err)
	}
	panic(r)
}

var errNoJobControl = errors.New("it wasn't started from a shell with job control")

func underJobControl() error {
	parent := os.Getppid()
	parentGroup, err := unix.Getpgid(parent)
	if err != nil {
		return fmt.Errorf("reading the process group of its parent: %w", err)
	}
	if parentGroup == unix.Getpgrp() {
		return errNoJobControl
	}
	session, err := unix.Getsid(0)
	if err != nil {
		return fmt.Errorf("reading its session: %w", err)
	}
	parentSession, err := unix.Getsid(parent)
	if err != nil {
		return fmt.Errorf("reading the session of its parent: %w", err)
	}
	if parentSession != session {
		return errNoJobControl
	}
	return nil
}
