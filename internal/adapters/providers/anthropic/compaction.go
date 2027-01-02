package anthropic

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	MinCompactAtTokens = 50_000

	betaCompactAuto = "compact-2026-01-12"
	betaCompactNow  = "compact-2026-09-04"

	summaryTask     = "Summarize the transcript inside <summary></summary> tags, so the work can continue in the next context window from the summary alone."
	summaryTextOnly = "Do not call any tools while writing this summary; respond with text only."

	rejectedDetail = "the API endpoint rejected compaction (" + betaCompactAuto + "), so Zest sends the conversation without it"
)

type compactionBlock struct {
	signed   bool
	summary  bool
	blank    bool
	text     string
	recorded bool
	changes  []recordedChange
}

func readCompaction(b domain.Block) (compactionBlock, bool) {
	if b.Kind != domain.BlockOpaque || b.Provider.Provider != Name || len(b.Provider.Raw) == 0 {
		return compactionBlock{}, false
	}
	obj, err := decodeObject(jsontext.Value(b.Provider.Raw))
	if err != nil {
		return compactionBlock{}, false
	}
	typ, err := obj.str("type")
	if err != nil || typ != "compaction" {
		return compactionBlock{}, false
	}
	_, signed := obj.get("signature")
	content, _ := obj.get("content")
	text, err := obj.str("content")
	written := err == nil && !wire.SaysNothing(text)
	changes, recorded := obj.get("tool_changes")
	return compactionBlock{signed: signed, summary: written, text: text, blank: !written && (content.Kind() == '"' || content.Kind() == 'n'), recorded: recorded, changes: readToolChanges(changes)}, true
}

func onDemandBlock(m domain.Message) bool {
	if m.Role != domain.RoleAssistant || len(m.Blocks) != 1 {
		return false
	}
	c, ok := readCompaction(m.Blocks[0])
	return ok && c.signed && c.summary
}

func holdsCompaction(m domain.Message) bool {
	for _, b := range m.Blocks {
		if c, ok := readCompaction(b); ok && c.summary {
			return true
		}
	}
	return false
}

func view(messages []domain.Message) []domain.Message {
	for i, m := range slices.Backward(messages) {
		if holdsCompaction(m) {
			return messages[i:]
		}
	}
	return messages
}

type viewStart struct {
	holds    bool
	onDemand bool
}

func readView(messages []domain.Message) viewStart {
	for _, m := range slices.Backward(messages) {
		if holdsCompaction(m) {
			return viewStart{holds: true, onDemand: onDemandBlock(m)}
		}
	}
	return viewStart{}
}

func (a *Adapter) trigger(model string) int {
	p, _ := modelPriceFor(model)
	if p.longOver > 0 && p.longOver < int64(a.tuning.Load().CompactAt) {
		return int(p.longOver)
	}
	if _, known := forModel(contextWindows, model); known {
		return a.tuning.Load().CompactAt
	}
	return max(int(domain.CompactWithin(a.tuning.Load().CompactAt, a.ContextWindow(model))), MinCompactAtTokens)
}

func (a *Adapter) OutputLimit(model string, asked int) int {
	return a.listed.Of(a.endpoint, model).AnswerLimit(asked)
}

func (a *Adapter) CompactionTrigger(model string) int64 {
	if a.tuning.Load().AutoCompactOff || a.compactionOff.Load() {
		return 0
	}
	return int64(a.trigger(model))
}

func (a *Adapter) onDemandAt(req domain.Request, onDemand bool) int64 {
	if a.tuning.Load().AutoCompactOff || a.compactionOff.Load() {
		return 0
	}
	var fits int64
	if window := a.ContextWindow(req.Model); window > 0 {
		fits = window - int64(a.OutputLimit(req.Model, req.MaxOutputTokens))
	}
	if !onDemand {
		return max(fits, 0)
	}
	at := int64(a.trigger(req.Model))
	if fits > 0 {
		at = min(at, fits)
	}
	return at
}

func failedCompaction(m domain.Message) bool {
	for _, b := range m.Blocks {
		if c, ok := readCompaction(b); ok && !c.summary {
			return true
		}
	}
	return false
}

func blankCompaction(b domain.Block) bool {
	c, ok := readCompaction(b)
	return ok && c.blank
}

func compactionRejected(pe *domain.ProviderError, errorCode string) bool {
	if pe == nil || !refusedRequest(pe) || pe.Kind != domain.ErrorInvalidRequest || strings.HasPrefix(errorCode, "compaction_") {
		return false
	}
	msg := strings.ToLower(pe.Message)
	for _, word := range []string{"context_management", "compact", "beta"} {
		if strings.Contains(msg, word) {
			return true
		}
	}
	return false
}

func summaryInstructions(focus string) string {
	return wire.SummaryInstructions(summaryTask, focus, summaryTextOnly)
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	resp, _, err := a.exchange(ctx, req, bodyOptions{system: a.cacheFor(req), messages: cacheFiveMinutes, summarize: true, focus: focus, without: map[string]bool{}}, nil)
	if err != nil {
		return domain.Response{}, err
	}
	var summary []domain.Block
	var text string
	for _, b := range resp.Message.Blocks {
		if c, ok := readCompaction(b); ok && c.summary {
			summary, text = append(summary, b), c.text
		}
	}
	if resp.Stop.Raw == "compaction" && len(summary) == 1 && len(resp.Message.Blocks) == 1 {
		resp.Message = domain.Message{Role: domain.RoleAssistant, Blocks: summary}
		resp.Stop = domain.StopReason{Kind: domain.StopCompacted, Raw: resp.Stop.Raw}
		resp.Summary = text
		return resp, nil
	}
	detail := resp.Stop.Detail
	if detail == "" {
		detail = "the answer held no summary"
	}
	resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: detail}
	return resp, nil
}
