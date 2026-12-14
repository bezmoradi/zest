package anthropic

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	MinCompactAtTokens = 50_000

	betaCompactAuto = "compact-2026-01-12"
	betaCompactNow  = "compact-2026-09-04"

	summaryTask     = "Summarize the transcript inside <summary></summary> tags, so the work can continue in the next context window from the summary alone."
	summaryKeeps    = "Summaries tend to lose the following, so keep each of them, with exact values: the results of commands and tests, with their numbers and error messages; each cause found and each decision made, with its reason; the approaches tried or rejected, and why; the absolute paths of the files created, changed or saved, such as reports and plans; how the user asked for the work to be done, in their own words; the ID and command of each background shell still running; and the last question you asked the user that is still open, word for word, with any numbered options and their numbers, since the user may answer with just a number."
	summaryLayout   = "Start the summary with this line: \"Written at a compaction: compare it with the files and git before acting on it, and trust them where they differ.\" Then use these headings, in this order, leaving out any that would be empty: ## Goal, ## How the user asked for the work to be done, ## Done, ## In progress, ## Background shells, ## Next steps, ## Decisions, ## Open questions, ## Gotchas, ## Workspace. Be honest: say what is broken, untested or uncertain. Your session notes, kept with the notes tool, are sent again after the summary, so leave out what they already hold."
	summaryFocus    = "The user asked for this summary with the request below. Where it differs from the list above, follow the request.\n<focus>\n%s\n</focus>"
	summaryTextOnly = "Do not call any tools while writing this summary; respond with text only."

	rejectedDetail = "the API endpoint rejected compaction (" + betaCompactAuto + "), so Zest sends the conversation without it"
)

type compactionBlock struct {
	signed  bool
	summary bool
}

func readCompaction(b domain.Block) (compactionBlock, bool) {
	if b.Kind != domain.BlockOpaque || b.Provider.Provider != providerName || len(b.Provider.Raw) == 0 {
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
	content, ok := obj.get("content")
	return compactionBlock{signed: signed, summary: ok && content.Kind() == '"'}, true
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
	if p.longOver > 0 && p.longOver < int64(a.compactAt) {
		return int(p.longOver)
	}
	return a.compactAt
}

func (a *Adapter) CompactionTrigger(model string) int64 {
	if a.autoOff || a.compactionOff.Load() {
		return 0
	}
	return int64(a.trigger(model))
}

func (a *Adapter) onDemandAt(req domain.Request, onDemand bool) int64 {
	if a.autoOff || a.compactionOff.Load() {
		return 0
	}
	var fits int64
	if window := a.ContextWindow(req.Model); window > 0 {
		fits = window - int64(req.MaxOutputTokens)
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

func betaHeader(features ...string) string {
	return strings.Join(append([]string{betaFeatures}, features...), ",")
}

func compactionRejected(pe *domain.ProviderError, errorCode string) bool {
	if pe == nil || pe.Status != 400 || strings.HasPrefix(errorCode, "compaction_") {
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
	parts := []string{summaryTask + " " + summaryKeeps, summaryLayout}
	if focus != "" {
		parts = append(parts, fmt.Sprintf(summaryFocus, focus))
	}
	return strings.Join(append(parts, summaryTextOnly), "\n\n")
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	resp, err := a.send(ctx, req, bodyOptions{cache: a.cache, effort: a.Effort(), summarize: true, focus: focus}, betaHeader(betaCompactNow), nil)
	if err != nil {
		return domain.Response{}, err
	}
	var summary []domain.Block
	for _, b := range resp.Message.Blocks {
		if c, ok := readCompaction(b); ok && c.summary {
			summary = append(summary, b)
		}
	}
	if resp.Stop.Raw == "compaction" && len(summary) == 1 && len(resp.Message.Blocks) == 1 {
		resp.Message = domain.Message{Role: domain.RoleAssistant, Blocks: summary}
		resp.Stop = domain.StopReason{Kind: domain.StopCompacted, Raw: resp.Stop.Raw}
		return resp, nil
	}
	detail := resp.Stop.Detail
	if detail == "" {
		detail = "the answer held no summary"
	}
	resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: detail}
	return resp, nil
}
