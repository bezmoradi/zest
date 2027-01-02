package services

import (
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type askedMessage struct {
	text string
	sent string
}

func (rn *run) askedFor(text string, said conversation.Message) {
	if strings.TrimSpace(text) != "" {
		rn.asked = append(rn.asked, askedMessage{text: text, sent: said.Text()})
	}
}

func askedBefore(state session.Resumed, typedText func(string) string) []askedMessage {
	var asked []askedMessage
	for _, i := range state.Asked {
		said := state.History[i]
		text := session.StripBlocks(said.Text(), typedText)
		if said.Note != "" {
			text = strings.TrimPrefix(text, said.Note+"\n\n")
		}
		if typed := state.Typed[i]; len(typed) > len(text) && strings.HasSuffix(said.Text(), typed) {
			text = typed
		}
		if strings.TrimSpace(text) != "" {
			asked = append(asked, askedMessage{text: text, sent: said.Text()})
		}
	}
	return asked
}

func (rn *run) askedBlock(oldChat string) string {
	standing := map[string]int{}
	for _, m := range rn.messages {
		if m.Role == conversation.RoleUser {
			standing[m.Text()]++
		}
	}
	var task, corrections []string
	for i, a := range slices.Backward(rn.asked) {
		if standing[a.sent] > 0 {
			standing[a.sent]--
			continue
		}
		text := domain.HideKeysInProse(a.text, rn.cfg.HiddenKeys())
		if i == 0 {
			task = []string{text}
		} else {
			corrections = append(corrections, text)
		}
	}
	slices.Reverse(corrections)
	savedAsText := oldChat != "" && !rn.oldChatFailed
	return session.RequestBlock(domain.TaskSentAgain(task, corrections, savedAsText), rn.forBuilder())
}
