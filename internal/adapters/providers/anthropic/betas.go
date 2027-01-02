package anthropic

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type betaFeature struct {
	name   string
	needed bool
	fixed  bool
}

func betaHeader(features []betaFeature) string {
	names := make([]string, 0, len(features))
	for _, f := range features {
		names = append(names, f.name)
	}
	return strings.Join(names, ",")
}

func (a *Adapter) features(req domain.Request, opts bodyOptions) []betaFeature {
	vs := readView(req.Messages)
	plan := planTools(req, opts)
	inPlace := opts.effortInPlace && len(planEffort(req, viewed(req, opts), opts).after) > 0
	fixedTools := slices.Contains(fixedToolModels, req.Model)
	compacts := !a.compactionOff.Load() && !opts.withoutCompaction
	all := []struct {
		betaFeature
		wanted bool
	}{
		{betaFeature{name: betaThinkingBinding, needed: !a.custom, fixed: !a.custom}, true},
		{betaFeature{name: betaEffort, needed: inPlace}, opts.effortInPlace},
		{betaFeature{name: betaCompactAuto, needed: opts.autoEdit || (vs.holds && !vs.onDemand && !opts.withoutCompaction && !opts.summarize)}, compacts},
		{betaFeature{name: betaCompactNow, needed: opts.summarize || vs.onDemand}, compacts},
		{betaFeature{name: betaToolChanges, needed: plan.switched()}, !fixedTools},
	}
	var out []betaFeature
	for _, f := range all {
		_, refused := a.refusedBetas.Load(f.name)
		if f.needed || (f.wanted && !refused && !opts.without[f.name]) {
			out = append(out, f.betaFeature)
		}
	}
	return out
}

func (a *Adapter) exchange(ctx context.Context, req domain.Request, opts bodyOptions, onText domain.OnText) (domain.Response, string, error) {
	req.MaxOutputTokens = a.OutputLimit(req.Model, req.MaxOutputTokens)
	_, effortRefused := a.refusedBetas.Load(betaEffort)
	_, opts.toolsNow = a.refusedBetas.Load(betaToolChanges)
	opts.effort = a.Effort()
	opts.effortInPlace = !effortRefused && !opts.without[betaEffort] && takesEffortInPlace(req.Model)
	for {
		features := a.features(req, opts)
		opts.bindsThinking = slices.ContainsFunc(features, func(f betaFeature) bool { return f.name == betaThinkingBinding })
		resp, code, err := a.sendCode(ctx, req, opts, betaHeader(features), onText)
		if err == nil {
			for name := range opts.without {
				a.refusedBetas.Store(name, true)
			}
			resp.EffortResent = !opts.effortInPlace && req.Effort != (domain.Effort{}) && domain.EffortJustChanged(req.Messages)
			return resp, code, nil
		}
		var pe *domain.ProviderError
		if !errors.As(err, &pe) {
			return resp, code, err
		}
		refused := refusedFeatures(pe, code, features)
		if len(refused) == 0 && a.refusesToolChanges(pe, planTools(req, opts)) {
			a.refusedBetas.Store(betaToolChanges, true)
			opts.toolsNow = true
			a.trace.Write(req.Trace, "decision", "decision", "send the tools as they are now in the tool list", "reason", "the API endpoint refused a change of tools", "status", pe.Status)
			a.logger.Warn(ctx, "the API endpoint refused a change of tools; sending them as they are now in the tool list", "status", pe.Status, "request_id", pe.RequestID)
			if req.DropThinking {
				continue
			}
			pe.Kind = domain.ErrorThinkingRefused
			return resp, code, err
		}
		if len(refused) == 0 && refusesBinding(pe, code, features) {
			refused = []string{betaThinkingBinding}
		}
		if len(refused) == 0 {
			return resp, code, err
		}
		for _, name := range refused {
			opts.without[name] = true
		}
		opts.effortInPlace = opts.effortInPlace && !opts.without[betaEffort]
		a.trace.Write(req.Trace, "decision", "decision", "send again without "+strings.Join(refused, ", "), "reason", "the API endpoint refused a beta feature", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint refused a beta feature; sending the request again without", "features", strings.Join(refused, ", "), "status", pe.Status, "request_id", pe.RequestID)
	}
}

func (a *Adapter) refusesToolChanges(pe *domain.ProviderError, plan toolPlan) bool {
	if len(plan.after) == 0 || plan.recorded || !refusedRequest(pe) {
		return false
	}
	if pe.Kind == domain.ErrorToolChangeRefused {
		return true
	}
	said := strings.ToLower(pe.Message)
	return pe.Kind == domain.ErrorInvalidRequest && slices.ContainsFunc([]string{toolAddition, toolRemoval, "tool_definition", "beta", "role"}, func(word string) bool { return strings.Contains(said, word) })
}

func refusedRequest(pe *domain.ProviderError) bool {
	return pe.Status == http.StatusBadRequest || pe.CustomEndpoint && pe.Status == http.StatusUnprocessableEntity
}

func refusesFeature(pe *domain.ProviderError, code string) bool {
	return refusedRequest(pe) && !strings.HasPrefix(code, "compaction_") && (pe.Kind == domain.ErrorInvalidRequest || pe.Kind == domain.ErrorToolChangeRefused)
}

func refusesBinding(pe *domain.ProviderError, code string, sent []betaFeature) bool {
	said := strings.ToLower(pe.Message)
	if !refusesFeature(pe, code) || !strings.Contains(said, "beta") {
		return false
	}
	droppable, blamesAnother := false, false
	for _, f := range sent {
		if f.name == betaThinkingBinding {
			droppable = !f.needed
		} else {
			blamesAnother = blamesAnother || strings.Contains(said, f.name)
		}
	}
	return droppable && !blamesAnother
}

func refusedFeatures(pe *domain.ProviderError, code string, sent []betaFeature) []string {
	if !refusesFeature(pe, code) {
		return nil
	}
	said := strings.ToLower(pe.Message)
	var named, early []string
	effortUsed := false
	for _, f := range sent {
		if f.fixed {
			continue
		}
		inPlace := f.name == betaEffort && f.needed
		effortUsed = effortUsed || inPlace
		if strings.Contains(said, f.name) || f.name == betaThinkingBinding && strings.Contains(said, blockBindingField) {
			if f.needed && !inPlace {
				return nil
			}
			named = append(named, f.name)
		}
		if !f.needed && f.name != betaThinkingBinding {
			early = append(early, f.name)
		}
	}
	switch {
	case len(named) > 0:
		return named
	case effortUsed && (strings.Contains(said, "output_config") || strings.Contains(said, "per-turn effort") || strings.Contains(said, "role")):
		return []string{betaEffort}
	case !strings.Contains(said, "beta"):
		return nil
	case len(early) > 0:
		return early
	case effortUsed:
		return []string{betaEffort}
	}
	return nil
}
