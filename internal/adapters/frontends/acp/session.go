package acp

import (
	"context"
	"crypto/rand"
	"fmt"
	"strconv"
	"sync"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	stateIdle    = "idle"
	stateRunning = "running"
	stateBlocked = "requires_action"
	titleRunes   = 100
)

const (
	jobPrompt = iota
	jobCompact
	jobRetry
	jobReview
	jobAgent
	jobTerminal
)

type outcome struct {
	messageID string
	err       error
	told      chan struct{}
}

type job struct {
	kind      int
	text      string
	byUser    []string
	line      string
	plain     bool
	focus     string
	skill     string
	arguments string
	command   string
	images    []conversation.Image
	echo      []any
	key       string
	waiters   []chan outcome
	messageID string
	inserted  bool
	ended     bool
}

type sess struct {
	a       *Agent
	id      string
	root    string
	servers []MCPServer
	host    Session
	ctx     context.Context
	stop    context.CancelFunc
	done    chan struct{}

	mu         sync.Mutex
	wake       *sync.Cond
	queue      []*job
	current    *job
	runCancel  context.CancelFunc
	closing    bool
	closed     bool
	released   bool
	held       []any
	state      string
	users      int
	responses  int
	titled     bool
	spent      conversation.Usage
	model      string
	effort     string
	setModel   string
	setEffort  string
	message    string
	stream     contracts.SanitizerStream
	streamed   bool
	tools      map[string]*toolCall
	reviews    int
	commands   int
	commandIDs string
	review     *agentdomain.PanelProgress
	rows       map[int]sentRow
}

func newSess(a *Agent, root string, servers []MCPServer) *sess {
	ctx, stop := context.WithCancel(a.ctx)
	s := &sess{a: a, root: root, servers: servers, ctx: ctx, stop: stop, done: make(chan struct{}), state: stateIdle, tools: map[string]*toolCall{}}
	s.wake = sync.NewCond(&s.mu)
	return s
}

func (s *sess) attach(id string, host Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id, s.host = id, host
	s.model = host.Info.Model
	s.effort = host.Effort.Effort()
	s.spent = host.Usage
	s.commandIDs = "command-"
	if len(host.Entries) > 0 {
		s.commandIDs += rand.Text() + "-"
	}
	for _, e := range host.Entries {
		switch {
		case userPrompt(e):
			s.users++
			s.titled = true
		case countsAsReply(e):
			s.responses++
		case e.Type == session.RecordReview, e.Type == session.RecordAgent:
			s.reviews++
		}
	}
}

func (s *sess) send(update any) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if !s.released {
		s.held = append(s.held, update)
		s.mu.Unlock()
		return
	}
	id := s.id
	s.mu.Unlock()
	s.a.conn.notify(methodSessionUpdate, updateParams{SessionID: id, Update: update})
}

func (s *sess) sendNow(update any) {
	s.a.conn.notify(methodSessionUpdate, updateParams{SessionID: s.id, Update: update})
}

func (s *sess) release() {
	s.mu.Lock()
	held := s.held
	s.held, s.released = nil, true
	s.mu.Unlock()
	for _, u := range held {
		s.sendNow(u)
	}
}

func (s *sess) start() {
	go s.work()
}

func (s *sess) enqueue(j *job) chan outcome {
	wait := make(chan outcome, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		wait <- outcome{err: sessionNotFound(s.id)}
		return wait
	}
	if j.key != "" {
		if id, ok := s.a.recallKey(s.id, j.key); ok {
			wait <- outcome{messageID: id}
			return wait
		}
		for _, other := range append([]*job{s.current}, s.queue...) {
			if other != nil && other.key == j.key && !other.inserted {
				other.waiters = append(other.waiters, wait)
				return wait
			}
		}
	}
	if len(s.queue) > 0 || s.current != nil && !s.current.ended {
		s.sendNow(s.noticeOf("info", waitsNotice))
	}
	j.waiters = append(j.waiters, wait)
	s.queue = append(s.queue, j)
	s.wake.Signal()
	return wait
}

func (s *sess) withdraw(wait chan outcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, j := range s.queue {
		for k, w := range j.waiters {
			if w != wait {
				continue
			}
			j.waiters = append(j.waiters[:k], j.waiters[k+1:]...)
			w <- outcome{err: newError(codeCancelled, "Request cancelled: the prompt was withdrawn before it was inserted")}
			if len(j.waiters) == 0 {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
			}
			return
		}
	}
}

func dropped(j *job, why string) {
	for _, w := range j.waiters {
		w <- outcome{err: newError(codeCancelled, "Request cancelled: %s", why)}
	}
	j.waiters, j.ended = nil, true
}

func (s *sess) cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.queue {
		dropped(j, "session/cancel dropped the prompt before it was inserted")
	}
	s.queue = nil
	if s.runCancel != nil {
		s.runCancel()
	}
}

func (s *sess) close() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		<-s.done
		return
	}
	s.closing = true
	for _, j := range s.queue {
		dropped(j, "the session was closed before the prompt was inserted")
	}
	s.queue = nil
	if s.runCancel != nil {
		s.runCancel()
	}
	s.wake.Broadcast()
	s.mu.Unlock()
	<-s.done
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	if s.host.Close == nil {
		return
	}
	if err := s.host.Close(); err != nil {
		s.a.cfg.Logger.Error(context.Background(), "closing an ACP session failed", "session", s.id, "error", err.Error())
	}
}

func (s *sess) work() {
	defer close(s.done)
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.closing {
			s.wake.Wait()
		}
		if s.closing {
			s.mu.Unlock()
			return
		}
		j := s.queue[0]
		s.queue = s.queue[1:]
		ctx, cancel := context.WithCancel(s.ctx)
		s.current, s.runCancel = j, cancel
		s.mu.Unlock()
		s.run(ctx, j)
		cancel()
		s.mu.Lock()
		s.current, s.runCancel = nil, nil
		s.mu.Unlock()
		s.applyPending()
	}
}

func (s *sess) run(ctx context.Context, j *job) {
	if ctx.Err() != nil {
		s.mu.Lock()
		dropped(j, "session/cancel dropped the prompt before it was inserted")
		s.mu.Unlock()
		return
	}
	var end agentdomain.RunEnd
	if j.kind == jobPrompt {
		prompt, err := s.prompt(ctx, j)
		if err != nil {
			s.failed(j, err)
			return
		}
		if err := s.host.Runner.CanSend(prompt); err != nil {
			s.failed(j, invalidParams("Invalid params: %s", s.a.cfg.Sanitizer.Sanitize(err.Error())))
			return
		}
		s.setState(stateRunning)
		end = s.host.Runner.Run(ctx, prompt)
	} else {
		s.insertCommand(j)
		s.setState(stateRunning)
		switch j.kind {
		case jobCompact:
			end = s.host.Runner.Compact(ctx, j.focus)
			if end.Reason == agentdomain.EndFinished {
				s.mu.Lock()
				id := "compaction-" + strconv.Itoa(s.responses)
				s.mu.Unlock()
				s.send(compactionUpdate{SessionUpdate: "compaction_update", CompactionID: id, Status: "completed"})
			}
		case jobReview:
			end = s.runReview(ctx, j.focus)
		case jobAgent:
			end = s.runAgent(ctx, j.focus)
		case jobTerminal:
			s.notice("warning", s.terminalNotice(j.command))
			end = agentdomain.RunEnd{Reason: agentdomain.EndFinished}
		default:
			end = s.host.Runner.Retry(ctx)
		}
	}
	s.finish(j, end)
}

func (s *sess) prompt(ctx context.Context, j *job) (agentdomain.Prompt, error) {
	if j.skill == "" {
		return agentdomain.Prompt{Text: j.text, ByUser: j.byUser, Images: j.images}, nil
	}
	text, err := s.host.SkillCommands.Expand(ctx, j.skill, j.arguments)
	switch {
	case ctx.Err() != nil:
		return agentdomain.Prompt{}, newError(codeCancelled, "Request cancelled: session/cancel stopped the prompt before it was inserted")
	case err != nil:
		return agentdomain.Prompt{}, newError(codeInternal, "Internal error: couldn't start the skill %s: %s", j.skill, s.a.cfg.Sanitizer.Sanitize(err.Error()))
	}
	return agentdomain.Prompt{Text: text, Typed: j.text, ByUser: j.byUser, Skill: j.skill, Images: j.images}, nil
}

func (s *sess) failed(j *job, err error) {
	s.mu.Lock()
	waiters := j.waiters
	j.waiters, j.ended = nil, true
	s.mu.Unlock()
	tell(waiters, outcome{err: err})
}

func (s *sess) insertCommand(j *job) {
	s.mu.Lock()
	s.commands++
	j.messageID = s.commandIDs + strconv.Itoa(s.commands)
	s.mu.Unlock()
	s.markInserted(j)
}

func (s *sess) inserted() {
	s.mu.Lock()
	j := s.current
	if j == nil || j.inserted {
		s.mu.Unlock()
		return
	}
	s.users++
	j.messageID = "user-" + strconv.Itoa(s.users)
	first := !s.titled
	s.titled = true
	s.mu.Unlock()
	s.markInserted(j)
	if first {
		s.send(infoUpdate{SessionUpdate: "session_info_update", Title: s.a.title(j.text), UpdatedAt: time.Now().UTC().Format(time.RFC3339)})
	}
}

func (s *sess) markInserted(j *job) {
	s.send(messageUpdate{SessionUpdate: "user_message", MessageID: j.messageID, Content: j.echo})
	s.mu.Lock()
	if j.key != "" {
		s.a.rememberKey(s.id, j.key, j.messageID)
	}
	j.inserted = true
	waiters := j.waiters
	j.waiters = nil
	s.mu.Unlock()
	tell(waiters, outcome{messageID: j.messageID})
}

func tell(waiters []chan outcome, out outcome) {
	for _, w := range waiters {
		out.told = make(chan struct{})
		w <- out
		<-out.told
	}
}

func (s *sess) finish(j *job, end agentdomain.RunEnd) {
	if !j.inserted {
		err := newError(codeInternal, "Internal error: %s", end.Message)
		if end.Reason == agentdomain.EndCancelled {
			err = newError(codeCancelled, "Request cancelled: the run was cancelled before the prompt was inserted")
		}
		s.failed(j, err)
	}
	s.endMessage()
	s.finalizeTools(end.Reason == agentdomain.EndCancelled)
	if end.Reason == agentdomain.EndLimit {
		s.notice("warning", end.Message)
	}
	if end.Reason == agentdomain.EndCancelled && end.Unsaved != "" {
		s.notice("warning", end.Unsaved)
	}
	if line := agentdomain.UnaskedLine(end.Unasked); line != "" {
		s.notice("info", line)
	}
	if line := end.CheckFiles.Line(); line != "" {
		s.notice("warning", line)
	}
	idle := stateUpdate{SessionUpdate: "state_update", State: stateIdle, StopReason: stopReason(end.Reason)}
	if idle.StopReason == "error" {
		idle.Error = &wireError{Code: codeInternal, Message: s.a.cfg.Sanitizer.Sanitize(end.Message)}
	}
	s.mu.Lock()
	s.state, j.ended = stateIdle, true
	s.mu.Unlock()
	s.send(idle)
}

func stopReason(r agentdomain.EndReason) string {
	switch r {
	case agentdomain.EndFinished:
		return "end_turn"
	case agentdomain.EndOutputLimit:
		return "max_tokens"
	case agentdomain.EndRefused:
		return "refusal"
	case agentdomain.EndCancelled:
		return "cancelled"
	case agentdomain.EndLimit:
		return "max_turn_requests"
	}
	return "error"
}

func (s *sess) setState(state string) {
	s.mu.Lock()
	if s.state == state {
		s.mu.Unlock()
		return
	}
	s.state = state
	s.mu.Unlock()
	s.send(stateUpdate{SessionUpdate: "state_update", State: state})
}

func (s *sess) currentState() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *sess) notice(severity, text string) {
	s.send(s.noticeOf(severity, text))
}

func (s *sess) noticeOf(severity, text string) noticeUpdate {
	return noticeUpdate{SessionUpdate: "notice", Severity: severity, Title: s.a.cfg.Sanitizer.Sanitize(text)}
}

func (s *sess) applyPending() {
	s.mu.Lock()
	model, effort := s.setModel, s.setEffort
	s.setModel, s.setEffort = "", ""
	var problems []string
	if model != "" {
		if err := s.applyModel(s.ctx, model); err != nil {
			problems = append(problems, fmt.Sprintf("couldn't switch the model to %s: %v", model, err))
		}
	}
	if effort != "" {
		if err := s.applyEffort(effort); err != nil {
			problems = append(problems, fmt.Sprintf("couldn't change the effort to %s: %v", effort, err))
		}
	}
	s.mu.Unlock()
	for _, p := range problems {
		s.notice("error", p)
	}
}
