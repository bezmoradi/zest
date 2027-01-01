package tui

import (
	"io"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	cursorHalf = 600 * time.Millisecond

	hiddenCursorShape    = tea.CursorUnderline
	hiddenCursorSequence = "\x1b[4 q"
)

var cursorSequence = regexp.MustCompile(`\x1b\[(?:\?25[hl]|[0-9]+ q)`)

type inputCursor struct {
	hidden bool
	since  time.Time
}

func (c *inputCursor) show() {
	c.hidden, c.since = false, time.Now()
}

func (c *inputCursor) blink() {
	if time.Since(c.since) >= cursorHalf {
		c.hidden, c.since = !c.hidden, time.Now()
	}
}

func (c *inputCursor) style(cursor *tea.Cursor) {
	cursor.Blink = false
	if c.hidden {
		cursor.Shape = hiddenCursorShape
	}
}

type terminalFile interface {
	io.ReadWriteCloser
	Fd() uintptr
}

type terminalOutput struct {
	terminalFile
	mu       sync.Mutex
	placed   bool
	hidden   bool
	tab      atomic.Int32
	tabShown tabState
}

func (o *terminalOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := o.terminalFile.Write(cursorSequence.ReplaceAllFunc(p, o.translate)); err != nil {
		return 0, err
	}
	if err := o.writeTabState(); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (o *terminalOutput) translate(sequence []byte) []byte {
	switch string(sequence) {
	case ansi.ShowCursor:
		o.placed = true
		if o.hidden {
			return []byte(ansi.HideCursor)
		}
	case ansi.HideCursor:
		o.placed = false
	case hiddenCursorSequence:
		o.hidden = true
		return []byte(ansi.HideCursor)
	default:
		back := o.hidden && o.placed
		o.hidden = false
		if back {
			return []byte(string(sequence) + ansi.ShowCursor)
		}
	}
	return sequence
}
