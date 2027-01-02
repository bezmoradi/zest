package services

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (rn *run) startAt(m conversation.Message, leftOut int, stillSent bool, compaction int64) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	replaced, kept := rn.messages, []conversation.Message(nil)
	summarized := len(rn.messages) - leftOut
	if stillSent {
		replaced, kept = rn.messages[:summarized], rn.messages[summarized:]
	}
	rn.toldBefore = rn.toldBefore.After(rn.messages[:summarized])
	rn.effort, rn.effortModel = rn.effortLevels(), rn.cfg.Model
	rn.effort.Start = rn.effort.Top
	rn.cfg.WebDeclared = conversation.WebAtStart(rn.messages, rn.cfg.WebDeclared)
	rn.cfg.ToolsDeclared = conversation.ToolsAtStart(rn.messages, rn.cfg.ToolsDeclared)
	if rn.deps.OldChats != nil {
		rn.unsavedChats = append(rn.unsavedChats, unsavedChat{compaction: compaction, messages: replaced})
	}
	rn.messages = slices.Concat([]conversation.Message{m}, kept)
	rn.measuredLen = 1
	rn.measured, rn.cut = conversation.Measured{}, rn.cut.AfterSummary(len(kept) > 0)
	rn.compacted, rn.justCompacted = true, true
	rn.dropThinking = rn.dropThinking && len(kept) > 0
	rn.resendBlocks, rn.notesNudged = true, false
}

func (rn *run) say(m conversation.Message) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.messages = append(rn.messages, m)
}

func (rn *run) sayFrom(who conversation.Speaker, text string) {
	m := conversation.UserMessage(text, nil)
	m.From = who
	rn.say(m)
}

func (rn *run) unsay() {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.messages = rn.messages[:len(rn.messages)-1]
}

func (rn *run) blocksSent() {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.resendBlocks = false
}

func (rn *run) measure(u conversation.Usage, kept bool) {
	used, _ := u.ContextAfter(kept)
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.contextUsed = used
}

func (rn *run) warnOverhead() error {
	if rn.overheadChecked {
		return nil
	}
	rn.overheadChecked = true
	trigger := rn.deps.Provider.CompactionTrigger(rn.cfg.Model)
	overhead := rn.overheadTokens()
	if trigger == 0 || overhead*2 < trigger {
		return nil
	}
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.OverheadNotice(overhead, trigger)})
}

func (r *Runner) overheadTokens() int64 {
	texts := []string{r.cfg.System, r.instructionsText(), r.cfg.Skills}
	for _, t := range r.tools {
		texts = append(texts, t.Name, t.Description, string(t.InputSchema))
	}
	return domain.EstimateTextTokens(texts...)
}

func (r *Runner) CanSend(prompt domain.Prompt) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return domain.CheckPromptSize(prompt, r.overheadTokens(), domain.EstimateTextTokens(r.waitingCommands().Text), r.deps.Provider.ContextWindow(r.cfg.Model), r.cfg.Model)
}

func (rn *run) nextRequestSize() (int64, int64) {
	since := min(rn.measuredLen, len(rn.messages))
	return rn.contextUsed + domain.EstimateTokens(rn.messages[since:]), domain.ImageBytes(rn.messages)
}

func (r *Runner) ContextFill() domain.ContextFill {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fill()
}

func (r *Runner) fill() domain.ContextFill {
	return domain.ContextFill{Used: r.contextUsed, Window: r.deps.Provider.ContextWindow(r.cfg.Model), CompactAt: r.deps.Provider.CompactionTrigger(r.cfg.Model)}
}

func (r *Runner) Context() domain.ContextSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := domain.ContextSnapshot{
		ContextFill:      r.fill(),
		Model:            r.cfg.Model,
		System:           r.cfg.System,
		Tools:            slices.Clone(r.tools),
		Messages:         slices.Clone(r.messages),
		Compacted:        r.compacted,
		InstructionFiles: r.instructionFiles(),
	}
	if len(r.messages) == 0 || r.resendBlocks {
		snap.Instructions, snap.Skills = r.instructionsText(), r.cfg.Skills
	}
	return snap
}
