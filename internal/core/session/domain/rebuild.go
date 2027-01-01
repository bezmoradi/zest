package domain

import (
	"cmp"
	"fmt"
	"slices"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type PendingCall struct {
	Call         conversation.ToolCall
	ParentCallID string
	Agent        string
	State        CallState
	Action       Action
	HasAction    bool
	Launch       Launch
	Hashes       EditHashes
	Last         *Recovery
}

type Compaction struct {
	Seq  int64
	From int
	To   int
}

type Resumed struct {
	History                      []conversation.Message
	Pending                      []PendingCall
	Unknown                      []Action
	LastEnd                      string
	Usage                        conversation.Usage
	NoUserMessageSinceCompaction bool
	Typed                        map[int]string
	PromptSeqs                   map[int]int64
	Asked                        []int
	FromZest                     map[int]ZestMessage
	Web                          map[int][]conversation.WebCall
	Builds                       map[int][]BuildReport
	OwnCommands                  map[int][]OwnCommand
	PendingCommands              []OwnCommand
	Context                      int64
	ContextFrom                  int
	JustCompacted                bool
	Compactions                  []Compaction
	Effort                       conversation.Effort
	PendingReview                string
	PendingAgents                []AgentAnswer
	PendingUndo                  string
	Undoable                     []Undoable
	Unfinished                   []string
	Instructions                 []InstructionsSent
	Builder                      *Resumed
	BuilderFresh                 bool
	BuilderUndo                  string
	PendingBuild                 *PendingBuild
	Delivered                    *PendingBuild
	Policy                       *Policy
	Undone                       bool
	PassedOver                   bool
	ReviewRan                    bool
	ToldBefore                   conversation.Told
	DropThinking                 bool
	System                       string
	Tools                        []conversation.ToolSpec
	Worked                       bool
}

const (
	contextLimitReason = "context_limit"
	finishedReason     = "finished"
)

type PendingBuild struct {
	CallID string
	Text   string
	Before string
}

type AgentAnswer struct {
	Name string
	Task string
	Text string
}

type ZestMessage struct {
	Type  RecordType
	Hook  HookRecord
	Try   int
	Limit string
}

func (r *Resumed) addFromZest(e Entry, tries map[string]int, summaries map[string]int) {
	z := ZestMessage{Type: e.Type, Hook: e.Hook}
	switch e.Type {
	case RecordOutputLimitContinue:
		tries[e.RunID]++
		z.Try = tries[e.RunID]
	case RecordLimitSummary:
		summaries[e.RunID] = len(r.History)
	}
	r.markFromZest(z)
	sent := conversation.UserMessage(e.Text, nil)
	sent.From = conversation.SpeakerZest
	if e.Type == RecordHookRun {
		sent.From = conversation.SpeakerProgram
	}
	r.History = append(r.History, sent)
}

func (r *Resumed) markFromZest(z ZestMessage) {
	if r.FromZest == nil {
		r.FromZest = map[int]ZestMessage{}
	}
	r.FromZest[len(r.History)] = z
}

func (r *Resumed) addBuild(report *BuildReport) {
	if report == nil {
		return
	}
	if r.Builds == nil {
		r.Builds = map[int][]BuildReport{}
	}
	r.Builds[len(r.History)] = append(r.Builds[len(r.History)], *report)
}

func (r *Resumed) endSummary(e Entry, summaries map[string]int) {
	i, ok := summaries[e.RunID]
	if !ok {
		return
	}
	z := r.FromZest[i]
	z.Limit = e.End.Limit
	r.FromZest[i] = z
}

func (r *Resumed) compacted(e Entry) error {
	summarized := len(r.History) - e.Assistant.LeftOut
	if summarized < r.ContextFrom {
		return fmt.Errorf("%w: record %d says it left out %d messages, more than the conversation holds", ErrDamaged, e.Seq, e.Assistant.LeftOut)
	}
	r.ToldBefore = r.ToldBefore.After(r.History[r.ContextFrom:summarized])
	at := len(r.History)
	if e.Assistant.StillSent {
		at = summarized
	}
	r.Compactions = append(r.Compactions, Compaction{Seq: e.Seq, From: r.ContextFrom, To: at})
	r.ContextFrom, r.JustCompacted = at, true
	r.Effort.Start = r.Effort.Top
	r.NoUserMessageSinceCompaction = true
	r.DropThinking = r.DropThinking && e.Assistant.StillSent
	return nil
}

func (r *Resumed) placeSummary(m conversation.Message) {
	at := r.ContextFrom
	r.History = slices.Insert(r.History, at, m)
	for i, asked := range r.Asked {
		if asked >= at {
			r.Asked[i]++
		}
	}
	r.FromZest, r.Typed, r.PromptSeqs = movedUp(r.FromZest, at), movedUp(r.Typed, at), movedUp(r.PromptSeqs, at)
	r.Web, r.Builds, r.OwnCommands = movedUp(r.Web, at), movedUp(r.Builds, at), movedUp(r.OwnCommands, at)
}

func movedUp[T any](byMessage map[int]T, from int) map[int]T {
	if byMessage == nil {
		return nil
	}
	moved := make(map[int]T, len(byMessage))
	for i, v := range byMessage {
		if i >= from {
			i++
		}
		moved[i] = v
	}
	return moved
}

func (r *Resumed) measure(a Assistant) {
	used, _ := a.Usage.ContextAfter(a.Kept)
	r.Context = used
}

type turn struct {
	calls   []conversation.ToolCall
	results map[string]Result
	state   map[string]*PendingCall
}

func newTurn(calls []conversation.ToolCall) *turn {
	t := &turn{calls: calls, results: map[string]Result{}, state: map[string]*PendingCall{}}
	for _, c := range calls {
		t.state[c.ID] = &PendingCall{Call: c, State: StateNone}
	}
	return t
}

func (t *turn) complete() bool {
	return len(t.results) == len(t.calls)
}

func (t *turn) message() conversation.Message {
	results := make([]conversation.ToolResult, 0, len(t.calls))
	for _, c := range t.calls {
		results = append(results, t.results[c.ID].ToolResult(c))
	}
	return conversation.ToolResults(results)
}

func (t *turn) pending() []PendingCall {
	var out []PendingCall
	for _, c := range t.calls {
		if _, done := t.results[c.ID]; !done {
			out = append(out, *t.state[c.ID])
		}
	}
	return out
}

func Rebuild(entries []Entry) (Resumed, error) {
	r := Resumed{Unknown: unsureActions(entries), Effort: conversation.Effort{Start: conversation.EffortDefault}}
	model, answeredBy, answered := "", "", false
	settleEffort := func() {
		r.Effort = r.Effort.After(r.History[r.ContextFrom:], answered && answeredBy == model)
		answeredBy, answered = model, true
	}
	var open *turn
	actions := map[string]Action{}
	tries, summaries := map[string]int{}, map[string]int{}
	nested := nestedCalls{calls: map[string]*PendingCall{}, ended: map[string]bool{}, runs: map[string]string{}}
	undo := newTaskLog()
	var builder []Entry
	begunRun := ""
	closeTurn := func(e Entry) error {
		if open == nil {
			return nil
		}
		if !open.complete() {
			missing := open.pending()[0].Call.ID
			return fmt.Errorf("%w: record %d comes before call %s has a result", ErrDamaged, e.Seq, missing)
		}
		r.History = append(r.History, open.message())
		open = nil
		return nil
	}
	for _, e := range entries {
		if e.Agent == AgentBuilder {
			builder = append(builder, e)
			r.Usage = r.Usage.Add(e.Usage).Add(e.Assistant.Usage)
			undo.edited(e)
			if e.Type == RecordUserMessage {
				r.BuilderUndo = ""
			}
			continue
		}
		if e.ParentCallID != "" {
			if err := checkParentCall(open, actions, e); err != nil {
				return Resumed{}, err
			}
			if err := nested.apply(e); err != nil {
				return Resumed{}, err
			}
			r.ReviewRan = r.ReviewRan || e.Type == RecordToolLaunched && e.Agent != AgentOfUser
			continue
		}
		undo.apply(e)
		switch e.Type {
		case RecordUserMessage:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			if e.FromZest {
				r.markFromZest(ZestMessage{Type: e.Type})
			}
			if e.Typed != "" {
				if r.Typed == nil {
					r.Typed = map[int]string{}
				}
				r.Typed[len(r.History)] = e.Typed
			}
			if r.PromptSeqs == nil {
				r.PromptSeqs = map[int]int64{}
			}
			r.PromptSeqs[len(r.History)] = e.Seq
			sent := conversation.UserMessage(e.Text, e.Images)
			sent.Date, sent.Mode, sent.Web, sent.Tools, sent.Guide = e.Date, e.Mode, e.Web, e.ToolChanges, e.Guide
			sent.ByUser, sent.Note = e.ByUser, e.Note
			if e.FromZest {
				sent.From = conversation.SpeakerZest
			}
			if e.RunID != begunRun && !e.FromZest {
				r.Worked, r.Delivered = false, nil
				if r.PendingBuild == nil {
					r.Asked = nil
				}
			}
			if !e.FromZest {
				r.Asked = append(r.Asked, len(r.History))
			}
			r.History = append(r.History, sent)
			if e.Note != "" {
				r.PendingReview, r.PendingAgents, r.PendingCommands, r.PendingUndo = "", nil, nil, ""
			}
			begunRun = e.RunID
			if e.ShellEnded || e.Delivers != "" {
				r.Worked = true
			}
			if e.Delivers != "" && r.PendingBuild != nil {
				r.Delivered, r.PendingBuild = r.PendingBuild, nil
			}
			r.LastEnd = ""
			r.NoUserMessageSinceCompaction = false
		case RecordCompaction:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			r.Usage = r.Usage.Add(e.Assistant.Usage)
			if e.Assistant.Kept {
				settleEffort()
				if err := r.compacted(e); err != nil {
					return Resumed{}, err
				}
				r.Context = 0
				r.placeSummary(e.Assistant.Message)
				r.LastEnd = ""
			}
		case RecordRunCompleted, RecordRunFailed, RecordRunCancelled:
			r.LastEnd = e.End.Reason
			if r.LastEnd == finishedReason {
				r.Worked = false
			}
			r.endSummary(e, summaries)
		case RecordAssistantMessage:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			begunRun = e.RunID
			settleEffort()
			r.Usage = r.Usage.Add(e.Assistant.Usage)
			r.measure(e.Assistant)
			if !e.Assistant.Kept {
				continue
			}
			if len(e.Assistant.Web) > 0 {
				r.Worked = true
				if r.Web == nil {
					r.Web = map[int][]conversation.WebCall{}
				}
				r.Web[len(r.History)] = e.Assistant.Web
			}
			r.JustCompacted = false
			if e.Assistant.Usage.Compactions > 0 {
				if err := r.compacted(e); err != nil {
					return Resumed{}, err
				}
			}
			r.History = append(r.History, e.Assistant.Message)
			if calls := e.Assistant.Message.ToolCalls(); len(calls) > 0 {
				open = newTurn(calls)
			}
		case RecordBuilderStarted:
			r.System, r.Tools = e.System, e.Tools
		case RecordModelChanged:
			model = e.Model
		case RecordEffort:
			if len(r.History) == 0 || !r.History[len(r.History)-1].SaysSomethingNew() {
				return Resumed{}, fmt.Errorf("%w: record %d (%s) doesn't follow a user message", ErrDamaged, e.Seq, e.Type)
			}
			r.History[len(r.History)-1].Effort = e.Effort
		case RecordThinkingDropped:
			r.DropThinking = true
		case RecordUsage:
			r.Usage = r.Usage.Add(e.Usage)
		case RecordReview:
			if e.Text != "" {
				r.PendingReview = e.Text
			}
		case RecordAgent:
			if e.Text != "" {
				r.PendingAgents = append(r.PendingAgents, AgentAnswer{Name: e.AgentRun.Name, Task: e.AgentRun.Task, Text: e.Text})
			}
		case RecordUserCommand:
			if r.OwnCommands == nil {
				r.OwnCommands = map[int][]OwnCommand{}
			}
			r.OwnCommands[len(r.History)] = append(r.OwnCommands[len(r.History)], e.OwnCommand)
			r.PendingCommands = append(r.PendingCommands, e.OwnCommand)
		case RecordPolicyChanged:
			policy := e.Policy
			r.Policy = &policy
		case RecordForked:
			undo = newTaskLog()
			r.Delivered = nil
			if r.PendingBuild != nil {
				r.PendingBuild.Before = ""
			}
			r.Usage, r.Context, r.PendingReview, r.PendingAgents, r.PendingUndo = conversation.Usage{}, 0, "", nil, e.Text
		case RecordBuildEnded:
			r.PendingBuild = &PendingBuild{CallID: e.CallID, Text: e.Text, Before: undo.before(e.CallID)}
			r.addBuild(e.Result.Report)
		case RecordUndo:
			r.PendingUndo = JoinNotices(r.PendingUndo, e.Text)
			if len(builder) > 0 {
				r.BuilderUndo = JoinNotices(r.BuilderUndo, e.Text)
			}
		case RecordHookRun, RecordOutputLimitContinue, RecordLimitSummary:
			if e.Text == "" {
				continue
			}
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			r.addFromZest(e, tries, summaries)
		case RecordToolRequested, RecordApprovalResolved, RecordToolStarted, RecordToolLaunched, RecordEditWriting,
			RecordToolRejected, RecordNotRun, RecordToolCompleted, RecordRecovery:
			if err := applyCall(open, e, actions); err != nil {
				return Resumed{}, err
			}
			switch e.Type {
			case RecordToolStarted:
				undo.started(e)
				r.Worked = true
			case RecordToolLaunched:
				undo.launched(e, actions[e.CallID])
			}
			undo.edited(e)
			if e.Type == RecordToolCompleted && e.Result.Started && (r.PendingBuild == nil || r.PendingBuild.CallID != e.CallID) {
				r.PendingBuild = &PendingBuild{CallID: e.CallID, Before: undo.before(e.CallID)}
			}
			if e.Type == RecordToolCompleted {
				r.addBuild(e.Result.Report)
			}
			if e.Type == RecordToolCompleted && len(e.Result.Instructions.Folders) > 0 {
				r.Instructions = append(r.Instructions, e.Result.Instructions)
			}
		}
	}
	if open != nil {
		if open.complete() {
			r.History = append(r.History, open.message())
		} else {
			r.Pending = open.pending()
		}
	}
	r.Pending = append(r.Pending, nested.running()...)
	r.Undoable, r.Unfinished = undo.result()
	r.Undone, r.PassedOver = undo.undone, undo.passed
	if answeredBy != model {
		r.Effort.Top = ""
	}
	if err := r.rebuildBuilder(builder); err != nil {
		return Resumed{}, err
	}
	return r, nil
}

func (r *Resumed) rebuildBuilder(entries []Entry) error {
	from := 0
	for i, e := range entries {
		switch e.Type {
		case RecordBuilderStarted:
			from = i
		case RecordRunFailed:
			if e.End.Reason == contextLimitReason {
				from = i + 1
			}
		}
	}
	if from == len(entries) {
		r.BuilderFresh = from > 0
		return nil
	}
	parents := map[string]string{}
	own := make([]Entry, 0, len(entries)-from)
	for _, e := range entries[from:] {
		if e.CallID != "" {
			parents[e.CallID] = e.ParentCallID
		}
		e.Agent, e.ParentCallID = "", ""
		own = append(own, e)
	}
	b, err := Rebuild(own)
	if err != nil {
		return fmt.Errorf("the builder's records: %w", err)
	}
	if b.System == "" {
		return fmt.Errorf("%w: the builder's records have no %s record", ErrDamaged, RecordBuilderStarted)
	}
	for _, p := range b.Pending {
		p.Agent, p.ParentCallID = AgentBuilder, parents[p.Call.ID]
		r.Pending = append(r.Pending, p)
	}
	b.Pending = nil
	r.Builder = &b
	return nil
}

func applyCall(open *turn, e Entry, actions map[string]Action) error {
	if open == nil {
		return fmt.Errorf("%w: record %d (%s) names call %s outside a turn with tool calls", ErrDamaged, e.Seq, e.Type, e.CallID)
	}
	p, ok := open.state[e.CallID]
	if !ok {
		return fmt.Errorf("%w: record %d (%s) names call %s, which the last assistant turn doesn't hold", ErrDamaged, e.Seq, e.Type, e.CallID)
	}
	if _, done := open.results[e.CallID]; done {
		return fmt.Errorf("%w: record %d (%s) comes after call %s already has a result", ErrDamaged, e.Seq, e.Type, e.CallID)
	}
	if e.Type == RecordToolRequested {
		actions[e.CallID] = e.Action
	}
	if err := p.accepts(e); err != nil {
		return err
	}
	if result, done := p.apply(e); done {
		open.results[e.CallID] = result
	}
	return nil
}

func (p *PendingCall) accepts(e Entry) error {
	if e.Type == RecordEditWriting && (!p.HasAction || p.Action.Kind != ActionEdit) {
		return fmt.Errorf("%w: record %d (%s) names call %s, whose action isn't an edit", ErrDamaged, e.Seq, e.Type, e.CallID)
	}
	return nil
}

func (p *PendingCall) apply(e Entry) (Result, bool) {
	switch e.Type {
	case RecordToolRequested:
		p.State = StateToolRequested
		p.Action = e.Action
		p.HasAction = true
	case RecordApprovalResolved:
		p.State = StateApprovalResolved
	case RecordToolStarted:
		p.State = StateToolStarted
	case RecordToolLaunched:
		p.State = StateToolLaunched
		p.Launch = e.Launch
	case RecordEditWriting:
		p.State = StateEditWriting
		p.Hashes = e.Hashes
	case RecordRecovery:
		if e.Recovery.Pending {
			last := e.Recovery
			p.Last = &last
			return Result{}, false
		}
		return e.Recovery.Result, true
	default:
		return e.Result, true
	}
	return Result{}, false
}

type nestedCalls struct {
	order []string
	calls map[string]*PendingCall
	ended map[string]bool
	runs  map[string]string
}

func (n *nestedCalls) apply(e Entry) error {
	if !e.Type.NestedCallRecord() {
		return fmt.Errorf("%w: record %d (%s) names a parent call, which only the records of a tool call and of its extensions' runs may", ErrDamaged, e.Seq, e.Type)
	}
	key := e.ParentCallID + "\x00" + e.CallID
	p, seen := n.calls[key]
	if seen && e.Type.StartsCall() && (n.ended[key] || n.runs[key] != e.RunID) {
		seen = false
		delete(n.ended, key)
		n.order = slices.DeleteFunc(n.order, func(k string) bool { return k == key })
	}
	switch {
	case !seen && !e.Type.StartsCall():
		return fmt.Errorf("%w: record %d (%s) names call %s of %s before its tool_requested record", ErrDamaged, e.Seq, e.Type, e.CallID, e.ParentCallID)
	case seen && e.Type == RecordToolRequested:
		return fmt.Errorf("%w: record %d requests call %s of %s a second time", ErrDamaged, e.Seq, e.CallID, e.ParentCallID)
	case n.ended[key]:
		return fmt.Errorf("%w: record %d (%s) comes after call %s of %s already has a result", ErrDamaged, e.Seq, e.Type, e.CallID, e.ParentCallID)
	}
	if !e.Type.CallRecord() {
		return nil
	}
	if !seen {
		p = &PendingCall{Call: conversation.ToolCall{ID: e.CallID, Name: e.Tool}, ParentCallID: e.ParentCallID, Agent: e.Agent, State: StateNone}
		n.calls[key] = p
		n.runs[key] = e.RunID
		n.order = append(n.order, key)
	}
	if err := p.accepts(e); err != nil {
		return err
	}
	if _, done := p.apply(e); done {
		n.ended[key] = true
	}
	return nil
}

func checkParentCall(open *turn, requested map[string]Action, e Entry) error {
	if open != nil {
		if p, ok := open.state[e.ParentCallID]; ok {
			if !p.HasAction {
				return fmt.Errorf("%w: record %d (%s) names parent call %s before its tool_requested record", ErrDamaged, e.Seq, e.Type, e.ParentCallID)
			}
			if _, done := open.results[e.ParentCallID]; done {
				return fmt.Errorf("%w: record %d (%s) comes after its parent call %s already has a result", ErrDamaged, e.Seq, e.Type, e.ParentCallID)
			}
			return nil
		}
	}
	if _, ok := requested[e.ParentCallID]; ok {
		return fmt.Errorf("%w: record %d (%s) comes after its parent call %s already has a result", ErrDamaged, e.Seq, e.Type, e.ParentCallID)
	}
	return nil
}

func (n *nestedCalls) running() []PendingCall {
	var out []PendingCall
	for _, key := range n.order {
		if p := n.calls[key]; !n.ended[key] && p.State == StateToolLaunched {
			out = append(out, *p)
		}
	}
	return out
}

type taskLog struct {
	tasks      []Undoable
	undone     bool
	passed     bool
	open       map[string]bool
	idle       map[string]bool
	background map[string]string
	runs       map[string]string
	edits      map[string]string
	roots      map[string]string
}

func newTaskLog() taskLog {
	return taskLog{open: map[string]bool{}, idle: map[string]bool{}, background: map[string]string{}, runs: map[string]string{}, edits: map[string]string{}, roots: map[string]string{}}
}

func (u *taskLog) root(runID string) string {
	return cmp.Or(u.roots[runID], runID)
}

func (u *taskLog) find(runID string) *Undoable {
	for i := range u.tasks {
		if u.tasks[i].ID == u.root(runID) {
			return &u.tasks[i]
		}
	}
	return nil
}

func (u *taskLog) before(callID string) string {
	if t := u.find(u.runs[callID]); t != nil {
		return t.Before
	}
	return ""
}

func (u *taskLog) apply(e Entry) {
	switch e.Type {
	case RecordSnapshotBefore:
		if e.Continues != "" && u.find(e.Continues) != nil {
			u.roots[e.RunID] = e.Continues
			u.open[e.Continues] = true
			return
		}
		u.tasks = append(u.tasks, Undoable{ID: e.RunID, Prompt: e.Text, At: e.Time, Before: e.Snapshot, Repository: e.Repository})
		u.open[e.RunID] = true
		u.idle[e.RunID] = e.NothingRan
	case RecordSnapshotAfter:
		if t := u.find(e.RunID); t != nil {
			t.After, t.Failure, t.Ended = e.Snapshot, e.Text, e.Time
			delete(u.open, u.root(e.RunID))
		}
	case RecordBackgroundEnded:
		runID, ok := u.background[e.CallID]
		t := u.find(runID)
		if !ok || t == nil {
			return
		}
		delete(u.background, e.CallID)
		t.Waiting--
		if !u.open[u.root(runID)] {
			t.After, t.Ended = e.Snapshot, e.Time
		}
	case RecordUndo:
		if e.Undo.Finished() {
			u.tasks = slices.DeleteFunc(u.tasks, func(t Undoable) bool { return t.ID == e.Undo.ID })
			u.undone = u.undone || !e.Undo.NothingBack()
			u.passed = u.passed || e.Undo.NothingBack()
		} else if t := u.find(e.Undo.ID); t != nil {
			t.Tried = true
		}
	}
}

func (u *taskLog) edited(e Entry) {
	if e.Type == RecordToolRequested && e.Action.Kind == ActionEdit {
		u.edits[e.CallID] = e.Action.Path
	}
	path, ok := u.edits[e.CallID]
	if !ok || !e.completes() {
		return
	}
	if t := u.find(u.runs[cmp.Or(e.ParentCallID, e.CallID)]); t != nil {
		t.Edited = append(t.Edited, path)
	}
}

func (e Entry) completes() bool {
	return e.Type == RecordToolCompleted && e.Result.Status == ResultCompleted || e.Type == RecordRecovery && e.Recovery.Result.Status == ResultCompleted
}

func (u *taskLog) started(e Entry) {
	u.runs[e.CallID] = e.RunID
}

func (u *taskLog) launched(e Entry, a Action) {
	runID := u.runs[e.CallID]
	if t := u.find(runID); t != nil && a.runsInBackground() && t.Before != "" {
		u.background[e.CallID] = runID
		t.Waiting++
	}
}

func (a Action) runsInBackground() bool {
	return a.Kind == ActionCommand && a.Background
}

func (u *taskLog) result() ([]Undoable, []string) {
	var tasks []Undoable
	var unfinished []string
	for _, t := range u.tasks {
		if t.Before == "" && u.idle[t.ID] {
			continue
		}
		tasks = append(tasks, t)
		if u.open[t.ID] && t.Before != "" {
			unfinished = append(unfinished, t.ID)
		}
	}
	return tasks, unfinished
}

func JoinNotices(first, second string) string {
	switch {
	case first == "":
		return second
	case second == "":
		return first
	}
	return first + "\n\n" + second
}
