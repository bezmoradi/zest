package services

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var _ ports.ReadOnlySwitch = (*Runner)(nil)

func (r *Runner) ReadOnly() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.readOnly
}

func (r *Runner) SetReadOnly(_ context.Context, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if on == r.readOnly {
		return nil
	}
	if len(r.messages) > 0 {
		if err := r.recordReadOnly(on); err != nil {
			return err
		}
	}
	r.readOnly = on
	r.readOnlySaid = len(r.messages) == 0
	return nil
}

func (r *Runner) recordPendingReadOnly() error {
	if r.readOnly == r.recordedReadOnly {
		return nil
	}
	return r.recordReadOnly(r.readOnly)
}

func (r *Runner) recordReadOnly(on bool) error {
	if r.deps.Journal != nil {
		if err := r.deps.Journal.Append(session.Entry{Type: session.RecordReadOnlyChanged, ReadOnly: on}); err != nil {
			return fmt.Errorf("recording the session journal: %w", err)
		}
	}
	r.recordedReadOnly = on
	return nil
}

func (rn *run) takeReadOnlyNotice() string {
	if rn.readOnlySaid {
		return ""
	}
	rn.readOnlySaid = true
	return domain.ReadOnlySwitched(rn.readOnlyRun, rn.offered)
}

func (r *Runner) offeredTools(specs []conversation.ToolSpec, mode domain.ToolMode) []conversation.ToolSpec {
	return domain.OfferedTools(specs, mode, r.liveSpec)
}

func (r *Runner) liveSpec(name string) (conversation.ToolSpec, bool) {
	tool, ok := r.deps.Tools.Lookup(name)
	if !ok {
		return conversation.ToolSpec{}, false
	}
	return tool.Spec(), true
}

func (rn *run) mode() domain.ToolMode {
	return domain.ToolMode{ReadOnly: rn.readOnlyRun, Builder: rn.builderRun}
}

func (r *Runner) toolMode() domain.ToolMode {
	return domain.ToolMode{ReadOnly: r.readOnly, Builder: r.builderOn}
}
