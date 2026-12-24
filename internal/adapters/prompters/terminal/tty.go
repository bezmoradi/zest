package terminal

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const ttyPath = "/dev/tty"

func Open() (*os.File, error) {
	tty, err := os.OpenFile(ttyPath, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrNoChannel, err)
	}
	if err := inForeground(int(tty.Fd())); err != nil {
		return nil, errors.Join(err, closeTTY(tty))
	}
	return tty, nil
}

func closeTTY(tty *os.File) error {
	if err := tty.Close(); err != nil {
		return fmt.Errorf("closing the terminal: %w", err)
	}
	return nil
}

func inForeground(fd int) error {
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil {
		return fmt.Errorf("reading which process group has the terminal: %w", err)
	}
	if group != unix.Getpgrp() {
		return fmt.Errorf("%w: %w", domain.ErrNoChannel, domain.ErrInBackground)
	}
	return nil
}

func discardTyped(fd int) error {
	for {
		if err := inForeground(fd); err != nil {
			return err
		}
		err := discardInput(fd)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return fmt.Errorf("discarding what was typed before the prompt: %w", err)
		}
		return nil
	}
}
