package services

import (
	"strings"
	"sync"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type corrections struct {
	mu     sync.Mutex
	sent   []domain.Correction
	closed bool
}

func (c *corrections) add(text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	c.sent = append(c.sent, domain.Correction{Text: text})
	return true
}

func (c *corrections) take() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var texts []string
	for i, sent := range c.sent {
		if sent.State == domain.CorrectionWaits {
			c.sent[i].State = domain.CorrectionRead
			texts = append(texts, sent.Text)
		}
	}
	return texts
}

func (c *corrections) waiting() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unread()
}

func (c *corrections) unread() int {
	n := 0
	for _, sent := range c.sent {
		if sent.State == domain.CorrectionWaits {
			n++
		}
	}
	return n
}

func (c *corrections) closeIfRead() bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = c.unread() == 0
	return c.closed
}

func (c *corrections) close() []domain.Correction {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for i, sent := range c.sent {
		if sent.State == domain.CorrectionWaits {
			c.sent[i].State = domain.CorrectionTooLate
		}
	}
	return c.sent
}

func correctionText(texts []string) string {
	return domain.CorrectionLead + strings.Join(texts, "\n\n")
}

func (rn *run) applyCorrections() (domain.RunEnd, bool, bool) {
	h := rn.currentHandoff()
	if h == nil {
		return domain.RunEnd{}, true, false
	}
	texts := h.corrections.take()
	if len(texts) == 0 {
		return domain.RunEnd{}, true, false
	}
	h.corrected()
	sent := correctionText(texts)
	if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: sent}); err != nil {
		return journalEnd(err), false, true
	}
	said := conversation.UserMessage(sent, nil)
	rn.say(said)
	rn.askedFor(sent, said)
	for _, text := range texts {
		if err := rn.emit(domain.Event{Kind: domain.EventCorrection, Text: text}); err != nil {
			return outputError(err), false, true
		}
	}
	return domain.RunEnd{}, true, true
}
