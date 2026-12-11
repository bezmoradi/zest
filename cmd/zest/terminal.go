package main

import (
	"io"
	"os"

	"github.com/charmbracelet/x/term"
)

func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}
