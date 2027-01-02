package anthropic

import "github.com/bezmoradi/zest/internal/core/conversation/domain"

var contextWindows = map[string]int64{
	"claude-opus-5-6":   1_000_000,
	"claude-opus-5-5":   1_000_000,
	"claude-fable-5-2":  1_000_000,
	"claude-sonnet-5-6": 1_000_000,
	"claude-sonnet-5-5": 1_000_000,
	"claude-haiku-5-5":  1_000_000,
}

func (a *Adapter) ContextWindow(model string) int64 {
	known, _ := forModel(contextWindows, model)
	return domain.WindowOf(known, a.listed.Of(a.endpoint, model).Window)
}
