package tui

import (
	"errors"
	"fmt"
	"io"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type tabState int32

const (
	tabCleared tabState = iota
	tabWorking
	tabNeedsApproval
	tabNeedsAnswer
	tabDone
	tabFailed
	tabIdle
)

const tabClearWait = time.Second

var errTabNotCleared = errors.New("the terminal took no output, so its tab can still show Zest's state")

func (s tabState) code() string {
	fields := ""
	switch s {
	case tabCleared:
		return "\x1b]7501;state=clear\x1b\\"
	case tabWorking:
		fields = "state=working"
	case tabNeedsApproval:
		fields = "state=blocked:kind=permission"
	case tabNeedsAnswer:
		fields = "state=blocked:kind=question"
	case tabDone:
		fields = "state=done"
	case tabFailed:
		fields = "state=error"
	case tabIdle:
		fields = "state=idle"
	}
	return "\x1b]7501;" + fields + ":app=zest\x1b\\"
}

func tabStateAfter(end agentdomain.RunEnd) tabState {
	switch end.Reason {
	case agentdomain.EndFinished, agentdomain.EndLimit:
		return tabDone
	case agentdomain.EndCancelled:
		return tabIdle
	}
	return tabFailed
}

func (m *model) tabState() tabState {
	switch {
	case m.quitting || m.away:
		return tabCleared
	case m.approval != nil && m.approval.kind == promptApproval:
		return tabNeedsApproval
	case m.approval != nil:
		return tabNeedsAnswer
	}
	for _, h := range m.held {
		switch h.msg.(type) {
		case approvalMsg:
			return tabNeedsApproval
		case questionMsg:
			return tabNeedsAnswer
		}
	}
	if m.works() || m.building != nil && !m.building.ended {
		return tabWorking
	}
	return m.lastEnd
}

func (o *terminalOutput) writeTabState() error {
	state := tabState(o.tab.Load())
	if state == o.tabShown {
		return nil
	}
	if _, err := io.WriteString(o.terminalFile, state.code()); err != nil {
		return fmt.Errorf("telling the terminal's tab what Zest does: %w", err)
	}
	o.tabShown = state
	return nil
}

func (o *terminalOutput) clearTab() error {
	o.tab.Store(int32(tabCleared))
	written := make(chan error, 1)
	go func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		written <- o.writeTabState()
	}()
	select {
	case err := <-written:
		return err
	case <-time.After(tabClearWait):
		return errTabNotCleared
	}
}
