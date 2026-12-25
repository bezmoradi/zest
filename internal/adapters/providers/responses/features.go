package responses

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	featureBreakpoint   = "prompt_cache_breakpoint"
	featureAllowedTools = "allowed_tools"
	featureEffort       = "configuration_update"

	defaultEffort = "medium"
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

type refusal struct {
	model   string
	feature string
}

func (a *Adapter) usable(model string) map[string]bool {
	usable := map[string]bool{}
	if a.service.features == nil {
		return usable
	}
	for _, feature := range a.service.features(model) {
		_, refused := a.refused.Load(refusal{model: model, feature: feature})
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
	opts.noSearch = a.searchRefused.Load()
	var without []string
	var searchNotice string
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
				a.refused.Store(refusal{model: req.Model, feature: feature}, true)
			}
			if _, told := a.told.LoadOrStore(facts.tight, true); facts.tight != "" && !told {
				r.resp.Notice = facts.tight
			}
			if searchNotice != "" {
				a.searchRefused.Store(true)
				r.resp.Notice = searchNotice
			}
			r.resp.EffortResent = !opts.features[featureEffort] && req.Effort != (domain.Effort{}) && domain.EffortJustChanged(req.Messages)
			return r.resp, nil
		}
		pe, ok := errors.AsType[*domain.ProviderError](err)
		if !ok || pe.Status != http.StatusBadRequest || pe.Kind != domain.ErrorInvalidRequest {
			return domain.Response{}, err
		}
		feature := opts.refusedFeature(pe.Message, body)
		if feature != "" {
			opts.features[feature] = false
			without = append(without, feature)
		} else if searchNotice = a.service.refusedSearch(pe.Message, opts, body); searchNotice != "" {
			feature, opts.noSearch = webSearchName, true
		} else {
			return domain.Response{}, err
		}
		a.trace.Write(req.Trace, "decision", "decision", "send again without "+feature, "reason", "the API endpoint refused it", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint refused a request feature; sending the request again without", "feature", feature, "status", pe.Status, "request_id", pe.RequestID)
	}
}

func (s *Service) refusedSearch(message string, opts bodyOptions, body []byte) (notice string) {
	if s.searchRefusal == nil || opts.noSearch || !bytes.Contains(body, []byte(`{"type":"`+s.searchTool+`"}`)) {
		return ""
	}
	return s.searchRefusal(message)
}

func (o bodyOptions) refusedFeature(message string, body []byte) string {
	message = strings.ToLower(message)
	for _, feature := range features {
		if o.features[feature] && strings.Contains(message, feature) && bytes.Contains(body, []byte(`"`+feature+`"`)) {
			return feature
		}
	}
	return ""
}
