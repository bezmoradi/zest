package services

import (
	"cmp"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

type helperRun struct {
	model        string
	tools        ports.ToolRegistry
	approver     permissionports.Approver
	sink         ports.EventSink
	system       string
	limits       domain.Limits
	parentCallID string
	neverAsks    string
	savedOutput  bool
	toolRecords  bool
}

func (rn *run) helper(h helperRun) *Runner {
	deps := Deps{
		Provider: rn.deps.Provider,
		Tools:    h.tools,
		Approver: h.approver,
		Sink:     h.sink,
		Hooks:    rn.deps.Hooks,
		Tracer:   rn.deps.Tracer,

		Instructions: rn.deps.Instructions,
	}
	cfg := Config{
		Model:                 cmp.Or(h.model, rn.cfg.Model),
		System:                h.system,
		MaxOutputTokens:       rn.maxOutputTokens,
		Limits:                h.limits,
		SessionID:             rn.cfg.SessionID,
		SessionRoot:           rn.cfg.SessionRoot,
		ReadTool:              true,
		Hooks:                 domain.BeforeToolHooks(rn.cfg.Hooks),
		ResendInterruptedOnce: rn.cfg.ResendInterruptedOnce,
		ContinueOutputLimit:   rn.cfg.ContinueOutputLimit,
		SummarizeAtLimit:      true,
		StopRepeats:           rn.cfg.StopRepeats,
		ParentCallID:          h.parentCallID,
		NeverAsks:             h.neverAsks,
		HiddenKeys:            rn.cfg.HiddenKeys,
	}
	cfg.LeftReadOnly = rn.readOnlyRun
	if h.toolRecords && rn.deps.Journal != nil {
		deps.Journal = toolJournal{inner: rn.deps.Journal, parentCall: h.parentCallID}
	}
	if h.savedOutput {
		deps.Outputs, cfg.SavedOutput = rn.deps.Outputs, rn.cfg.SavedOutput
	}
	return NewRunner(deps, cfg)
}
