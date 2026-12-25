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

func (c *Catalogue) remember(from string, m Model) {
	for {
		read := c.read.Load()
		next := &catalogued{from: from, models: map[string]Model{}}
		if read != nil && read.from == from {
			maps.Copy(next.models, read.models)
		}
		next.models[m.ID] = m
		if c.read.CompareAndSwap(read, next) {
			return
		}
	}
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

func (a *Adapter) answerWithin(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("%s at %s didn't answer within %s", a.service.Label, a.server.Address, limit))
}

func (a *Adapter) keepModels(list []byte) error {
	models, err := a.service.readModels(list)
	if err != nil {
		return fmt.Errorf("%w: %w", wire.ErrModelList, err)
	}
	byID := make(map[string]Model, len(models))
	for _, m := range models {
		m.window, m.longest = max(m.window, 0), max(m.longest, 0)
		byID[m.ID] = m
	}
	a.catalogue.read.Store(&catalogued{from: a.base, models: byID})
	return nil
}

func (a *Adapter) listed(ctx context.Context, req domain.Request) (Model, *domain.ProviderError) {
	for failures := 1; ; failures++ {
		err := a.loadModels(ctx)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return Model{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while reading the model list"}
		}
		if errors.Is(err, domain.ErrKeyRejected) {
			return Model{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: cmp.Or(a.service.signIn, refusedKey)}
		}
		if refused, ok := errors.AsType[*domain.ProviderError](err); ok && !refused.Unavailable() {
			return Model{}, refused
		}
		if noKey, ok := errors.AsType[*keyError](err); ok {
			return Model{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: noKey.Error()}
		}
		if failures > a.tuning.Load().MaxRetries {
			return Model{}, &domain.ProviderError{Kind: domain.ErrorTransport, Message: fmt.Sprintf("%s's model list can't be read, and without it Zest knows neither the model's context window nor its price: %v", a.service.Label, err)}
		}
		wait := wire.RetryWait(failures, 0)
		a.logger.Warn(ctx, "reading the model list again", "error", err.Error(), "wait", wait.String())
		req.Waits(domain.ErrorTransport, wait)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	m, ok := a.known(req.Model)
	if !ok {
		return Model{}, &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: fmt.Sprintf("%s has no model %s", a.service.Label, req.Model)}
	}
	return m, nil
}

func (a *Adapter) prepared(ctx context.Context, req domain.Request) (Model, *domain.ProviderError) {
	m, pe := a.service.prepare(ctx, a, req.Model)
	if pe != nil {
		return Model{}, pe
	}
	a.catalogue.remember(a.base, m)
	overhead := len(req.System)
	for _, spec := range req.Tools {
		overhead += len(spec.Description) + len(spec.InputSchema)
	}
	if m.tight != "" && m.window < 2*wire.TokensIn(int64(overhead)) {
		return Model{}, &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: m.tight}
	}
	return m, nil
}

func newestBringsImage(messages []domain.Message) bool {
	if len(messages) == 0 {
		return false
	}
	return slices.ContainsFunc(messages[len(messages)-1].Blocks, func(b domain.Block) bool { return b.Kind == domain.BlockImage })
}

func (a *Adapter) modelFor(ctx context.Context, req domain.Request, summarize bool) (Model, *domain.ProviderError) {
	read := a.listed
	if a.service.prepare != nil {
		read = a.prepared
	}
	m, pe := read(ctx, req)
	switch {
	case pe != nil:
		return Model{}, pe
	case !m.tools && len(req.Tools) > 0:
		return Model{}, &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: fmt.Sprintf("%s: %v", req.Model, errCantUseTools)}
	case !m.vision && !summarize && newestBringsImage(req.Messages):
		return Model{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: req.Model + " doesn't take images: choose another model, or send the prompt without the image"}
	}
	return m, nil
}
