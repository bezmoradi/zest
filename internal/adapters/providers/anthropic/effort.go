package anthropic

import (
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	betaEffort = "mid-conversation-output-config-2026-07-01"

	effortMedium = "medium"
	effortHigh   = "high"
)

var defaultEfforts = map[string]string{
	"claude-fable-5-2":  effortHigh,
	"claude-opus-5-6":   effortMedium,
	"claude-opus-5-5":   effortMedium,
	"claude-sonnet-5-6": effortMedium,
	"claude-sonnet-5-5": effortHigh,
	"claude-haiku-5-5":  effortMedium,
}

type effortPlan struct {
	top   string
	after map[int]string
}

func planEffort(req domain.Request, messages []domain.Message, opts bodyOptions) effortPlan {
	switch {
	case req.Effort == (domain.Effort{}):
		return effortPlan{top: opts.effort}
	case !opts.effortInPlace:
		return effortPlan{top: domain.NamedEffort(domain.EffortNow(req.Messages, req.Effort.Start), "")}
	}
	named, _ := forModel(defaultEfforts, req.Model)
	return effortPlan{top: domain.NamedEffort(req.Effort.Top, ""), after: domain.EffortChanges(messages, named)}
}

func takesEffortInPlace(model string) bool {
	_, ok := forModel(defaultEfforts, model)
	return ok
}

func effortChange(level string) apiMessage {
	return apiMessage{Role: "system", OutputConfig: &outputConfig{Effort: level}}
}

func EffortsOf(listed *wire.ListedModels, model string) []string {
	if _, known := forModel(defaultEfforts, model); !known {
		if levels := listed.Efforts(model); levels != nil {
			return levels
		}
	}
	return Efforts
}
