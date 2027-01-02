package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const awayWait = time.Second

type (
	awayMsg    struct{}
	handledMsg struct{ handled chan struct{} }
)

type unicodeMode struct {
	reported bool
	wasOn    atomic.Bool
}

func (u *unicodeMode) note(msg tea.ModeReportMsg) {
	if msg.Mode != ansi.ModeUnicodeCore || u.reported {
		return
	}
	u.reported = true
	u.wasOn.Store(msg.Value == ansi.ModeSet)
}

func (u *unicodeMode) putBack(out io.Writer) error {
	if !u.wasOn.Load() {
		return nil
	}
	if out == nil {
		out = os.Stdout
	}
	if _, err := io.WriteString(out, ansi.SetModeUnicodeCore); err != nil {
		return fmt.Errorf("turning the terminal's Unicode mode on again: %w", err)
	}
	return nil
}

func (m *model) holdTerminal(p *tea.Program) {
	m.restoreTerminal = func() error {
		m.typedInput.resume()
		return p.RestoreTerminal()
	}
	m.releaseTerminal = func() error {
		handled := make(chan struct{})
		p.Send(awayMsg{})
		p.Send(handledMsg{handled: handled})
		waitFor(handled, awayWait)
		m.typedInput.release()
		if err := p.ReleaseTerminal(); err != nil {
			m.typedInput.resume()
			return err
		}
		if m.output != nil {
			if err := m.output.clearTab(); err != nil {
				return errors.Join(err, m.restoreTerminal())
			}
		}
		return m.unicode.putBack(m.cfg.Out)
	}
}

func (m *model) backFromAway() {
	m.away = false
	m.blankAbove = false
}
