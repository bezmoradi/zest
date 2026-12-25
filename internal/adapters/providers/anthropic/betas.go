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
}

func betaHeader(features []betaFeature) string {
	names := []string{betaThinkingBinding}
	for _, f := range features {
		names = append(names, f.name)
	}
	return strings.Join(names, ",")
}

func (a *Adapter) features(req domain.Request, opts bodyOptions) []betaFeature {
	vs := readView(req.Messages)
	plan := planWeb(req)
	inPlace := opts.effortInPlace && len(planEffort(req, viewed(req, opts), opts).after) > 0
	fixedTools := slices.Contains(fixedToolModels, req.Model)
	compacts := !a.compactionOff.Load() && !opts.withoutCompaction
	all := []struct {
		betaFeature
		wanted bool
	}{
		{betaFeature{betaEffort, inPlace}, opts.effortInPlace},
		{betaFeature{betaCompactAuto, opts.autoEdit || (vs.holds && !vs.onDemand && !opts.withoutCompaction && !opts.summarize)}, compacts},
		{betaFeature{betaCompactNow, opts.summarize || vs.onDemand}, compacts},
		{betaFeature{betaToolChanges, plan.recorded || len(plan.after) > 0}, plan.declared && !fixedTools},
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
	_, effortRefused := a.refusedBetas.Load(betaEffort)
	opts.effort = a.Effort()
	opts.effortInPlace = !effortRefused && !opts.without[betaEffort] && takesEffortInPlace(req.Model)
	for {
		features := a.features(req, opts)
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

func refusedFeatures(pe *domain.ProviderError, code string, sent []betaFeature) []string {
	if pe.Status != http.StatusBadRequest || strings.HasPrefix(code, "compaction_") || (pe.Kind != domain.ErrorInvalidRequest && pe.Kind != domain.ErrorToolChangeRefused) {
		return nil
	}
	said := strings.ToLower(pe.Message)
	var named, early []string
	effortUsed := false
	for _, f := range sent {
		inPlace := f.name == betaEffort && f.needed
		effortUsed = effortUsed || inPlace
		if strings.Contains(said, f.name) {
			if f.needed && !inPlace {
				return nil
			}
			named = append(named, f.name)
		}
		if !f.needed {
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
