package wire

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	compactTask      = "Write a summary of the conversation so far, so the work can continue from the summary alone."
	compactClosing   = "Answer with the summary only, as text; call no tools."
	summaryLead      = "Summary of the conversation so far, written when it was compacted:\n\n"
	compactionMarker = "compaction"
)

type compaction struct {
	Type    string `json:"type"`
	Summary string `json:"summary"`
}

func CompactPrompt(focus string) string {
	return SummaryInstructions(compactTask, focus, compactClosing)
}

func Compacted(resp domain.Response, provider, model string) (domain.Response, error) {
	summary := strings.TrimSpace(resp.Message.Text())
	if resp.Stop.Kind != domain.StopFinished || SaysNothing(summary) {
		resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: "the model wrote no summary"}
		return resp, nil
	}
	raw, err := json.Marshal(compaction{Type: compactionMarker, Summary: summary})
	if err != nil {
		return domain.Response{}, fmt.Errorf("encoding the compaction summary: %w", err)
	}
	resp.Message = domain.Message{Role: domain.RoleAssistant, Blocks: []domain.Block{{Kind: domain.BlockOpaque, Provider: domain.ProviderData{Provider: provider, Model: model, Raw: raw}}}}
	resp.Stop = domain.StopReason{Kind: domain.StopCompacted, Raw: compactionMarker}
	resp.Usage.Compactions = 1
	resp.Summary = summary
	return resp, nil
}

func LastSummary(messages []domain.Message, provider string) (next int, text string) {
	for i, m := range slices.Backward(messages) {
		if summary, ok := summaryOf(m, provider); ok {
			return i + 1, summaryLead + summary
		}
	}
	return 0, ""
}

func summaryOf(m domain.Message, provider string) (string, bool) {
	for _, b := range m.Blocks {
		if b.Kind != domain.BlockOpaque || b.Provider.Provider != provider || !bytes.Contains(b.Provider.Raw, []byte(compactionMarker)) {
			continue
		}
		var c compaction
		if err := json.Unmarshal(b.Provider.Raw, &c); err == nil && c.Type == compactionMarker {
			return c.Summary, true
		}
	}
	return "", false
}
