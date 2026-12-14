package acp

import (
	"context"
	"strconv"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const noReviewHere = "/review isn't available here"

type sentRow struct {
	status string
	text   string
}

func (s *sess) runReview(ctx context.Context, focus string) agentdomain.RunEnd {
	if s.host.Reviewer == nil {
		s.notice("error", noReviewHere)
		return agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	}
	s.mu.Lock()
	s.reviews++
	n := s.reviews
	s.review, s.rows = nil, map[int]sentRow{}
	s.mu.Unlock()
	end := s.host.Reviewer.Review(ctx, agentdomain.ReviewRequest{Focus: focus})
	s.mu.Lock()
	p := s.review
	s.review, s.rows = nil, nil
	s.mu.Unlock()
	if end.Refused != "" {
		s.notice("error", end.Refused)
		return agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	}
	if p == nil {
		return end.RunEnd
	}
	saved := p.Summary
	if p.Path != "" {
		saved += " to " + p.Path
	}
	switch p.Outcome {
	case agentdomain.ReviewFinished:
		s.notice("info", p.Summary)
		s.send(messageUpdate{SessionUpdate: "agent_message", MessageID: reviewMessageID(n), Content: []any{textBlock{Type: "text", Text: s.a.cfg.Sanitizer.Sanitize(p.Report)}}})
	case agentdomain.ReviewAtLimit:
		end.Message = saved
	case agentdomain.ReviewStopped:
		s.notice("warning", saved)
	}
	return end.RunEnd
}

func reviewMessageID(n int) string {
	return "review-" + strconv.Itoa(n)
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
	for _, r := range p.Rows {
		u := s.reviewRow(s.reviews, r)
		text := s.a.cfg.Sanitizer.Sanitize(r.Result())
		if last, ok := s.rows[r.ID]; ok && last == (sentRow{status: u.Status, text: text}) {
			continue
		}
		s.rows[r.ID] = sentRow{status: u.Status, text: text}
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
}

func (s *sess) reviewRow(n int, r agentdomain.ReviewRow) toolCallUpdate {
	title := r.Name
	if r.Kind == agentdomain.ReviewerRow {
		title += " reviewer"
	}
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
		ToolCallID:    "review-" + strconv.Itoa(n) + "-" + strconv.Itoa(r.ID),
		Name:          "review",
		Title:         s.a.cfg.Sanitizer.Sanitize(title),
		Kind:          "other",
		Status:        status,
	}
}
