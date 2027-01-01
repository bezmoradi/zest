package main

import "golang.org/x/sys/unix"

const (
	getTermios      = unix.TIOCGETA
	setTermios      = unix.TIOCSETA
	setTermiosFlush = unix.TIOCSETAF
	noControlKey    = 0xff
	fullLine        = 1023
)

var suspendKeys = []int{unix.VSUSP, unix.VDSUSP}
