package domain

import (
	"fmt"
	"slices"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type PendingCall struct {
	Call         conversation.ToolCall
	ParentCallID string
	State        CallState
	Action       Action
	HasAction    bool
	Launch       Launch
	Hashes       EditHashes
	Last         *Recovery
}

type Resumed struct {
	History                      []conversation.Message
	Pending                      []PendingCall
	Unknown                      []Action
	LastEnd                      string
	Usage                        conversation.Usage
	NoUserMessageSinceCompaction bool
	Typed                        map[int]string
	FromZest                     map[int]ZestMessage
	Context                      int64
	ContextFrom                  int
	PendingReview                string
	PendingUndo                  string
	Undoable                     []Undoable
	Instructions                 []InstructionsSent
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
	if r.FromZest == nil {
		r.FromZest = map[int]ZestMessage{}
	}
	r.FromZest[len(r.History)] = z
	r.History = append(r.History, conversation.UserMessage(e.Text, nil))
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

func (r *Resumed) measure(a Assistant) {
	used, _ := a.Usage.ContextAfter(a.Kept)
	if a.Kept && a.Usage.Compactions > 0 {
		r.ContextFrom = len(r.History)
	}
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
		results = append(results, t.results[c.ID].ToolResult(c.ID))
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
	var r Resumed
	var open *turn
	actions := map[string]Action{}
	tries, summaries := map[string]int{}, map[string]int{}
	nested := nestedCalls{calls: map[string]*PendingCall{}, ended: map[string]bool{}}
	undo := undoLog{started: map[string]Undoable{}}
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
		if e.ParentCallID != "" {
			if err := nested.apply(e); err != nil {
				return Resumed{}, err
			}
			continue
		}
		undo.hook(e)
		switch e.Type {
		case RecordUserMessage:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			if e.Typed != "" {
				if r.Typed == nil {
					r.Typed = map[int]string{}
				}
				r.Typed[len(r.History)] = e.Typed
			}
			r.History = append(r.History, conversation.UserMessage(e.Text, e.Images))
			r.PendingReview = ""
			r.PendingUndo = ""
			r.LastEnd = ""
			r.NoUserMessageSinceCompaction = false
		case RecordCompaction:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			r.Usage = r.Usage.Add(e.Assistant.Usage)
			if e.Assistant.Kept {
				r.ContextFrom, r.Context = len(r.History), 0
				r.History = append(r.History, e.Assistant.Message)
				r.LastEnd = ""
				r.NoUserMessageSinceCompaction = true
			}
		case RecordRunCompleted, RecordRunFailed, RecordRunCancelled:
			r.LastEnd = e.End.Reason
			r.endSummary(e, summaries)
		case RecordAssistantMessage:
			if err := closeTurn(e); err != nil {
				return Resumed{}, err
			}
			r.Usage = r.Usage.Add(e.Assistant.Usage)
			r.measure(e.Assistant)
			if !e.Assistant.Kept {
				continue
			}
			r.History = append(r.History, e.Assistant.Message)
			if e.Assistant.Usage.Compactions > 0 {
				r.NoUserMessageSinceCompaction = true
			}
			if calls := e.Assistant.Message.ToolCalls(); len(calls) > 0 {
				open = newTurn(calls)
			}
		case RecordUsage:
			r.Usage = r.Usage.Add(e.Usage)
		case RecordReview:
			if e.Text != "" {
				r.PendingReview = e.Text
			}
		case RecordBackgroundEnded:
			undo.ended(e)
		case RecordForked:
			undo = undoLog{started: map[string]Undoable{}}
			r.Usage, r.Context, r.PendingReview, r.PendingUndo = conversation.Usage{}, 0, "", e.Text
		case RecordUndo:
			if len(e.Undo.Failed) == 0 {
				undo.undone(e.Undo.ID)
			}
			r.PendingUndo = JoinNotices(r.PendingUndo, e.Text)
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
			undo.apply(e, actions)
			if e.Type == RecordToolCompleted && len(e.Result.Instructions.Folders) > 0 {
				r.Instructions = append(r.Instructions, e.Result.Instructions)
			}
			if e.Type == RecordRecovery && !e.Recovery.Pending && e.Recovery.Result.Status == ResultOutcomeUnknown {
				if a, ok := actions[e.CallID]; ok {
					r.Unknown = append(r.Unknown, a)
				}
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
	r.Undoable = undo.done
	return r, nil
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
}

func (n *nestedCalls) apply(e Entry) error {
	if !e.Type.CallRecord() {
		return fmt.Errorf("%w: record %d (%s) names a parent call, which only a tool call's records may", ErrDamaged, e.Seq, e.Type)
	}
	key := e.ParentCallID + "\x00" + e.CallID
	p, seen := n.calls[key]
	switch {
	case !seen && e.Type != RecordToolRequested:
		return fmt.Errorf("%w: record %d (%s) names call %s of %s before its tool_requested record", ErrDamaged, e.Seq, e.Type, e.CallID, e.ParentCallID)
	case seen && e.Type == RecordToolRequested:
		return fmt.Errorf("%w: record %d requests call %s of %s a second time", ErrDamaged, e.Seq, e.CallID, e.ParentCallID)
	case n.ended[key]:
		return fmt.Errorf("%w: record %d (%s) comes after call %s of %s already has a result", ErrDamaged, e.Seq, e.Type, e.CallID, e.ParentCallID)
	}
	if !seen {
		p = &PendingCall{Call: conversation.ToolCall{ID: e.CallID, Name: e.Tool}, ParentCallID: e.ParentCallID, State: StateNone}
		n.calls[key] = p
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

func (n *nestedCalls) running() []PendingCall {
	var out []PendingCall
	for _, key := range n.order {
		if p := n.calls[key]; !n.ended[key] && p.State == StateToolLaunched {
			out = append(out, *p)
		}
	}
	return out
}

type undoLog struct {
	blocker map[string]string
	started map[string]Undoable
	done    []Undoable
}

func (u *undoLog) apply(e Entry, actions map[string]Action) {
	if e.Type == RecordNotRun && e.Before != "" && e.Snapshot != "" && e.ParentCallID == "" {
		u.done = append(u.done, Undoable{ID: e.CallID, Action: Action{Kind: ActionHook, Tool: "before_tool", Command: u.blocker[e.CallID]}, At: e.Time, Before: e.Before, After: e.Snapshot})
		return
	}
	a, ok := actions[e.CallID]
	if !ok || !Snapshotted(a) {
		return
	}
	switch e.Type {
	case RecordToolStarted:
		u.started[e.CallID] = Undoable{ID: e.CallID, Action: a, At: e.Time, Before: e.Snapshot, Previous: e.Previous}
	case RecordToolCompleted, RecordRecovery:
		s, ok := u.started[e.CallID]
		if !ok || (e.Type == RecordRecovery && (e.Recovery.Pending || e.Snapshot == "")) {
			return
		}
		delete(u.started, e.CallID)
		s.After, s.Left = e.Snapshot, e.Left
		u.done = append(u.done, s)
	}
}

func (u *undoLog) hook(e Entry) {
	if e.Type == RecordHookRun && e.CallID != "" && e.Hook.Status == HookStatusFailed {
		if u.blocker == nil {
			u.blocker = map[string]string{}
		}
		u.blocker[e.CallID] = strings.Join(e.Hook.Command, " ")
	}
	if e.HookID == "" || (e.Type != RecordHookStarted && e.Type != RecordHookRun) {
		return
	}
	switch e.Type {
	case RecordHookStarted:
		command := strings.Join(e.Hook.Command, " ")
		if s, ok := u.started[e.HookID]; ok {
			s.Action.Command += HookCommandSeparator + command
			u.started[e.HookID] = s
			return
		}
		u.started[e.HookID] = Undoable{ID: e.HookID, Action: Action{Kind: ActionHook, Command: command}, At: e.Time, Before: e.Snapshot}
	case RecordHookRun:
		s, ok := u.started[e.HookID]
		if !ok {
			return
		}
		delete(u.started, e.HookID)
		s.After = e.Snapshot
		u.done = append(u.done, s)
	}
}

func (u *undoLog) ended(e Entry) {
	for i := range u.done {
		if u.done[i].ID == e.CallID && u.done[i].Action.Background {
			u.done[i].After = e.Snapshot
		}
	}
}

func (u *undoLog) undone(callID string) {
	for i, d := range slices.Backward(u.done) {
		if d.ID == callID {
			u.done = slices.Delete(u.done, i, i+1)
			return
		}
	}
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
