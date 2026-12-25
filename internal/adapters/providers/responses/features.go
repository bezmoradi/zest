package responses

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	featureBreakpoint   = "prompt_cache_breakpoint"
	featureAllowedTools = "allowed_tools"
	featureEffort       = "configuration_update"

	defaultEffort = "medium"

	noSearchNotice = "your ChatGPT plan doesn't allow web search in Zest, so the model works without it"
)

var features = []string{featureBreakpoint, featureAllowedTools, featureEffort}

func (a *Adapter) ContextWindow(model string) int64 {
	return a.window(model)
}

func (*Adapter) AwaitsServerTool([]domain.Message) bool {
	return false
}

func (a *Adapter) OutputLimit(model string, asked int) int {
	facts, _ := a.known(model)
	return a.service.outputLimit(facts, asked)
}

func (s *Service) outputLimit(facts Model, asked int) int {
	if s.noOutputLimit {
		return 0
	}
	return facts.longestAnswer(asked)
}

func (a *Adapter) CompactionTrigger(model string) int64 {
	tuning := a.tuning.Load()
	if tuning.AutoCompactOff {
		return 0
	}
	at := int64(tuning.CompactAt)
	if window := a.window(model); window > 0 {
		return min(at, window-1)
	}
	return at
}

type bodyOptions struct {
	facts     Model
	effort    string
	extra     []inputMessage
	summarize bool
	features  map[string]bool
	noSearch  bool

	effortChanges map[int]string
}

func (a *Adapter) usable(model string) map[string]bool {
	usable := map[string]bool{}
	if a.service.features == nil {
		return usable
	}
	for _, feature := range a.service.features(model) {
		_, refused := a.refused.Load(feature)
		usable[feature] = !refused
	}
	return usable
}

func (a *Adapter) exchange(ctx context.Context, req domain.Request, opts bodyOptions, onText domain.OnText) (domain.Response, error) {
	facts, pe := a.modelFor(ctx, req, opts.summarize)
	if pe != nil {
		return domain.Response{}, pe
	}
	opts.facts, opts.effort, opts.features = facts, a.Effort(), a.usable(req.Model)
	_, opts.noSearch = a.refused.Load(webSearchName)
	var without []string
	for {
		body, err := a.service.buildBody(req, opts)
		if err != nil {
			return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
		}
		prompt, err := a.service.estimatePrompt(req, opts, body)
		if err != nil {
			return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "estimating the request: " + err.Error()}
		}
		r, err := a.send(ctx, req, body, prompt, onText)
		if err == nil {
			for _, feature := range without {
				a.refused.Store(feature, true)
			}
			if _, told := a.told.LoadOrStore(facts.tight, true); facts.tight != "" && !told {
				r.resp.Notice = facts.tight
			}
			if slices.Contains(without, webSearchName) {
				r.resp.Notice = noSearchNotice
			}
			r.resp.EffortResent = !opts.features[featureEffort] && req.Effort != (domain.Effort{}) && domain.EffortJustChanged(req.Messages)
			return r.resp, nil
		}
		feature, pe := refusedFeature(err, body)
		if feature == "" && a.refusesSearch(err, body) {
			feature = webSearchName
			errors.As(err, &pe)
			opts.noSearch = true
		}
		if feature == "" {
			return domain.Response{}, err
		}
		opts.features[feature] = false
		without = append(without, feature)
		a.trace(req.Trace, "decision", "decision", "send again without "+feature, "reason", "the API endpoint refused it", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint refused a request feature; sending the request again without", "feature", feature, "status", pe.Status, "request_id", pe.RequestID)
	}
}

func (a *Adapter) refusesSearch(err error, body []byte) bool {
	var pe *domain.ProviderError
	return a.service.namespace != "" && errors.As(err, &pe) && pe.Status == http.StatusBadRequest && pe.Kind == domain.ErrorInvalidRequest &&
		(strings.Contains(pe.Message, `"`+planTool) || strings.Contains(pe.Message, webSearchName)) && bytes.Contains(body, []byte(`{"type":"`+webSearchName+`"}`))
}

func refusedFeature(err error, body []byte) (string, *domain.ProviderError) {
	var pe *domain.ProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusBadRequest || pe.Kind != domain.ErrorInvalidRequest {
		return "", nil
	}
	for _, feature := range features {
		if strings.Contains(strings.ToLower(pe.Message), feature) && bytes.Contains(body, []byte(`"`+feature+`"`)) {
			return feature, pe
		}
	}
	return "", nil
}
