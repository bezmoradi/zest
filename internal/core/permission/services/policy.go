package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	detailUnavailable   = "approval is unavailable: "
	detailNoTerminal    = "no terminal to ask on"
	detailAutopilotOff  = ", and autopilot is off (`--autopilot` or agent.autopilot turns it on)"
	detailOffNoAsking   = " (`--autopilot` or agent.autopilot turns autopilot on)"
	detailRepeat        = "this action repeats one whose outcome is unknown, so it needs a person's approval"
	detailAlsoAutopilot = " even under autopilot"
	detailToForeground  = "; run it in the foreground (under timeout, with `--foreground`)"
	detailCancelled     = "the approval prompt was cancelled"
	detailStopped       = "cancelled while Zest was judging it"
	detailReadOnly      = "the skill tool only reads files inside a skill's folder"
	detailInsideRead    = "a read inside the project"
	detailExplore       = "the explore helper only reads and searches inside the project, and never asks"
	detailBuild         = "the builder asks for each of its own calls"
	detailBuildDiff     = "build_diff only reads the changes the builder made"
	detailBuildMessage  = "build_message only hands a correction to the builder"
	detailBuildReport   = "build_report only hands the builder's report to Zest"
	detailOwnShell      = "it only reads or stops a background shell this session started"
	detailToolbox       = "a toolbox lookup only reads the list of tools Zest already has"
	detailOwnNotes      = "it only writes this session's own notes, which Zest keeps in its state folder"
	detailQuestion      = "it only asks you a question, and an answer allows nothing"
	detailOldChat       = "a look into the older messages of this conversation"
	detailSavedOutput   = "a read of this session's saved full output"
	detailExtensionExec = "autopilot would run this command without asking, so an extension's command runs too"
	detailNobodyAnswers = "needs your answer, and nobody can answer"
	detailExtensionTool = "the extension holds no asking door open in this conversation and no folder outside the project"
)

var (
	errNoAutopilot       = errors.New("autopilot can't be switched in this session")
	errNoGitConfig       = errors.New("this session has no reader for it")
	errSessionNotOffered = errors.New("allowing this command for the session wasn't offered")
	errStopNotOffered    = errors.New("asking for approval: no longer asking about this kind wasn't offered")
)

type PolicyConfig struct {
	Allowlist          ports.AllowlistStore
	MCPAllowlist       ports.MCPAllowlistStore
	ExtensionAllowlist ports.ExtensionAllowlistStore
	Asklist            ports.AsklistStore
	Denylist           ports.DenylistStore
	AskKinds           ports.AskKindsStore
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
	told      sync.Map
	turns     *domain.Turns
}

var (
	_ ports.Approver        = (*Policy)(nil)
	_ ports.AutopilotSwitch = (*Policy)(nil)
)

func NewPolicy(cfg PolicyConfig, prompter ports.Prompter) *Policy {
	return &Policy{cfg: cfg, prompter: prompter, turns: domain.NewTurns()}
}

func (p *Policy) Turns() *domain.Turns {
	return p.turns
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
	change.AskKinds = p.askKinds()
	return p.recorder.RecordPolicy(ctx, change)
}

func (p *Policy) askKinds() asks.Set {
	if p.cfg.AskKinds == nil {
		return asks.All()
	}
	return p.cfg.AskKinds.AskKinds()
}

func (p *Policy) kindsFor(req domain.ApprovalRequest) asks.Set {
	if req.Review != domain.NoReview || !p.autopilotApplies(req) {
		return asks.All()
	}
	return p.askKinds()
}

func (p *Policy) autopilotApplies(req domain.ApprovalRequest) bool {
	return req.Autopilot && !p.homeRefusesAutopilot()
}

func (p *Policy) homeRefusesAutopilot() bool {
	return p.cfg.RootHoldsHome && p.askKinds().Has(asks.DeleteOutside)
}

func (p *Policy) mustAsk(req domain.ApprovalRequest) bool {
	kinds := p.kindsFor(req)
	return req.OutcomeUnknownRepeat && kinds.Has(asks.Repeats) || req.ToolChange != domain.ToolUnchanged && kinds.Has(asks.ChangedTools)
}

func unasked(req domain.ApprovalRequest, d domain.Decision) domain.Decision {
	if req.OutcomeUnknownRepeat {
		d.Notice = joinNotices(d.Notice, domain.RunsRepeat)
	}
	if req.ToolChange != domain.ToolUnchanged {
		d.Notice = joinNotices(d.Notice, domain.RunsChanged(domain.ToolChanged(req.Action.Tool, req.ToolChange)))
	}
	return d
}

func (p *Policy) Autopilot() bool {
	return p.autopilot != nil && !p.homeRefusesAutopilot() && p.autopilot.Autopilot()
}

func (p *Policy) SetAutopilot(ctx context.Context, on bool) error {
	if p.autopilot == nil {
		return errNoAutopilot
	}
	if on && p.homeRefusesAutopilot() {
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

func (p *Policy) DropRefusedAutopilot(ctx context.Context) error {
	if p.autopilot == nil || !p.homeRefusesAutopilot() {
		return nil
	}
	return p.SetAutopilot(ctx, false)
}

func (p *Policy) Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	decision, err := p.judge(ctx, req)
	if err == nil && decision.Allowed && !decision.Prompted && len(req.HookAsks) > 0 {
		decision, err = p.askForHooks(ctx, req, decision)
	}
	return decision.AfterHooksAsked(req.HookQuestion()), err
}

func (p *Policy) judge(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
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
	if req.Action.Kind == domain.ActionQuestion {
		return domain.Decision{Allowed: true, Source: domain.SourceQuestion, Detail: detailQuestion}, nil
	}
	if req.Action.Kind == domain.ActionExplore {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailExplore}, nil
	}
	if req.Action.Kind == domain.ActionBuild {
		return domain.Decision{Allowed: true, Source: domain.SourceBuilder, Detail: detailBuild}, nil
	}
	if p.readsZestFolders(req) {
		return domain.Decision{Allowed: false, Source: domain.SourceZestFolders, Detail: domain.ZestFoldersDetail}, nil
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
	if req.Action.Kind == domain.ActionBuildMessage {
		return domain.Decision{Allowed: true, Source: domain.SourceBuilder, Detail: detailBuildMessage}, nil
	}
	if req.Action.Kind == domain.ActionBuildReport {
		return domain.Decision{Allowed: true, Source: domain.SourceReadOnly, Detail: detailBuildReport}, nil
	}
	if req.Action.Kind == domain.ActionRead && req.Action.Read.SavedOutputOf(req.SavedOutput) {
		return domain.Decision{Allowed: true, Source: domain.SourceSavedOutput, Detail: detailSavedOutput}, nil
	}
	if req.Action.ReadsFiles() && req.Action.Read.OldChatOf(req.OldChat) {
		return domain.Decision{Allowed: true, Source: domain.SourceSavedOutput, Detail: detailOldChat}, nil
	}
	if req.Action.ReadsFiles() && req.Action.Read.RunsWithoutAsking() && !p.cfg.RootHoldsHome {
		return domain.Decision{Allowed: true, Source: domain.SourceInsideRead, Detail: detailInsideRead}, nil
	}
	if req.SealedOff && !p.mustAsk(req) {
		return unasked(req, domain.Decision{Allowed: true, Source: domain.SourceIsolated, Detail: domain.IsolatedDetail}), nil
	}
	req.Shell = p.classify(ctx, req)
	if req.Action.Kind == domain.ActionCommand && ctx.Err() != nil {
		return domain.Decision{Allowed: false, Source: domain.SourceCancelled, Detail: detailStopped, Reason: detailStopped}, nil
	}
	if req.Action.Kind == domain.ActionCommand && req.Extension != "" {
		return p.extensionExec(ctx, req)
	}
	if req.Review != domain.NoReview {
		return p.review(ctx, req), nil
	}
	if d, ok := p.granted(&req); ok {
		return d, nil
	}
	if p.cfg.NeverAsks != "" {
		return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(req.Notice, p.cfg.NeverAsks)}, nil
	}
	if !p.mustAsk(req) {
		if d, ok := p.automatic(ctx, &req); ok {
			return unasked(req, d), nil
		}
		if p.autopilotRuns(req) {
			return unasked(req, p.changedUnderAutopilot(req, domain.Decision{Allowed: true, Source: domain.SourceAutopilot})), nil
		}
		if p.autopilotApplies(req) {
			req.Reason = p.hold(req).String()
		}
	}
	return p.ask(ctx, req)
}

func (p *Policy) readsZestFolders(req domain.ApprovalRequest) bool {
	if !req.Action.ReadsFiles() {
		return false
	}
	read := req.Action.Read
	ownOutput := req.Action.Kind == domain.ActionRead && read.SavedOutputOf(req.SavedOutput)
	if ownOutput || read.OldChatOf(req.OldChat) {
		return false
	}
	return slices.ContainsFunc(p.cfg.Places.Spellings(read.Path, read.Real), p.cfg.Places.OwnFolder)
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
	hold := p.hold(req)
	if !hold.Asks() {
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
	return p.autopilotApplies(req) && !p.hold(req).Asks()
}

func (p *Policy) hold(req domain.ApprovalRequest) domain.Hold {
	kinds := p.kindsFor(req)
	switch req.Action.Kind {
	case domain.ActionCommand:
		if p.cfg.Classifier == nil {
			return domain.HoldFor(domain.HoldUnreadable).When(kinds)
		}
		return req.Shell.Hold
	case domain.ActionEdit:
		hold := p.editHold(req, kinds)
		if !req.Action.Edit.ReadOnly || !kinds.Has(domain.HoldEditReadOnly.Kind()) {
			return hold
		}
		if !hold.Asks() {
			return domain.HoldOn(domain.HoldEditReadOnly, domain.ShownEditPath(req.Action.Edit.Path, req.SessionRoot, p.cfg.Places.Home))
		}
		return hold.AlsoReadOnly()
	case domain.ActionRead, domain.ActionSearch:
		if req.Action.Read.Secret() {
			reason := domain.HoldReadSecret
			if req.Action.Kind == domain.ActionSearch {
				reason = domain.HoldSearchSecret
			}
			return domain.HoldOn(reason, domain.ShownEditPath(req.Action.Read.Path, req.SessionRoot, p.cfg.Places.Home)).When(kinds)
		}
	}
	return domain.Hold{}
}

func (p *Policy) editHold(req domain.ApprovalRequest, kinds asks.Set) domain.Hold {
	edit := req.Action.Edit
	home := p.cfg.Places.Home
	shown := domain.ShownEditPath(edit.Path, req.SessionRoot, home)
	paths := p.cfg.Places.Spellings(edit.Path, edit.Target)
	if at := slices.IndexFunc(paths, p.cfg.Places.OwnFolder); at >= 0 {
		if hold := domain.HoldOn(domain.HoldEditOwn, domain.Tilde(paths[at], home)).When(kinds); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(paths, p.cfg.Places.GitRunsFile) {
		if hold := domain.HoldOn(domain.HoldEditGit, shown).When(kinds); hold.Asks() {
			return hold
		}
	}
	if at := slices.IndexFunc(paths, func(path string) bool { return domain.HomeSettings(path, home) }); at >= 0 {
		if hold := domain.HoldOn(domain.HoldEditSettings, domain.Tilde(paths[at], home)).When(kinds); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(paths, domain.SecretName) {
		return domain.HoldOn(domain.HoldEditSecret, shown).When(kinds)
	}
	return domain.Hold{}
}

func (p *Policy) classify(ctx context.Context, req domain.ApprovalRequest) domain.Survey {
	if req.Action.Kind != domain.ActionCommand || p.cfg.Classifier == nil {
		return domain.Survey{}
	}
	reading := domain.NewEffort(ctx.Done())
	out := survey(reading, p.cfg.Classifier, req.Action.Script(), req.SessionRoot)
	out.Simple = out.Simple && !req.Action.Input.Given()
	spot := domain.NewSpot(p.kindsFor(req), req.SessionRoot, p.cfg.Places, out, reading.Fresh())
	out.Original = out.Any(func(step domain.Step) bool { return spot.NamesOriginal(step.Commands) })
	out.Exhausted = out.Exhausted || spot.Effort.Spent()
	out.AlwaysAsks = p.alwaysAsksWhy(out)
	out.OtherConfig = spot.OtherConfig(out)
	out.Unseen = reading.MissedAny()
	if out.AlwaysAsks == "" && out.Unseen {
		out.AlwaysAsks = reading.UnseenAsks(p.cfg.Places.Home)
	}
	spot.Effort = reading.Fresh()
	spot.NotesLinks()
	if rules := p.rulesFor(req); len(spot.Kinds) > 0 || len(rules) > 0 {
		out.Hold = p.judged(reading, req, out, spot, rules)
	}
	if !p.autopilotApplies(req) {
		out.LostWork = lostWork(out, spot)
	}
	if req.Review != domain.NoReview {
		out.ReviewRefusal, out.ReviewAsks = p.reviewRefusal(reading, req, out)
	}
	return out
}

func (p *Policy) judged(effort *domain.Effort, req domain.ApprovalRequest, asWritten domain.Survey, spot domain.Spot, rules []domain.Entry) domain.Hold {
	hold := spot.HoldIfUnseen(p.commandHold(asWritten, spot), asWritten.Exhausted || spot.Effort.Spent())
	if !asWritten.GivesValues() {
		return cmp.Or(hold, asWritten.CoveringRuleHold(rules, spot, req.Action.Command))
	}
	if hold.Asks() && !domain.MayLeadAway(hold) {
		return hold
	}
	return cmp.Or(p.writtenOutHold(effort, req, asWritten, spot, rules), hold)
}

func (p *Policy) rulesFor(req domain.ApprovalRequest) []domain.Entry {
	if req.Review != domain.NoReview || !p.autopilotApplies(req) {
		return nil
	}
	rules := slices.Clone(p.asklist().Entries)
	if p.cfg.Denylist != nil {
		rules = append(rules, p.cfg.Denylist.Denylist().Entries...)
	}
	return rules
}

func (p *Policy) writtenOutHold(effort *domain.Effort, req domain.ApprovalRequest, asWritten domain.Survey, written domain.Spot, rules []domain.Entry) domain.Hold {
	script := req.Action.Script()
	script.WrittenOut = true
	reading, judging := effort.Fresh(), effort.Fresh()
	for ways := 1; script.Pick < ways; script.Pick++ {
		read := surveyed(reading, p.cfg.Classifier, script, req.SessionRoot)
		spot := domain.NewSpot(written.Kinds, req.SessionRoot, p.cfg.Places, read, judging)
		spot.NotesLinks()
		hold := p.commandHold(read, spot)
		tooLong := reading.Spent() || judging.Spent() || hold.TooLong() && !read.TooNested() && !reading.MissedAny()
		if tooLong && (!hold.Asks() || hold.TooLong()) {
			given := asWritten.GivenWriteHold(p.cfg.Places.Home).When(written.Kinds)
			return spot.HoldIfUnseen(cmp.Or(given, asWritten.CoveringRuleHold(rules, written, req.Action.Command)), tooLong)
		}
		hold = spot.HoldIfUnseen(hold, tooLong)
		if hold = cmp.Or(hold, read.CoveringRuleHold(rules, spot, req.Action.Command)); hold.Asks() {
			return hold
		}
		ways = max(ways, read.WaysGiven())
	}
	return domain.Hold{}
}

func lostWork(s domain.Survey, spot domain.Spot) domain.Hold {
	if !s.Hold.Asks() || domain.LosesWork(s.Hold) {
		return s.Hold
	}
	lost := domain.Hold{}
	s.Any(func(step domain.Step) bool {
		lost = spot.LostWork(step)
		return lost.Asks()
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

func (p *Policy) commandHold(s domain.Survey, spot domain.Spot) domain.Hold {
	for _, whole := range []struct {
		found  bool
		reason asks.Reason
	}{{s.Unreadable, domain.HoldUnreadable}, {s.Original, domain.HoldReadOriginal}} {
		if !whole.found {
			continue
		}
		if hold := spot.HoldFor(whole.reason); hold.Asks() {
			return hold
		}
	}
	if hold := spot.PipeHold(s.Steps); hold.Asks() {
		return hold
	}
	for _, step := range s.Steps {
		if hold := spot.BuiltinHold(step.Words()); hold.Asks() {
			return hold
		}
		if hold := p.asklist().Hold(step.Words()); hold.Asks() {
			return hold
		}
		if hold := spot.CallHold(step); hold.Asks() {
			return hold
		}
		for j, script := range step.Scripts {
			if hold := spot.ScriptHold(script); hold.Asks() {
				return hold
			}
			if hold := p.commandHold(step.Inner[j], spot); hold.Asks() {
				return hold
			}
		}
	}
	for _, w := range s.Writes {
		if hold := spot.WriteHold(w); hold.Asks() {
			return hold
		}
	}
	if s.Exhausted || s.TooDeep {
		return spot.TooLongHold()
	}
	return spot.UnfinishedHold()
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
			req.Reason = domain.AsksAlso(domain.AsksBecause(held), req.Shell.LostWork.Why())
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
	if req.Shell.Original || req.Shell.Exhausted || req.Shell.Unseen {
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
	if p.cfg.AskKinds != nil {
		o.StopAsking = p.askedKind(req)
	}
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
	if req.Review != domain.NoReview {
		return refusedInReview(detailReviewNever), nil
	}
	if req.Reason == "" {
		req.Reason = p.reason(req)
	}
	if req.Shell.OtherConfig != "" {
		req.Notice = joinNotices(req.Notice, req.Shell.OtherConfig)
	}
	if d, ok := p.cannotAsk(ctx, req); ok {
		return d, nil
	}
	return p.inTurn(ctx, req, func(req domain.ApprovalRequest) (domain.Decision, error) {
		req.Reason = p.namingWhatRunsIt(ctx, req)
		req.Offer = p.offer(req)
		req.Batch = p.batch(ctx, req)
		return p.prompt(ctx, req, p.answered)
	})
}

func (p *Policy) inTurn(ctx context.Context, req domain.ApprovalRequest, ask func(domain.ApprovalRequest) (domain.Decision, error)) (domain.Decision, error) {
	if req.Asks != nil {
		req.Asks(true)
		defer req.Asks(false)
	}
	waited, err := p.turns.Take(ctx)
	if err != nil {
		return cancelled(req.Reason), nil
	}
	defer p.turns.Give()
	if waited {
		req.Shell = p.classify(ctx, req)
		if d, ok := p.allowedMeanwhile(ctx, &req); ok {
			return d, nil
		}
	}
	return ask(req)
}

func (p *Policy) allowedMeanwhile(ctx context.Context, req *domain.ApprovalRequest) (domain.Decision, bool) {
	if len(req.HookAsks) > 0 || p.mustAsk(*req) || req.Extension != "" && req.Action.Kind != domain.ActionCommand {
		return domain.Decision{}, false
	}
	if d, ok := p.automatic(ctx, req); ok {
		return d, true
	}
	if req.Extension == "" && p.autopilotRuns(*req) {
		return p.changedUnderAutopilot(*req, domain.Decision{Allowed: true, Source: domain.SourceAutopilot}), true
	}
	return domain.Decision{}, false
}

func (p *Policy) cannotAsk(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, bool) {
	if ctx.Err() != nil {
		return cancelled(req.Reason), true
	}
	if p.prompter == nil {
		return p.noChannel(ctx, req, domain.ErrNoChannel), true
	}
	return domain.Decision{}, false
}

func (p *Policy) prompt(ctx context.Context, req domain.ApprovalRequest, answered func(context.Context, domain.ApprovalRequest, domain.Answer) (domain.Decision, error)) (domain.Decision, error) {
	answer, err := p.prompter.Ask(ctx, req)
	switch {
	case ctx.Err() != nil, errors.Is(err, domain.ErrPromptCancelled):
		decision := cancelled(req.Reason)
		decision.Prompted = true
		return decision, nil
	case errors.Is(err, domain.ErrNoChannel):
		return p.noChannel(ctx, req, err), nil
	case err != nil:
		return domain.Decision{}, fmt.Errorf("asking for approval: %w", err)
	}
	decision, err := answered(ctx, req, answer)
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
	case domain.ChoiceStopAsking:
		return p.stopAsking(ctx, req)
	case domain.ChoiceAllowBatch, domain.ChoiceDenyBatch:
		if len(req.Batch) == 0 {
			return domain.Decision{}, errors.New("asking for approval: allowing or denying several calls together wasn't offered for this call")
		}
		return p.answerBatch(req, answer.Choice == domain.ChoiceAllowBatch), nil
	}
	return domain.Decision{}, fmt.Errorf("asking for approval: unknown choice %d", answer.Choice)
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
	if !effect.Saved() {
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

func (p *Policy) autopilotWouldRun(ctx context.Context, req domain.ApprovalRequest) bool {
	if req.Autopilot || len(req.HookAsks) > 0 {
		return false
	}
	req.Autopilot = true
	if !p.autopilotApplies(req) || p.mustAsk(req) {
		return false
	}
	if req.SealedOff {
		return true
	}
	req.Shell = p.classify(ctx, req)
	return !p.hold(req).Asks()
}

func (p *Policy) askedKind(req domain.ApprovalRequest) asks.Kind {
	kinds := p.kindsFor(req)
	switch {
	case req.Review != domain.NoReview, !p.autopilotApplies(req):
		return asks.Kind{}
	case req.OutcomeUnknownRepeat && kinds.Has(asks.Repeats):
		return asks.Repeats
	case req.ToolChange != domain.ToolUnchanged && kinds.Has(asks.ChangedTools):
		return asks.ChangedTools
	}
	return p.hold(req).Kind()
}

func (p *Policy) noChannel(ctx context.Context, req domain.ApprovalRequest, cause error) domain.Decision {
	autopilotWouldRun := p.autopilotWouldRun(ctx, req)
	why, there, advice := detailNoTerminal, "there is ", ""
	if errors.Is(cause, domain.ErrInBackground) {
		why, there, advice = domain.ErrInBackground.Error(), "", detailToForeground
	}
	if req.OutcomeUnknownRepeat {
		also := detailAlsoAutopilot
		if autopilotWouldRun {
			also = ""
		}
		why = detailRepeat + also + ", and " + there + why
	}
	switch {
	case !autopilotWouldRun:
	case req.Reason == domain.AsksAutopilotOff:
		why += detailOffNoAsking
	default:
		why += detailAutopilotOff
	}
	detail := detailUnavailable + why + advice
	return domain.Decision{Allowed: false, Source: domain.SourceNoChannel, Detail: joinNotices(joinNotices(req.Notice, req.Reason), detail), Reason: req.Reason, Asked: p.askedKind(req)}
}

func (p *Policy) reason(req domain.ApprovalRequest) string {
	lost := req.Shell.LostWork
	switch first := p.firstReason(req); {
	case first != "":
		return domain.AsksAlso(first, lost.Why())
	case lost.Asks():
		return domain.AsksWithoutAutopilot(lost)
	}
	return p.usualReason(req)
}

func (p *Policy) firstReason(req domain.ApprovalRequest) string {
	switch {
	case req.OutcomeUnknownRepeat:
		return domain.AsksRepeat
	case req.ToolChange != domain.ToolUnchanged:
		return domain.AsksToolChanged(req.Action.Tool, req.ToolChange)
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
