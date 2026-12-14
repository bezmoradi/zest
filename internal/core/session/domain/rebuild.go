package domain

import (
	"fmt"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type PendingCall struct {
	Call      conversation.ToolCall
	State     CallState
	Action    Action
	HasAction bool
	Launch    Launch
	Hashes    EditHashes
	Last      *Recovery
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
	switch e.Type {
	case RecordToolRequested:
		p.State = StateToolRequested
		p.Action = e.Action
		p.HasAction = true
		actions[e.CallID] = e.Action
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
			return nil
		}
		open.results[e.CallID] = e.Recovery.Result
	default:
		open.results[e.CallID] = e.Result
	}
	return nil
}
