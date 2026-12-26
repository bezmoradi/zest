package acp

import (
	"context"
	"strconv"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const noReviewHere = "/review isn't available here"

type sentRow struct {
	status  string
	text    string
	waiting agentdomain.RetryWait
}

func (s *sess) runReview(ctx context.Context, focus string) agentdomain.RunEnd {
	if s.host.Reviewer == nil {
		s.notice("error", noReviewHere)
		return agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	}
	return s.runPanel(func() agentdomain.ReviewEnd {
		return s.host.Reviewer.Review(ctx, agentdomain.ReviewRequest{Focus: focus})
	})
}

func (s *sess) runPanel(work func() agentdomain.ReviewEnd) agentdomain.RunEnd {
	s.mu.Lock()
	s.reviews++
	n := s.reviews
	s.review, s.rows = nil, map[int]sentRow{}
	s.mu.Unlock()
	end := work()
	s.mu.Lock()
	p := s.review
	s.review, s.rows = nil, nil
	s.mu.Unlock()
	if end.Refused != "" {
		s.mu.Lock()
		s.reviews--
		s.mu.Unlock()
		s.notice("error", end.Refused)
		return agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	}
	if p == nil {
		return end.RunEnd
	}
	switch p.Outcome {
	case agentdomain.ReviewFinished:
		s.notice("info", p.Summary)
		s.send(messageUpdate{SessionUpdate: "agent_message", MessageID: panelMessageID(p.Agent != "", n), Content: []any{textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Sanitize(p.Report)}}})
	case agentdomain.ReviewAtLimit:
		end.Message = p.SavedSummary()
	case agentdomain.ReviewStopped:
		s.notice("warning", p.SavedSummary())
	}
	return end.RunEnd
}

func panelMessageID(agent bool, n int) string {
	if agent {
		return "agent-run-" + strconv.Itoa(n)
	}
	return "review-" + strconv.Itoa(n)
}

func panelName(agent bool) string {
	if agent {
		return commandAgent
	}
	return commandReview
}

func (s *sess) reviewProgress(p agentdomain.ReviewProgress) {
	s.endMessage()
	s.mu.Lock()
	if s.rows == nil {
		s.mu.Unlock()
		return
	}
	s.review = &p
	var updates []toolCallUpdate
	var waits []string
	now := time.Now()
	for _, r := range p.Rows {
		u := s.reviewRow(s.reviews, r)
		text := s.a.cfg.Sanitizer.Sanitize(r.Result())
		last, sent := s.rows[r.ID]
		if notice, waiting := r.Waiting.Notice(now); waiting && r.Waiting != last.waiting {
			waits = append(waits, u.Title+": "+notice)
		}
		s.rows[r.ID] = sentRow{status: u.Status, text: text, waiting: r.Waiting}
		if sent && last.status == u.Status && last.text == text {
			continue
		}
		if text != "" {
			u.Content = []any{toolContent{Type: "content", Content: textBlock{Type: "text", Text: text}}}
		}
		s.tools[u.ToolCallID] = &toolCall{snapshot: u, final: r.Finished()}
		updates = append(updates, u)
	}
	s.mu.Unlock()
	for _, u := range updates {
		s.send(u)
	}
	for _, wait := range waits {
		s.notice("info", wait)
	}
}

func (s *sess) reviewRow(n int, r agentdomain.ReviewRow) toolCallUpdate {
	agent := r.Kind == agentdomain.AgentRow
	status := statusInProgress
	switch r.State {
	case agentdomain.RowDone:
		status = statusCompleted
	case agentdomain.RowStopped:
		status = statusCancelled
	case agentdomain.RowFailed:
		status = statusFailed
	}
	return toolCallUpdate{
		SessionUpdate: "tool_call_update",
		ToolCallID:    panelMessageID(agent, n) + "-" + strconv.Itoa(r.ID),
		Name:          panelName(agent),
		Title:         s.a.cfg.Sanitizer.Sanitize(r.Name),
		Kind:          "other",
		Status:        status,
	}
}
