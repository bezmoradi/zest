package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	detailNoChannel       = "approval is unavailable: no terminal to ask on and no --yes"
	detailRepeat          = "approval is unavailable: this action repeats one whose outcome is unknown after a crash, so it needs a person's approval even under --yes, and there is no terminal to ask on"
	detailCancelled       = "the approval prompt was cancelled"
	detailReadOnly        = "the skill tool only reads files inside a skill's folder"
	detailInsideRead      = "a read inside the project"
	detailExplore         = "the explore helper only reads and searches inside the project, and never asks"
	detailOwnShell        = "it only reads or stops a background shell this session started"
	detailSavedOutput     = "a read of this session's saved full output"
	DetailAcceptEditsFlag = "--accept-edits"
	DetailAcceptEditsMode = "accept edits is on"
)

var (
	errNoEditMode  = errors.New("accept edits can't be switched in this session")
	errNoGitConfig = errors.New("this session has no reader for it")
)

type PolicyConfig struct {
	Yes           bool
	Allowlist     ports.AllowlistStore
	MCPAllowlist  ports.MCPAllowlistStore
	Classifier    ports.Classifier
	GitConfig     ports.GitConfig
	RootHoldsHome bool
	NeverAsks     string
}

type Policy struct {
	cfg      PolicyConfig
	prompter ports.Prompter
	edits    ports.EditModeSwitch
	recorder ports.PolicyRecorder
	grants   grants
}

var (
	_ ports.Approver       = (*Policy)(nil)
	_ ports.EditModeSwitch = (*Policy)(nil)
)

func NewPolicy(cfg PolicyConfig, prompter ports.Prompter) *Policy {
	return &Policy{cfg: cfg, prompter: prompter}
}

func (p *Policy) UseEditMode(edits ports.EditModeSwitch) {
	p.edits = edits
}

func (p *Policy) UseRecorder(recorder ports.PolicyRecorder) {
	p.recorder = recorder
}

func (p *Policy) Record(ctx context.Context, trigger domain.PolicyTrigger) error {
	return p.record(ctx, domain.PolicyChange{Trigger: trigger, AcceptEdits: p.AcceptingEdits()})
}

func (p *Policy) record(ctx context.Context, change domain.PolicyChange) error {
	if p.recorder == nil {
		return nil
	}
	change.Yes = p.cfg.Yes
	if p.cfg.Allowlist != nil {
		change.Allowlist = p.cfg.Allowlist.Current()
	}
	if p.cfg.MCPAllowlist != nil {
		change.MCPTools = domain.MCPToolNames(p.cfg.MCPAllowlist.MCPTools())
	}
	return p.recorder.RecordPolicy(ctx, change)
}

func (p *Policy) AcceptingEdits() bool {
	return p.edits != nil && !p.cfg.RootHoldsHome && p.edits.AcceptingEdits()
}

func (p *Policy) SetEditMode(ctx context.Context, on bool) error {
	if p.edits == nil {
		return errNoEditMode
	}
	if on && p.cfg.RootHoldsHome {
		return domain.ErrAcceptEditsAtHome
	}
	if on && !p.AcceptingEdits() {
		if err := p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerAcceptEdits, AcceptEdits: true}); err != nil {
			return err
		}
	}
	return p.edits.SetEditMode(ctx, on)
}

func (p *Policy) Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.Action.Kind == domain.ActionSkill {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailReadOnly}, nil
	}
	if req.Action.Kind == domain.ActionShell {
		return domain.Decision{Allowed: true, Source: domain.SourceOwnShell, Detail: detailOwnShell}, nil
	}
	if req.Action.Kind == domain.ActionExplore {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailExplore}, nil
	}
	if req.Action.Kind == domain.ActionRead && req.Action.Read.SavedOutputOf(req.SavedOutput) {
		return domain.Decision{Allowed: true, Source: domain.SourceSavedOutput, Detail: detailSavedOutput}, nil
	}
	if req.Action.ReadsFiles() && req.Action.Read.RunsWithoutAsking() && !p.cfg.RootHoldsHome {
		return domain.Decision{Allowed: true, Source: domain.SourceInsideRead, Detail: detailInsideRead}, nil
	}
	if req.Action.Kind == domain.ActionCommand && p.cfg.Classifier != nil {
		req.Shell = p.cfg.Classifier.Classify(req.Action.Command, req.SessionRoot)
	}
	if d, ok := p.granted(&req); ok {
		return d, nil
	}
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(req.Notice, p.cfg.NeverAsks)}, nil
	}
	if !req.OutcomeUnknownRepeat {
		if p.cfg.Yes {
			return domain.Decision{Allowed: true, Source: domain.SourceYesFlag}, nil
		}
		if d, ok := p.automatic(ctx, &req); ok {
			return d, nil
		}
	}
	return p.ask(ctx, req)
}

func (p *Policy) automatic(ctx context.Context, req *domain.ApprovalRequest) (domain.Decision, bool) {
	switch req.Action.Kind {
	case domain.ActionCommand:
		if !req.Shell.Simple || req.Shell.PathTrap != "" || p.cfg.Allowlist == nil {
			return domain.Decision{}, false
		}
		entry, ok := p.cfg.Allowlist.Current().Match(req.Shell.Words)
		if !ok {
			return domain.Decision{}, false
		}
		decision := domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: entry.String()}
		if !domain.GitCommand(req.Shell.Words) {
			return decision, true
		}
		if held := p.gitHold(ctx, req.SessionRoot); held != "" {
			req.Notice = joinNotices(req.Notice, held)
			return domain.Decision{}, false
		}
		decision.HardenGit = true
		return decision, true
	case domain.ActionMCP:
		if p.cfg.MCPAllowlist == nil {
			return domain.Decision{}, false
		}
		entry, listed := domain.FindMCPAllow(p.cfg.MCPAllowlist.MCPTools(), req.Action.Tool)
		if !listed {
			return domain.Decision{}, false
		}
		if entry.Fingerprint != req.Action.MCP.Fingerprint {
			req.Notice = joinNotices(req.Notice, domain.MCPChangedNotice(req.Action.Tool))
			return domain.Decision{}, false
		}
		return domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: req.Action.Tool}, true
	case domain.ActionEdit:
		if req.Action.Edit.Location != domain.LocationInside || p.cfg.RootHoldsHome {
			return domain.Decision{}, false
		}
		switch req.EditMode {
		case domain.EditModeAcceptFlag:
			return domain.Decision{Allowed: true, Source: domain.SourceAcceptEdits, Detail: DetailAcceptEditsFlag}, true
		case domain.EditModeAccept:
			return domain.Decision{Allowed: true, Source: domain.SourceAcceptEdits, Detail: DetailAcceptEditsMode}, true
		}
	}
	return domain.Decision{}, false
}

func (p *Policy) gitHold(ctx context.Context, root string) string {
	if p.cfg.GitConfig == nil {
		return domain.GitConfigUnreadNotice(errNoGitConfig)
	}
	keys, err := p.cfg.GitConfig.RepositoryKeys(ctx, root)
	if err != nil {
		return domain.GitConfigUnreadNotice(err)
	}
	return domain.GitConfigNotice(keys)
}

func joinNotices(first, second string) string {
	if first == "" {
		return second
	}
	return first + "; " + second
}

func (p *Policy) offer(req domain.ApprovalRequest) domain.Offer {
	var o domain.Offer
	switch req.Action.Kind {
	case domain.ActionCommand:
		if p.cfg.Allowlist != nil && req.Shell.Simple && req.Shell.PathTrap == "" && len(req.Shell.Words) > 0 {
			if _, listed := p.cfg.Allowlist.Current().Match(req.Shell.Words); !listed {
				o.AlwaysAllow = true
				o.AllowlistPath = p.cfg.Allowlist.Path()
			}
		}
	case domain.ActionEdit:
		o.AcceptEdits = p.edits != nil && req.Action.Edit.Location == domain.LocationInside
	case domain.ActionMCP:
		if p.cfg.MCPAllowlist != nil {
			o.AlwaysAllow = true
			o.AllowlistPath = p.cfg.MCPAllowlist.Path()
		}
	}
	return o
}

func (p *Policy) ask(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if ctx.Err() != nil {
		return cancelled(), nil
	}
	if p.prompter == nil {
		return noChannel(req), nil
	}
	req.Offer = p.offer(req)
	req.Batch = p.batch(ctx, req)
	for {
		answer, err := p.prompter.Ask(ctx, req)
		switch {
		case ctx.Err() != nil, errors.Is(err, domain.ErrPromptCancelled):
			return cancelled(), nil
		case errors.Is(err, domain.ErrNoChannel):
			return noChannel(req), nil
		case err != nil:
			return domain.Decision{}, fmt.Errorf("ask for approval of call %s: %w", req.CallID, err)
		}
		switch answer.Choice {
		case domain.ChoiceAllowOnce:
			return userDecision(true), nil
		case domain.ChoiceDeny:
			return userDecision(false), nil
		case domain.ChoiceAlwaysAllow:
			if req.Action.Kind == domain.ActionMCP {
				if !req.Offer.AlwaysAllow {
					return domain.Decision{}, fmt.Errorf("ask for approval of call %s: always allowing this tool wasn't offered", req.CallID)
				}
				if err := p.addMCPTool(ctx, domain.MCPAllowEntry{Tool: req.Action.Tool, Fingerprint: req.Action.MCP.Fingerprint}); err != nil {
					return domain.Decision{}, fmt.Errorf("ask for approval of call %s: %w", req.CallID, err)
				}
				return userDecision(true), nil
			}
			if !req.Offer.AlwaysAllow || !answer.Entry.Matches(req.Shell.Words) || answer.Entry.Validate() != nil {
				return domain.Decision{}, fmt.Errorf("ask for approval of call %s: the answer's allowlist entry %s wasn't offered for this command", req.CallID, answer.Entry)
			}
			if err := p.addEntry(ctx, answer.Entry); err != nil {
				return domain.Decision{}, fmt.Errorf("ask for approval of call %s: %w", req.CallID, err)
			}
			return userDecision(true), nil
		case domain.ChoiceAcceptEdits:
			if !req.Offer.AcceptEdits {
				return domain.Decision{}, fmt.Errorf("ask for approval of call %s: accept edits wasn't offered for this action", req.CallID)
			}
			err := p.SetEditMode(ctx, true)
			if errors.Is(err, domain.ErrAcceptEditsAtHome) {
				req.Notice = err.Error()
				req.Offer.AcceptEdits = false
				continue
			}
			effect := domain.Effect{Kind: domain.EffectAcceptEditsOn}
			if err != nil {
				effect = domain.Effect{Kind: domain.EffectAcceptEditsFailed, Err: err}
			}
			if err := p.prompter.Report(ctx, effect); err != nil {
				return domain.Decision{}, fmt.Errorf("ask for approval of call %s: %w", req.CallID, err)
			}
			return userDecision(true), nil
		case domain.ChoiceAllowBatch, domain.ChoiceDenyBatch:
			if len(req.Batch) == 0 {
				return domain.Decision{}, fmt.Errorf("ask for approval of call %s: allowing or denying several calls together wasn't offered for this call", req.CallID)
			}
			return p.answerBatch(req, answer.Choice == domain.ChoiceAllowBatch), nil
		}
		return domain.Decision{}, fmt.Errorf("ask for approval of call %s: unknown choice %d", req.CallID, answer.Choice)
	}
}

func (p *Policy) addEntry(ctx context.Context, entry domain.Entry) error {
	effect := domain.Effect{Kind: domain.EffectAllowlistAdded, Entry: entry, Path: p.cfg.Allowlist.Path()}
	added, err := p.cfg.Allowlist.Add([]domain.Entry{entry})
	switch {
	case err != nil:
		effect.Kind, effect.Err = domain.EffectAllowlistFailed, err
	case added == 0:
		effect.Kind = domain.EffectAllowlistHad
	}
	reportErr := p.prompter.Report(ctx, effect)
	if effect.Kind != domain.EffectAllowlistAdded {
		return reportErr
	}
	return errors.Join(reportErr, p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerAlwaysAllow, Added: entry, AcceptEdits: p.AcceptingEdits()}))
}

func (p *Policy) addMCPTool(ctx context.Context, entry domain.MCPAllowEntry) error {
	kind, err := p.cfg.MCPAllowlist.AllowMCPTool(entry)
	effect := domain.Effect{Kind: kind, Tool: entry.Tool, Path: p.cfg.MCPAllowlist.Path()}
	if err != nil {
		effect.Kind, effect.Err = domain.EffectAllowlistFailed, err
	}
	reportErr := p.prompter.Report(ctx, effect)
	if effect.Kind != domain.EffectAllowlistAdded && effect.Kind != domain.EffectAllowlistUpdated {
		return reportErr
	}
	return errors.Join(reportErr, p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerAlwaysAllow, AddedMCPTool: entry.Tool, AcceptEdits: p.AcceptingEdits()}))
}

func userDecision(allowed bool) domain.Decision {
	return domain.Decision{Allowed: allowed, Source: domain.SourceUser}
}

func cancelled() domain.Decision {
	return domain.Decision{Allowed: false, Source: domain.SourceCancelled, Detail: detailCancelled}
}

func noChannel(req domain.ApprovalRequest) domain.Decision {
	detail := detailNoChannel
	if req.OutcomeUnknownRepeat {
		detail = detailRepeat
	}
	return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(req.Notice, detail)}
}
