package main

import "golang.org/x/sys/unix"

const (
	getTermios      = unix.TCGETS
	setTermios      = unix.TCSETS
	setTermiosFlush = unix.TCSETSF
	noControlKey    = 0
	fullLine        = 4095
)

var suspendKeys = []int{unix.VSUSP}
