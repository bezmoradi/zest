package responses

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const catalogueTimeout = 30 * time.Second

var errCantUseTools = errors.New("it can't use tools, which Zest needs")

type Catalogue struct {
	turn chan struct{}
	read atomic.Pointer[catalogued]
}

type catalogued struct {
	from   string
	models map[string]Model
}

func NewCatalogue() *Catalogue {
	return &Catalogue{turn: make(chan struct{}, 1)}
}

func (c *Catalogue) of(from string) (map[string]Model, bool) {
	read := c.read.Load()
	if read == nil || read.from != from {
		return nil, false
	}
	return read.models, true
}

func (c *Catalogue) Has(model string) bool {
	read := c.read.Load()
	if read == nil {
		return false
	}
	_, ok := read.models[model]
	return ok
}

func (c *Catalogue) Efforts(model string, usual []string) []string {
	if read := c.read.Load(); read != nil {
		if m, ok := read.models[model]; ok {
			return m.efforts
		}
	}
	return usual
}

func (a *Adapter) known(model string) (Model, bool) {
	if a.service.facts != nil {
		return a.service.facts(model), true
	}
	if a.service.ownServer {
		return a.serverFacts(model)
	}
	models, ok := a.catalogue.of(a.base)
	if !ok {
		return Model{}, false
	}
	m, ok := models[model]
	return m, ok
}

func (a *Adapter) window(model string) int64 {
	m, _ := a.known(model)
	return m.window
}

func (a *Adapter) factsOf(answered, asked string) Model {
	if m, ok := a.known(answered); ok {
		return m
	}
	m, _ := a.known(asked)
	return m
}

func (a *Adapter) loadModels(ctx context.Context) error {
	if a.service.facts != nil {
		return nil
	}
	select {
	case a.catalogue.turn <- struct{}{}:
		defer func() { <-a.catalogue.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if _, ok := a.catalogue.of(a.base); ok {
		return nil
	}
	ctx, cancel := a.answerWithin(ctx, catalogueTimeout)
	defer cancel()
	list, err := a.modelList(ctx)
	if err != nil {
		return err
	}
	return a.keepModels(list)
}

func catalogueOffered(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error) {
	if err := a.loadModels(ctx); err != nil {
		return nil, err
	}
	models, _ := a.catalogue.of(a.base)
	offered := make([]domain.ModelChoice, 0, len(models))
	for _, id := range slices.Sorted(maps.Keys(models)) {
		m := models[id]
		offered = append(offered, domain.ModelChoice{ID: id, Name: m.name, Unpriced: !a.service.ownServer && (m.pricing.assumed || !m.pricing.known), Free: m.pricing.free(), Tools: m.tools})
	}
	return offered, nil
}

func (a *Adapter) answerWithin(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("%s at %s didn't answer within %s", a.service.Label, a.server.Address, limit))
}

func (a *Adapter) keepModels(list fetched) error {
	models, err := a.service.readModels(list.body)
	if err != nil {
		return list.unreadable(err)
	}
	byID := make(map[string]Model, len(models))
	for _, m := range models {
		m.window, m.longest = domain.WindowOf(0, m.window), max(m.longest, 0)
		byID[m.ID] = m
	}
	a.service.assumePrices(byID)
	a.catalogue.read.Store(&catalogued{from: a.base, models: byID})
	return nil
}

func (s *Service) assumePrices(models map[string]Model) {
	offered := map[string]price{}
	for _, c := range s.Models {
		if m := models[c.ID]; m.pricing.known {
			offered[c.ID] = m.pricing.price
		}
	}
	middle, any := domain.MiddlePriced(offered, price.total)
	for id, m := range models {
		if any && !m.pricing.known && !m.pricing.unsaid {
			m.pricing.known, m.pricing.assumed, m.pricing.price = true, true, middle
			models[id] = m
		}
	}
}

func (a *Adapter) listFailure(err error) attemptResult {
	unread := func(why string) string {
		return fmt.Sprintf("%s's model list can't be read, and without it Zest knows neither the model's context window nor its price: %s", a.service.Label, why)
	}
	if errors.Is(err, domain.ErrKeyRejected) {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: cmp.Or(a.service.signIn, wire.RefusedKey), Own: []string{a.service.signIn}, SignIn: a.service.signIn != ""}}
	}
	if noKey, ok := errors.AsType[*keyError](err); ok {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: noKey.Error(), Own: domain.OwnWords(noKey), KeyUnread: true}}
	}
	if refused, ok := errors.AsType[*statusRefusal](err); ok {
		said := *refused.err
		said.CustomEndpoint = false
		if !refused.inPlanWords() {
			said.Message = unread(said.Message)
		}
		return attemptResult{err: &said, retry: refused.retry && (!a.service.ownServer || refused.mayPass()), wait: refused.wait}
	}
	kind := domain.ErrorTransport
	if errors.Is(err, wire.ErrModelList) {
		kind = domain.ErrorMalformedStream
	}
	return attemptResult{err: &domain.ProviderError{Kind: kind, Message: unread(err.Error())}, retry: !a.service.ownServer}
}

func (a *Adapter) listed(ctx context.Context, req domain.Request) (Model, *domain.ProviderError) {
	if failed := a.readPatiently(ctx, req, a.tuning.Load().MaxRetries, a.loadModels); failed != nil {
		return Model{}, failed
	}
	m, ok := a.known(req.Model)
	if !ok {
		return Model{}, &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: fmt.Sprintf("%s has no model %s", a.service.Label, req.Model)}
	}
	return m, nil
}

func (a *Adapter) readPatiently(ctx context.Context, req domain.Request, retries int, read func(context.Context) error) *domain.ProviderError {
	reqCtx, cancel := wire.LimitRequest(ctx)
	defer cancel()
	for failures := 1; ; failures++ {
		err := read(reqCtx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while reading the model list"}
		}
		r := a.listFailure(err)
		if note, tooLong := a.tuning.Load().AsksTooLong(r.wait); r.retry && tooLong {
			r.retry = false
			r.err.Message += note
		}
		if !r.retry || failures > retries {
			return r.err
		}
		wait := wire.RetryWait(failures, r.wait)
		a.logger.Warn(ctx, "reading the model list again", "kind", r.err.Kind.String(), "status", r.err.Status, "error", err.Error(), "wait", wait.String())
		req.Waits(r.err.Kind, wait)
		if stopped := wire.WaitToRetry(ctx, reqCtx, wait); stopped != nil {
			return stopped
		}
	}
}

func newestBringsImage(messages []domain.Message) bool {
	if len(messages) == 0 {
		return false
	}
	return slices.ContainsFunc(messages[len(messages)-1].Blocks, func(b domain.Block) bool { return b.Kind == domain.BlockImage })
}

func (a *Adapter) modelFor(ctx context.Context, req domain.Request, summarize bool) (Model, *domain.ProviderError) {
	read := a.listed
	if a.service.ownServer {
		read = a.serverReady
	}
	m, pe := read(ctx, req)
	switch {
	case pe != nil:
		return Model{}, pe
	case !m.vision && !summarize && newestBringsImage(req.Messages):
		return Model{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: req.Model + " doesn't take images: choose another model, or send the prompt without the image"}
	}
	return m, nil
}
