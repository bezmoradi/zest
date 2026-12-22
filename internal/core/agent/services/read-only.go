package services

import (
	"context"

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
		if _, err := r.deps.Journal.Append(session.Entry{Type: session.RecordReadOnlyChanged, ReadOnly: on}); err != nil {
			return r.unsaved(err)
		}
	}
	r.recordedReadOnly = on
	return nil
}

func (rn *run) usableTools(specs []conversation.ToolSpec, mode domain.ToolMode, web bool) string {
	var names []string
	if web {
		names = rn.deps.Provider.WebTools()
	}
	return domain.ToolNames(domain.AllowedTools(specs, mode, specOf(rn.deps.Tools)), names)
}

func specOf(tools ports.ToolRegistry) func(name string) (conversation.ToolSpec, bool) {
	return func(name string) (conversation.ToolSpec, bool) {
		tool, ok := tools.Lookup(name)
		if !ok {
			return conversation.ToolSpec{}, false
		}
		return tool.Spec(), true
	}
}

func (rn *run) mode() domain.ToolMode {
	return domain.ToolMode{ReadOnly: rn.readOnlyRun, Builder: rn.builderRun}
}
