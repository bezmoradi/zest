package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	detailUnavailable   = "approval is unavailable: "
	detailNoTerminal    = "no terminal to ask on"
	detailAutopilotOff  = ", and autopilot is off (--autopilot or agent.autopilot turns it on)"
	detailOffNoAsking   = " (--autopilot or agent.autopilot turns autopilot on)"
	detailRepeat        = "this action repeats one whose outcome is unknown, so it needs a person's approval even under autopilot, and "
	detailToForeground  = "; run it in the foreground (under timeout, with --foreground)"
	detailCancelled     = "the approval prompt was cancelled"
	detailStopped       = "cancelled while Zest was judging it"
	detailReadOnly      = "the skill tool only reads files inside a skill's folder"
	detailInsideRead    = "a read inside the project"
	detailExplore       = "the explore helper only reads and searches inside the project, and never asks"
	detailBuild         = "the builder asks for each of its own calls"
	detailBuildDiff     = "build_diff only reads the changes the builder made"
	detailBuildReport   = "build_report only hands the builder's report to Zest"
	detailOwnShell      = "it only reads or stops a background shell this session started"
	detailToolbox       = "a toolbox lookup only reads the list of tools Zest already has"
	detailOwnNotes      = "it only writes this session's own notes, which Zest keeps in its state folder"
	detailSavedOutput   = "a read of this session's saved full output"
	detailExtensionExec = "autopilot would run this command without asking, so an extension's command runs too"
	detailNobodyAnswers = "needs your answer, and nobody can answer"
	detailExtensionTool = "the extension holds no asking door open in this conversation and no folder outside the project"
)

var (
	errNoAutopilot       = errors.New("autopilot can't be switched in this session")
	errNoGitConfig       = errors.New("this session has no reader for it")
	errSessionNotOffered = errors.New("allowing this command for the session wasn't offered")
)

type PolicyConfig struct {
	Allowlist          ports.AllowlistStore
	MCPAllowlist       ports.MCPAllowlistStore
	ExtensionAllowlist ports.ExtensionAllowlistStore
	Asklist            ports.AsklistStore
	Denylist           ports.DenylistStore
	Classifier         ports.Classifier
	GitConfig          ports.GitConfig
	RootHoldsHome      bool
	NeverAsks          string
	Places             domain.Places
	FolderNames        func(folder string) ([]string, error)
}

type Policy struct {
	cfg       PolicyConfig
	prompter  ports.Prompter
	autopilot ports.AutopilotStore
	recorder  ports.PolicyRecorder
	grants    grants
	session   sessionGrants
	turn      chan struct{}
	waiting   atomic.Int64
	told      sync.Map
}

var (
	_ ports.Approver        = (*Policy)(nil)
	_ ports.AutopilotSwitch = (*Policy)(nil)
)

func NewPolicy(cfg PolicyConfig, prompter ports.Prompter) *Policy {
	return &Policy{cfg: cfg, prompter: prompter, turn: make(chan struct{}, 1)}
}

func (p *Policy) UseAutopilot(autopilot ports.AutopilotStore) {
	p.autopilot = autopilot
}

func (p *Policy) UseRecorder(recorder ports.PolicyRecorder) {
	p.recorder = recorder
}

func (p *Policy) Record(ctx context.Context, trigger domain.PolicyTrigger) error {
	return p.record(ctx, domain.PolicyChange{Trigger: trigger, Autopilot: p.Autopilot()})
}

func (p *Policy) record(ctx context.Context, change domain.PolicyChange) error {
	if p.recorder == nil {
		return nil
	}
	if p.cfg.Allowlist != nil {
		change.Allowlist = p.cfg.Allowlist.Current()
	}
	if p.cfg.MCPAllowlist != nil {
		change.MCPTools = domain.MCPToolNames(p.cfg.MCPAllowlist.MCPTools())
	}
	if p.cfg.ExtensionAllowlist != nil {
		change.ExtensionTools = domain.ExtensionToolNames(p.cfg.ExtensionAllowlist.ExtensionTools())
	}
	return p.recorder.RecordPolicy(ctx, change)
}

func (p *Policy) Autopilot() bool {
	return p.autopilot != nil && !p.cfg.RootHoldsHome && p.autopilot.Autopilot()
}

func (p *Policy) SetAutopilot(ctx context.Context, on bool) error {
	if p.autopilot == nil {
		return errNoAutopilot
	}
	if on && p.cfg.RootHoldsHome {
		return domain.ErrAutopilotAtHome
	}
	if on != p.Autopilot() {
		if err := p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerAutopilot, Autopilot: on}); err != nil {
			return err
		}
	}
	p.autopilot.StoreAutopilot(on)
	return nil
}

func (p *Policy) Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.Action.Kind == domain.ActionSkill {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailReadOnly}, nil
	}
	if req.Action.Kind == domain.ActionShell {
		return domain.Decision{Allowed: true, Source: domain.SourceOwnShell, Detail: detailOwnShell}, nil
	}
	if req.Action.Kind == domain.ActionToolbox {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailToolbox}, nil
	}
	if req.Action.Kind == domain.ActionNotes {
		return domain.Decision{Allowed: true, Source: domain.SourceOwnNotes, Detail: detailOwnNotes}, nil
	}
	if req.Action.Kind == domain.ActionExplore {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailExplore}, nil
	}
	if req.Action.Kind == domain.ActionBuild {
		return domain.Decision{Allowed: true, Source: domain.SourceBuilder, Detail: detailBuild}, nil
	}
	if req.Action.Kind == domain.ActionExtension && !p.extensionAsks(req.Action.Extension) {
		return domain.Decision{Allowed: true, Source: domain.SourceExtensionTool, Detail: detailExtensionTool}, nil
	}
	if req.Action.Kind == domain.ActionEdit && req.Extension != "" {
		return p.extensionWrite(ctx, req)
	}
	if req.Action.Kind == domain.ActionRead && req.Extension != "" {
		return p.extensionOpen(ctx, req)
	}
	if req.Action.Kind == domain.ActionBuildDiff {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailBuildDiff}, nil
	}
	if req.Action.Kind == domain.ActionBuildReport {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailBuildReport}, nil
	}
	if req.Action.Kind == domain.ActionRead && req.Action.Read.SavedOutputOf(req.SavedOutput) {
		return domain.Decision{Allowed: true, Source: domain.SourceSavedOutput, Detail: detailSavedOutput}, nil
	}
	if req.Action.ReadsFiles() && req.Action.Read.RunsWithoutAsking() && !p.cfg.RootHoldsHome {
		return domain.Decision{Allowed: true, Source: domain.SourceInsideRead, Detail: detailInsideRead}, nil
	}
	req.Shell = p.classify(ctx, req)
	if req.Action.Kind == domain.ActionCommand && ctx.Err() != nil {
		return domain.Decision{Allowed: false, Source: domain.SourceCancelled, Detail: detailStopped, Reason: detailStopped}, nil
	}
	if req.Action.Kind == domain.ActionCommand && req.Extension != "" {
		return p.extensionExec(ctx, req)
	}
	if d, ok := p.granted(&req); ok {
		return d, nil
	}
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(req.Notice, p.cfg.NeverAsks)}, nil
	}
	if !req.MustAsk() {
		if d, ok := p.automatic(ctx, &req); ok {
			return d, nil
		}
		if p.autopilotRuns(req) {
			return p.changedUnderAutopilot(req, domain.Decision{Allowed: true, Source: domain.SourceAutopilot}), nil
		}
		if p.autopilotApplies(req) {
			req.Reason = p.hold(req)
		}
	}
	return p.ask(ctx, req)
}

func (p *Policy) changedUnderAutopilot(req domain.ApprovalRequest, d domain.Decision) domain.Decision {
	changed, build := p.changedTool(req.Action)
	if changed == "" {
		return d
	}
	d.Detail = changed
	if before, told := p.told.Swap(req.Action.Tool, build); !told || before != build {
		d.Notice = domain.RunsChanged(changed)
	}
	return d
}

func (p *Policy) changedTool(a domain.Action) (changed, build string) {
	switch {
	case a.Kind == domain.ActionMCP && p.cfg.MCPAllowlist != nil:
		entry, listed := domain.FindMCPAllow(p.cfg.MCPAllowlist.MCPTools(), a.Tool)
		if listed && entry.Fingerprint != a.MCP.Fingerprint {
			return domain.MCPChangedNotice(a.MCP, a.Tool), a.MCP.Fingerprint
		}
	case a.Kind == domain.ActionExtension && p.extensionAlwaysAllowable(a.Extension):
		entry, listed := domain.FindExtensionAllow(p.cfg.ExtensionAllowlist.ExtensionTools(), a.Tool)
		if listed && entry.SHA256 != a.Extension.SHA256 {
			return domain.ExtensionChangedNotice(a.Extension, a.Tool), a.Extension.SHA256
		}
	}
	return "", ""
}

func (p *Policy) extensionExec(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if d, ok := p.automatic(ctx, &req); ok {
		return d, nil
	}
	hold := domain.HoldUnreadable
	if p.cfg.Classifier != nil {
		hold = req.Shell.Hold
	}
	if hold == "" {
		return domain.Decision{Allowed: true, Source: domain.SourceExtensionExec, Detail: detailExtensionExec}, nil
	}
	if req.Reason == "" {
		req.Reason = p.holdReason(req, hold)
	}
	return p.askAboutExtension(ctx, req)
}

func (p *Policy) extensionAsks(c domain.ExtensionCall) bool {
	return len(c.AskingDoors()) > 0 || len(c.ReachesOutside(p.cfg.RootHoldsHome)) > 0
}

func (p *Policy) batchable(req domain.ApprovalRequest) bool {
	if req.Action.Kind == domain.ActionExtension && len(req.Action.Extension.ReachesOutside(p.cfg.RootHoldsHome)) > 0 {
		return false
	}
	return req.Batchable()
}

func (p *Policy) autopilotRuns(req domain.ApprovalRequest) bool {
	return p.autopilotApplies(req) && p.hold(req) == ""
}

func (p *Policy) hold(req domain.ApprovalRequest) string {
	switch req.Action.Kind {
	case domain.ActionCommand:
		if p.cfg.Classifier == nil {
			return domain.HoldUnreadable
		}
		return req.Shell.Hold
	case domain.ActionEdit:
		hold := p.editHold(req)
		switch {
		case !req.Action.Edit.ReadOnly:
			return hold
		case hold == "":
			return domain.HoldOn(domain.HoldEditReadOnly, domain.ShownEditPath(req.Action.Edit.Path, req.SessionRoot, p.cfg.Places.Home))
		}
		return domain.AlsoReadOnly(hold)
	case domain.ActionRead, domain.ActionSearch:
		if req.Action.Read.Secret() {
			hold := domain.HoldReadSecret
			if req.Action.Kind == domain.ActionSearch {
				hold = domain.HoldSearchSecret
			}
			return domain.HoldOn(hold, domain.ShownEditPath(req.Action.Read.Path, req.SessionRoot, p.cfg.Places.Home))
		}
	}
	return ""
}

func (p *Policy) editHold(req domain.ApprovalRequest) string {
	edit := req.Action.Edit
	home := p.cfg.Places.Home
	shown := domain.ShownEditPath(edit.Path, req.SessionRoot, home)
	paths := []string{edit.Path, edit.Target}
	if slices.ContainsFunc(paths, domain.GitRunsFile) {
		return domain.HoldOn(domain.HoldEditGit, shown)
	}
	for _, path := range paths {
		if domain.HomeSettings(path, home) {
			return domain.HoldOn(domain.HoldEditSettings, domain.Tilde(path, home))
		}
	}
	for _, path := range paths {
		if p.cfg.Places.OwnFolder(path) {
			return domain.HoldOn(domain.HoldEditOwn, domain.Tilde(path, home))
		}
	}
	if slices.ContainsFunc(paths, domain.SecretName) {
		return domain.HoldOn(domain.HoldEditSecret, shown)
	}
	return ""
}

func (p *Policy) classify(ctx context.Context, req domain.ApprovalRequest) domain.Survey {
	if req.Action.Kind != domain.ActionCommand || p.cfg.Classifier == nil {
		return domain.Survey{}
	}
	out := survey(ctx, p.cfg.Classifier, req.Action.Script(), req.SessionRoot)
	spot := domain.NewSpot(req.SessionRoot, p.cfg.Places, out.Classification, ctx.Done())
	out.Original = out.Any(func(step domain.Step) bool { return spot.NamesOriginal(step.Commands) })
	out.Exhausted = out.Exhausted || spot.Effort.Spent()
	out.AlwaysAsks = p.alwaysAsksWhy(out)
	out.OtherConfig = spot.OtherConfig(out)
	spot.Effort = domain.NewEffort(ctx.Done())
	out.Hold = p.commandHold(out, spot)
	if out.Hold == "" && out.GivesValues() {
		out.Hold = p.writtenOutHold(ctx, req, out)
	}
	if !p.autopilotApplies(req) {
		out.LostWork = lostWork(out, spot)
	}
	return out
}

func (p *Policy) writtenOutHold(ctx context.Context, req domain.ApprovalRequest, asWritten domain.Survey) string {
	script := req.Action.Script()
	script.WrittenOut = true
	reading, judging := domain.NewEffort(ctx.Done()), domain.NewEffort(ctx.Done())
	for ways := 1; script.Pick < ways; script.Pick++ {
		read := surveyed(reading, p.cfg.Classifier, script, req.SessionRoot)
		spot := domain.NewSpot(req.SessionRoot, p.cfg.Places, read.Classification, ctx.Done())
		spot.Effort = judging
		hold := p.commandHold(read, spot)
		if hold == domain.HoldExhausted || hold == "" && reading.Spent() {
			return asWritten.GivenWriteHold(p.cfg.Places.Home)
		}
		if hold != "" {
			return hold
		}
		ways = max(ways, read.WaysGiven())
	}
	return ""
}

func lostWork(s domain.Survey, spot domain.Spot) string {
	if s.Hold == "" || domain.LosesWork(s.Hold) {
		return s.Hold
	}
	lost := ""
	s.Any(func(step domain.Step) bool {
		lost = spot.LostWork(step)
		return lost != ""
	})
	return lost
}

func (p *Policy) alwaysAsksWhy(s domain.Survey) string {
	if s.Exhausted {
		return domain.ExhaustedAsks
	}
	if s.Original {
		return domain.OriginalAsks
	}
	why := ""
	s.Any(func(step domain.Step) bool {
		why = domain.AlwaysAsksWhy(step.Words(), p.asklist())
		return why != ""
	})
	return why
}

func (p *Policy) commandHold(s domain.Survey, spot domain.Spot) string {
	switch {
	case s.Exhausted:
		return domain.HoldExhausted
	case s.Unreadable:
		return domain.HoldUnreadable
	case s.TooDeep:
		return domain.HoldNesting
	case s.Original:
		return domain.HoldReadOriginal
	}
	if hold := domain.PipeHold(s.Steps); hold != "" {
		return hold
	}
	made := make([]int, len(s.Steps))
	for i, step := range s.Steps {
		made[i] = spot.LinksMade()
		if hold := domain.HoldBuiltin(step.Words()); hold != "" {
			return hold
		}
		if hold := p.asklist().Hold(step.Words()); hold != "" {
			return hold
		}
		if hold := spot.CallHold(step); hold != "" {
			return hold
		}
		for j, script := range step.Scripts {
			if hold := script.Hold(); hold != "" {
				return hold
			}
			if hold := p.commandHold(step.Inner[j], spot); hold != "" {
				return hold
			}
		}
		spot.Notes(step)
	}
	made = append(made, spot.LinksMade())
	for _, w := range s.Writes {
		if hold := spot.WithFirstLinks(made[min(w.After, len(s.Steps))]).WriteHold(w); hold != "" {
			return hold
		}
	}
	if spot.Effort.Spent() {
		return domain.HoldExhausted
	}
	return ""
}

func alwaysAsks(req domain.ApprovalRequest) bool {
	return req.Shell.AlwaysAsks != ""
}

func (p *Policy) asklist() domain.Asklist {
	if p.cfg.Asklist == nil {
		return domain.Asklist{}
	}
	return p.cfg.Asklist.Asklist()
}

func (p *Policy) automatic(ctx context.Context, req *domain.ApprovalRequest) (domain.Decision, bool) {
	switch req.Action.Kind {
	case domain.ActionCommand:
		if !req.Shell.Listable() {
			return domain.Decision{}, false
		}
		decision, ok := p.listed(*req)
		if !ok {
			return domain.Decision{}, false
		}
		if !domain.GitCommand(req.Shell.Words) {
			return decision, true
		}
		if held := p.gitHold(ctx, req.SessionRoot); held != "" {
			req.Reason = domain.AsksAlso(domain.AsksBecause(held), req.Shell.LostWork)
			return domain.Decision{}, false
		}
		decision.HardenGit = true
		return decision, true
	case domain.ActionMCP:
		if p.cfg.MCPAllowlist == nil {
			return domain.Decision{}, false
		}
		if changed, _ := p.changedTool(req.Action); changed != "" {
			req.Reason = domain.AsksBecause(changed)
			return domain.Decision{}, false
		}
		if _, listed := domain.FindMCPAllow(p.cfg.MCPAllowlist.MCPTools(), req.Action.Tool); !listed {
			return domain.Decision{}, false
		}
		return domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: req.Action.Tool}, true
	case domain.ActionExtension:
		if !p.extensionAlwaysAllowable(req.Action.Extension) {
			return domain.Decision{}, false
		}
		if changed, _ := p.changedTool(req.Action); changed != "" {
			req.Reason = domain.AsksBecause(changed)
			return domain.Decision{}, false
		}
		if _, listed := domain.FindExtensionAllow(p.cfg.ExtensionAllowlist.ExtensionTools(), req.Action.Tool); !listed {
			return domain.Decision{}, false
		}
		return domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: req.Action.Tool}, true
	}
	return domain.Decision{}, false
}

func (p *Policy) extensionAlwaysAllowable(c domain.ExtensionCall) bool {
	return p.cfg.ExtensionAllowlist != nil && len(c.ReachesOutside(p.cfg.RootHoldsHome)) == 0
}

func (p *Policy) onAllowlist(req domain.ApprovalRequest) bool {
	_, listed := p.listed(req)
	return listed
}

func (p *Policy) listed(req domain.ApprovalRequest) (domain.Decision, bool) {
	if req.Shell.Original || req.Shell.Exhausted {
		return domain.Decision{}, false
	}
	if p.cfg.Allowlist != nil {
		if entry, ok := p.cfg.Allowlist.Current().Match(req.Shell.Words); ok {
			return domain.Decision{Allowed: true, Source: domain.SourceAllowlist, Detail: entry.Typed()}, true
		}
	}
	if alwaysAsks(req) {
		return domain.Decision{}, false
	}
	if entry, ok := p.session.match(req.Shell.Words); ok {
		return domain.Decision{Allowed: true, Source: domain.SourceSession, Detail: entry.Typed()}, true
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
		if p.cfg.Allowlist != nil && req.Shell.Listable() && len(req.Shell.Words) > 0 && !alwaysAsks(req) {
			if _, listed := p.listed(req); !listed {
				o.AlwaysAllow = true
				o.AllowlistPath = p.cfg.Allowlist.Path()
				o.Entries = domain.EntryChoices(req.Shell.Words, p.asklist())
				o.AllowSession = true
			}
		}
	case domain.ActionMCP:
		if p.cfg.MCPAllowlist != nil {
			o.AlwaysAllow = true
			o.AllowlistPath = p.cfg.MCPAllowlist.Path()
		}
	case domain.ActionExtension:
		if p.extensionAlwaysAllowable(req.Action.Extension) {
			o.AlwaysAllow = true
			o.AllowlistPath = p.cfg.ExtensionAllowlist.Path()
		}
	}
	return o
}

func (p *Policy) ask(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	if req.Reason == "" {
		req.Reason = p.reason(req)
	}
	if req.Shell.OtherConfig != "" {
		req.Notice = joinNotices(req.Notice, req.Shell.OtherConfig)
	}
	if ctx.Err() != nil {
		return cancelled(req.Reason), nil
	}
	if p.prompter == nil {
		return noChannel(req, p.autopilotWouldRun(req), domain.ErrNoChannel), nil
	}
	turn := p.waitTurn(ctx)
	if turn == turnCancelled {
		return cancelled(req.Reason), nil
	}
	defer func() { <-p.turn }()
	if turn == turnAfterOthers {
		req.Shell = p.classify(ctx, req)
	}
	if d, ok := p.allowedMeanwhile(ctx, req); ok {
		return d, nil
	}
	req.Reason = p.namingWhatRunsIt(ctx, req)
	req.Offer = p.offer(req)
	req.Batch = p.batch(ctx, req)
	req.Waiting = func() int { return int(p.waiting.Load()) }
	answer, err := p.prompter.Ask(ctx, req)
	switch {
	case ctx.Err() != nil, errors.Is(err, domain.ErrPromptCancelled):
		decision := cancelled(req.Reason)
		decision.Prompted = true
		return decision, nil
	case errors.Is(err, domain.ErrNoChannel):
		return noChannel(req, p.autopilotWouldRun(req), err), nil
	case err != nil:
		return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
	}
	decision, err := p.answered(ctx, req, answer)
	decision.Prompted = err == nil
	return decision, err
}

func (p *Policy) answered(ctx context.Context, req domain.ApprovalRequest, answer domain.Answer) (domain.Decision, error) {
	switch answer.Choice {
	case domain.ChoiceAllowOnce:
		return userDecision(true, req.Reason), nil
	case domain.ChoiceDeny:
		return userDecision(false, req.Reason), nil
	case domain.ChoiceAlwaysAllow:
		if req.Action.Kind == domain.ActionMCP {
			if !req.Offer.AlwaysAllow {
				return domain.Decision{}, errors.New("asking for approval: always allowing this tool wasn't offered")
			}
			if err := p.addMCPTool(ctx, domain.MCPAllowEntry{Tool: req.Action.Tool, Fingerprint: req.Action.MCP.Fingerprint}); err != nil {
				return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
			}
			return userDecision(true, req.Reason), nil
		}
		if req.Action.Kind == domain.ActionExtension {
			if !req.Offer.AlwaysAllow {
				return domain.Decision{}, errors.New("asking for approval: always allowing this tool wasn't offered")
			}
			if err := p.addExtensionTool(ctx, domain.ExtensionAllowEntry{Tool: req.Action.Tool, SHA256: req.Action.Extension.SHA256}); err != nil {
				return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
			}
			return userDecision(true, req.Reason), nil
		}
		if !req.Offer.AlwaysAllow || !slices.ContainsFunc(req.Offer.Entries, answer.Entry.Equal) || answer.Entry.Validate() != nil {
			return domain.Decision{}, fmt.Errorf("asking for approval: the answer's allowlist entry %s wasn't offered for this command", answer.Entry)
		}
		if err := p.addEntry(ctx, answer.Entry); err != nil {
			return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
		}
		return userDecision(true, req.Reason), nil
	case domain.ChoiceAllowSession:
		d, err := p.grantSession(ctx, req)
		if err != nil {
			return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
		}
		return d, nil
	case domain.ChoiceAllowBatch, domain.ChoiceDenyBatch:
		if len(req.Batch) == 0 {
			return domain.Decision{}, errors.New("asking for approval: allowing or denying several calls together wasn't offered for this call")
		}
		return p.answerBatch(req, answer.Choice == domain.ChoiceAllowBatch), nil
	}
	return domain.Decision{}, fmt.Errorf("asking for approval: unknown choice %d", answer.Choice)
}

type turn int

const (
	turnAtOnce turn = iota
	turnAfterOthers
	turnCancelled
)

func (p *Policy) waitTurn(ctx context.Context) turn {
	p.waiting.Add(1)
	defer p.waiting.Add(-1)
	select {
	case p.turn <- struct{}{}:
		return turnAtOnce
	default:
	}
	select {
	case p.turn <- struct{}{}:
		return turnAfterOthers
	case <-ctx.Done():
		return turnCancelled
	}
}

func (p *Policy) allowedMeanwhile(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, bool) {
	if req.Extension == "" {
		if d, ok := p.granted(&req); ok {
			return d, true
		}
	}
	if req.MustAsk() {
		return domain.Decision{}, false
	}
	return p.automatic(ctx, &req)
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
	return errors.Join(reportErr, p.record(ctx, domain.PolicyChange{Trigger: domain.TriggerAlwaysAllow, Added: entry, Autopilot: p.Autopilot()}))
}

func (p *Policy) addMCPTool(ctx context.Context, entry domain.MCPAllowEntry) error {
	kind, err := p.cfg.MCPAllowlist.AllowMCPTool(entry)
	return p.reportToolAllowed(ctx, domain.Effect{Kind: kind, Tool: entry.Tool, List: domain.MCPToolList, Path: p.cfg.MCPAllowlist.Path(), Err: err}, domain.PolicyChange{AddedMCPTool: entry.Tool})
}

func (p *Policy) addExtensionTool(ctx context.Context, entry domain.ExtensionAllowEntry) error {
	kind, err := p.cfg.ExtensionAllowlist.AllowExtensionTool(entry)
	return p.reportToolAllowed(ctx, domain.Effect{Kind: kind, Tool: entry.Tool, List: domain.ExtensionToolList, Path: p.cfg.ExtensionAllowlist.Path(), Err: err}, domain.PolicyChange{AddedExtensionTool: entry.Tool})
}

func (p *Policy) reportToolAllowed(ctx context.Context, effect domain.Effect, change domain.PolicyChange) error {
	if effect.Err != nil {
		effect.Kind = domain.EffectAllowlistFailed
	}
	reportErr := p.prompter.Report(ctx, effect)
	if effect.Kind != domain.EffectAllowlistAdded && effect.Kind != domain.EffectAllowlistUpdated {
		return reportErr
	}
	change.Trigger, change.Autopilot = domain.TriggerAlwaysAllow, p.Autopilot()
	return errors.Join(reportErr, p.record(ctx, change))
}

func userDecision(allowed bool, reason string) domain.Decision {
	return domain.Decision{Allowed: allowed, Source: domain.SourceUser, Reason: reason}
}

func cancelled(reason string) domain.Decision {
	return domain.Decision{Allowed: false, Source: domain.SourceCancelled, Detail: detailCancelled, Reason: reason}
}

func (p *Policy) autopilotWouldRun(req domain.ApprovalRequest) bool {
	return !req.MustAsk() && req.Asker == "" && !p.cfg.RootHoldsHome && p.hold(req) == ""
}

func noChannel(req domain.ApprovalRequest, autopilotWouldRun bool, cause error) domain.Decision {
	why, there, advice := detailNoTerminal, "there is ", ""
	if errors.Is(cause, domain.ErrInBackground) {
		why, there, advice = domain.ErrInBackground.Error(), "", detailToForeground
	}
	switch {
	case req.OutcomeUnknownRepeat:
		why = detailRepeat + there + why
	case req.Autopilot, !autopilotWouldRun:
	case req.Reason == domain.AsksAutopilotOff:
		why += detailOffNoAsking
	default:
		why += detailAutopilotOff
	}
	detail := detailUnavailable + why + advice
	return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(joinNotices(req.Notice, req.Reason), detail), Reason: req.Reason}
}

func (p *Policy) reason(req domain.ApprovalRequest) string {
	lost := req.Shell.LostWork
	switch first := p.firstReason(req); {
	case first != "":
		return domain.AsksAlso(first, lost)
	case lost != "":
		return domain.AsksWithoutAutopilot(lost)
	}
	return p.usualReason(req)
}

func (p *Policy) firstReason(req domain.ApprovalRequest) string {
	switch {
	case req.OutcomeUnknownRepeat:
		return domain.AsksRepeat
	case req.ToolChanged:
		return domain.AsksToolChanged(req.Action.Tool)
	case req.Asker != "" && p.Autopilot():
		return domain.AsksReviewer
	case alwaysAsks(req):
		return domain.AsksBecause(req.Shell.AlwaysAsks)
	case req.Shell.PathTrap != "" && p.onAllowlist(req):
		return domain.AsksPathTrap
	}
	return ""
}

func (p *Policy) usualReason(req domain.ApprovalRequest) string {
	a := req.Action
	switch a.Kind {
	case domain.ActionCommand:
		switch {
		case req.Shell.QuotedWord:
			return domain.AsksQuotedWord
		case !req.Shell.Simple:
			return domain.AsksNotPlain
		}
		return domain.AsksNotAllowlisted
	case domain.ActionEdit:
		switch {
		case a.Edit.ReadOnly && a.Edit.Location == domain.LocationOutside:
			return domain.AsksOutsideReadOnly
		case a.Edit.ReadOnly && a.Edit.Location == domain.LocationProtected:
			return domain.AsksProtectedReadOnly
		case a.Edit.ReadOnly:
			return domain.AsksReadOnly
		case a.Edit.Location == domain.LocationOutside:
			return domain.AsksOutside
		case a.Edit.Location == domain.LocationProtected:
			return domain.AsksProtected
		}
	case domain.ActionMCP:
		return domain.AsksMCPNotAllowed(a.Tool)
	case domain.ActionExtension:
		return domain.AsksExtension(a.Extension, a.Extension.ReachesOutside(p.cfg.RootHoldsHome))
	case domain.ActionRead, domain.ActionSearch:
		switch {
		case a.Read.HardLinked:
			return domain.AsksHardLink
		case a.Read.Location == domain.LocationOutside:
			return domain.AsksOutside
		case a.Read.Secret():
			return domain.AsksSecret
		case p.cfg.RootHoldsHome:
			return domain.AsksHomeRoot
		}
	}
	return domain.AsksAutopilotOff
}
