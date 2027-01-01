package responses

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	modelsPath = "/models"
)

var (
	errNoDataList = errors.New("it isn't a JSON object with a data list")
)

type modelList struct {
	Data *[]modelInfo `json:"data"`
}

type modelInfo struct {
	ID string `json:"id"`
}

func (a *Adapter) ChecksKey(ctx context.Context) ([]domain.ModelChoice, error) {
	if a.service.keyPath == modelsPath {
		return a.OfferedModels(ctx)
	}
	answer, err := a.fetch(ctx, a.service.keyPath, "key check")
	if err != nil || a.service.keyRefusal == nil {
		return nil, err
	}
	if why := a.service.keyRefusal(http.StatusOK, answer.body); why != "" {
		return nil, fmt.Errorf("%w: %s", domain.ErrKeyRejected, why)
	}
	return nil, nil
}

func (a *Adapter) OfferedModels(ctx context.Context) ([]domain.ModelChoice, error) {
	return a.service.offered(ctx, a)
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	if a.service.shows != nil {
		m, found, err := a.service.shows(ctx, a, id)
		if found && !m.tools.Usable() {
			err = errCantUseTools
		}
		return found, err
	}
	if a.service.ListsModels() {
		if err := a.loadModels(ctx); err != nil {
			return false, err
		}
		_, ok := a.known(id)
		return ok, nil
	}
	ids, err := a.modelIDs(ctx)
	return slices.Contains(ids, id), err
}

func (a *Adapter) modelIDs(ctx context.Context) ([]string, error) {
	answer, err := a.modelList(ctx)
	if err != nil {
		return nil, err
	}
	var list modelList
	if err := json.Unmarshal(answer.body, &list); err != nil || list.Data == nil {
		return nil, answer.unreadable(errNoDataList)
	}
	ids := make([]string, 0, len(*list.Data))
	for _, m := range *list.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

type fetched struct {
	body   []byte
	hidden wire.KeyHider
}

func (f fetched) unreadable(err error) error {
	return fmt.Errorf("%w: %s", wire.ErrModelList, f.hidden.Message(err.Error()))
}

func (a *Adapter) modelList(ctx context.Context) (fetched, error) {
	return a.fetch(ctx, modelsPath, "model list")
}

type keyError struct {
	source string
	err    error
}

func (e *keyError) Error() string {
	return "loading the API key from " + e.source + ": " + e.err.Error()
}

func (e *keyError) Unwrap() error { return e.err }

func (a *Adapter) keyFailure(err error) error {
	return &keyError{source: a.keys.Source(), err: err}
}

type statusRefusal struct {
	attemptResult
	what string
}

func (e *statusRefusal) inPlanWords() bool { return len(e.err.Own) > 0 }

func (e *statusRefusal) Error() string {
	if e.inPlanWords() {
		return e.err.Error()
	}
	return wire.RefusedRequest(e.what, e.err.Status, e.err.Message)
}

func (e *statusRefusal) mayPass() bool {
	switch e.err.Status {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return true
	}
	return e.err.Status >= http.StatusInternalServerError
}

func (e *statusRefusal) Unwrap() error {
	if e.inPlanWords() {
		return e.err
	}
	return nil
}

func (a *Adapter) refusalOf(res *http.Response, what string, hidden wire.KeyHider) *statusRefusal {
	r := a.statusError(res, "", "", hidden)
	r.err.Message = hidden.Message(r.err.Message)
	return &statusRefusal{attemptResult: r, what: what}
}

type signInError string

func (e signInError) Error() string { return string(e) }

func (e signInError) OwnWords() []string { return []string{string(e)} }

func (signInError) Is(target error) bool { return target == domain.ErrKeyRejected }

func (a *Adapter) signInRefused(refusal *statusRefusal) error {
	if refusal.err.Kind != domain.ErrorAuthentication {
		return refusal
	}
	return signInError(a.service.signIn)
}

func (a *Adapter) fetch(ctx context.Context, path, what string) (_ fetched, err error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return fetched{}, a.keyFailure(err)
	}
	hidden := wire.NewKeyHider(a.hideKeys, key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+path, nil)
	if err != nil {
		return fetched{}, fmt.Errorf("creating the %s request: %w", what, err)
	}
	if key.Reveal() != "" {
		req.Header.Set("authorization", "Bearer "+key.Reveal())
	}
	res, err := a.client.Do(req)
	if err != nil {
		if ctx.Err() != nil && !wire.NamesProxy(err) {
			return fetched{}, context.Cause(ctx)
		}
		return fetched{}, fmt.Errorf("the %s request failed: %s", what, hidden.Message(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the %s answer: %w", what, cerr))
		}
	}()
	switch {
	case res.StatusCode == http.StatusUnauthorized && a.service.explain != nil:
		return fetched{}, a.signInRefused(a.refusalOf(res, what, hidden))
	case res.StatusCode == http.StatusUnauthorized:
		return fetched{}, fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
	case a.service.keyRefusal != nil && a.service.keyRefusal(res.StatusCode, nil) != "":
		return fetched{}, fmt.Errorf("%w: %s", domain.ErrKeyRejected, a.service.keyRefusal(res.StatusCode, nil))
	case res.StatusCode != http.StatusOK:
		return fetched{}, a.refusalOf(res, what, hidden)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, wire.MaxModelListBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return fetched{}, context.Cause(ctx)
		}
		return fetched{}, fmt.Errorf("reading the %s: %s", what, hidden.Message(err.Error()))
	}
	if len(data) > wire.MaxModelListBytes {
		return fetched{}, fmt.Errorf("%w: it is larger than %d bytes", wire.ErrModelList, wire.MaxModelListBytes)
	}
	return fetched{body: data, hidden: hidden}, nil
}
