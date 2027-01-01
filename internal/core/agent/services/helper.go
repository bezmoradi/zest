package services

import (
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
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
	recordedAs   string
	instructions ports.ProjectInstructions
	loaded       domain.Instructions
	filters      bool
	findings     *findingsIntake
	answerBegun  func()
	beforeChange func() error
	followsMain  bool
}

func (rn *run) helper(h helperRun) *Runner {
	deps := Deps{
		Provider: rn.deps.Provider,
		Tools:    h.tools,
		Approver: h.approver,
		Sink:     h.sink,
		Hooks:    rn.deps.Hooks,
		Tracer:   rn.deps.Tracer,

		Instructions: h.instructions,

		Filters:   rn.deps.Filters,
		Checks:    rn.deps.Checks,
		Sanitizer: rn.deps.Sanitizer,

		DoorCommands: rn.deps.DoorCommands,
	}
	tools := h.tools.Specs()
	if rn.readOnlyRun {
		tools = domain.AllowedTools(tools, domain.ToolMode{ReadOnly: true}, specOf(h.tools))
	}
	if h.findings != nil {
		tools = append(tools, h.findings.tool.Spec())
	}
	model, followsSession := domain.HelperModel(h.model, rn.cfg.Model)
	cfg := Config{
		Model:                 model,
		System:                h.system,
		Tools:                 tools,
		MaxOutputTokens:       rn.maxOutputTokens,
		InstructionsMaxBytes:  rn.cfg.InstructionsMaxBytes,
		Limits:                h.limits,
		SessionID:             rn.cfg.SessionID,
		SessionRoot:           rn.cfg.SessionRoot,
		Instructions:          h.loaded,
		Hooks:                 domain.BeforeToolHooks(rn.cfg.Hooks),
		ResendInterruptedOnce: true,
		ParentCallID:          h.parentCallID,
		ParentRunID:           rn.id,
		NeverAsks:             h.neverAsks,
		HiddenKeys:            rn.cfg.HiddenKeys,
		WaysOn:                rn.cfg.WaysOn.ForHelper(!followsSession),
		ResumeCommand:         rn.cfg.ResumeCommand,
		Extensions:            rn.cfg.Extensions,
		NoFilters:             !h.filters,
		Brief:                 true,
		AnswerBegun:           h.answerBegun,
		ChangesClosed:         true,
		BeforeChange:          h.beforeChange,
	}
	if rn.readOnlyRun {
		cfg.LeftReadOnly, cfg.ToldBefore = true, conversation.Told{ReadOnly: true}
		cfg.System += "\n\n" + domain.ReadOnlyFromStart(domain.ToolNames(tools, nil))
	}
	if h.toolRecords && rn.deps.Journal != nil {
		deps.Journal = &toolJournal{inner: rn.deps.Journal, parentCall: h.parentCallID, agent: h.recordedAs}
	}
	if h.filters {
		deps.Outputs = rn.deps.Outputs
	}
	if h.savedOutput {
		deps.Outputs, cfg.SavedOutput = rn.deps.Outputs, rn.cfg.SavedOutput
	}
	helper := NewRunner(deps, cfg)
	helper.findings = h.findings
	if h.followsMain {
		helper.parent, helper.changedTools = rn.Runner, rn.changedTools
	}
	return helper
}

func (r *Runner) nestUnder(runID, callID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg.ParentRunID, r.cfg.ParentCallID = runID, callID
	if j, ok := r.deps.Journal.(*toolJournal); ok {
		j.parentCall = callID
	}
}
