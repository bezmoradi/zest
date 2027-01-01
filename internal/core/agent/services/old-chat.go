package services

import (
	"cmp"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type unsavedChat struct {
	compaction int64
	messages   []conversation.Message
}

func chatsToSave(cfg Config) []unsavedChat {
	chats := make([]unsavedChat, 0, len(cfg.Compactions))
	for _, c := range cfg.Compactions {
		chats = append(chats, unsavedChat{compaction: c.Seq, messages: cfg.History[c.From:c.To]})
	}
	return chats
}

func (rn *run) oldChatBlock(resent bool) string {
	named := resent && rn.oldChatSaved
	var failed error
	for _, chat := range rn.unsavedChats {
		wrote := false
		err := rn.deps.OldChats.SaveChat(rn.cfg.SessionID, chat.compaction, func() string {
			wrote = true
			return domain.OldChat{Messages: chat.messages, OfBuilder: rn.forBuilder(), Strip: rn.withoutBlocks, Sanitize: rn.deps.Sanitizer.Sanitize, Keys: rn.cfg.HiddenKeys()}.Text()
		})
		if err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		rn.oldChatSaved = true
		named = named || wrote || resent
	}
	rn.unsavedChats = nil
	if failed != nil && !rn.oldChatFailed {
		rn.oldChatFailed = true
		rn.blockWarnings = append(rn.blockWarnings, domain.OldChatWarning(rn.ofBuilder(), failed))
	}
	if !named {
		return ""
	}
	return session.OldChatBlock(rn.cfg.OldChat, rn.forBuilder())
}

func (rn *run) withoutBlocks(text string) string {
	return session.StripBlocks(text, rn.deps.TypedText)
}
