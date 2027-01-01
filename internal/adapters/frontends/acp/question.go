package acp

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
)

const choiceOptionPrefix = "choice-"

var _ agentports.Questioner = (*sess)(nil)

func (s *sess) AskQuestion(ctx context.Context, q agentdomain.UserQuestion) (string, error) {
	if q.FromModel() {
		return s.askInForm(ctx, q)
	}
	if len(q.Choices) == 0 {
		return "", fmt.Errorf("%w: an editor's permission dialog can't take a free-text answer", agentdomain.ErrNoUser)
	}
	reveal := s.a.cfg.Sanitizer.Reveal
	opts := make([]permissionOption, 0, len(q.Choices))
	for i, c := range q.Choices {
		opts = append(opts, permissionOption{OptionID: choiceOptionPrefix + strconv.Itoa(i+1), Name: reveal(c.Text), Kind: "allow_once"})
	}
	s.mu.Lock()
	tc, ok := s.tools[q.CallID]
	snapshot := toolCallUpdate{ToolCallID: q.CallID}
	if ok {
		snapshot = tc.snapshot
	}
	s.mu.Unlock()
	params := permissionParams{
		SessionID: s.id,
		Title:     "Question from " + reveal(q.From()) + ": " + reveal(q.Question),
		Subject:   permissionSubject{Type: "tool_call", ToolCall: snapshot},
		Options:   opts,
	}
	s.endMessage()
	s.setState(stateBlocked)
	raw, err := s.a.conn.call(ctx, methodPermission, params)
	if ctx.Err() != nil {
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, ctx.Err())
	}
	s.setState(stateRunning)
	if err != nil {
		return "", fmt.Errorf("%w: the editor gave no answer: %w", agentdomain.ErrQuestionCancelled, err)
	}
	var r permissionResult
	if err := json.Unmarshal(raw, &r); err != nil || r.Outcome == nil || r.Outcome.Outcome == nil || *r.Outcome.Outcome != "selected" || r.Outcome.OptionID == nil {
		return "", agentdomain.ErrQuestionCancelled
	}
	n, err := strconv.Atoi(strings.TrimPrefix(*r.Outcome.OptionID, choiceOptionPrefix))
	if !strings.HasPrefix(*r.Outcome.OptionID, choiceOptionPrefix) || err != nil || n < 1 || n > len(q.Choices) {
		return "", fmt.Errorf("%w: the editor chose an option the question didn't offer", agentdomain.ErrQuestionCancelled)
	}
	return q.Choices[n-1].Text, nil
}
