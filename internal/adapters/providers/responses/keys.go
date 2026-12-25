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
	maxModelListBytes = 8 << 20
	modelsPath        = "/models"
)

var (
	errModelList  = errors.New("the model list answer isn't valid")
	errNoDataList = errors.New("it isn't a JSON object with a data list")
)

type modelList struct {
	Data *[]modelInfo `json:"data"`
}

type modelInfo struct {
	ID string `json:"id"`
}

func (a *Adapter) ChecksKey(ctx context.Context) error {
	if a.service.keyPath == modelsPath {
		_, err := a.modelIDs(ctx)
		return err
	}
	answer, err := a.fetch(ctx, a.service.keyPath, "key check")
	if err != nil || a.service.keyRefusal == nil {
		return err
	}
	if why := a.service.keyRefusal(http.StatusOK, answer); why != "" {
		return fmt.Errorf("%w: %s", domain.ErrKeyRejected, why)
	}
	return nil
}

func (a *Adapter) Installed(ctx context.Context) ([]ModelChoice, error) {
	if a.service.installed == nil {
		return nil, nil
	}
	return a.service.installed(ctx, a)
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	if a.service.shows != nil {
		m, found, err := a.service.shows(ctx, a, id)
		if found && !m.tools {
			err = errCantUseTools
		}
		return found, err
	}
	if a.service.ListsModels() {
		if err := a.loadModels(ctx); err != nil {
			return false, err
		}
		m, ok := a.known(id)
		if ok && !m.tools {
			return true, errCantUseTools
		}
		return ok, nil
	}
	ids, err := a.modelIDs(ctx)
	return slices.Contains(ids, id), err
}

func (a *Adapter) modelIDs(ctx context.Context) ([]string, error) {
	data, err := a.modelList(ctx)
	if err != nil {
		return nil, err
	}
	var list modelList
	if err := json.Unmarshal(data, &list); err != nil || list.Data == nil {
		return nil, fmt.Errorf("%w: %w", errModelList, errNoDataList)
	}
	ids := make([]string, 0, len(*list.Data))
	for _, m := range *list.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func (a *Adapter) modelList(ctx context.Context) ([]byte, error) {
	return a.fetch(ctx, modelsPath, "model list")
}

func (a *Adapter) explained(res *http.Response, what string) error {
	failed := fmt.Errorf("the %s request failed with status %d", what, res.StatusCode)
	raw, err := wire.ReadBody(res.Body, maxErrorBytes)
	if err != nil {
		return errors.Join(failed, err)
	}
	refusal, read := readFailure(raw)
	if !read {
		return failed
	}
	if kind, message, known := a.service.explain(refusal); known {
		return &domain.ProviderError{Kind: kind, Status: res.StatusCode, Message: message}
	}
	return failed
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

type signInError string

func (e signInError) Error() string { return string(e) }

func (signInError) Is(target error) bool { return target == domain.ErrKeyRejected }

func (a *Adapter) signInRefused(res *http.Response, what string) error {
	if pe, ok := errors.AsType[*domain.ProviderError](a.explained(res, what)); ok && pe.Kind != domain.ErrorAuthentication {
		return pe
	}
	return signInError(a.service.signIn)
}

func (a *Adapter) fetch(ctx context.Context, path, what string) (_ []byte, err error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, a.keyFailure(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+path, nil)
	if err != nil {
		return nil, fmt.Errorf("creating the %s request: %w", what, err)
	}
	if a.service.NeedsKey() {
		req.Header.Set("authorization", "Bearer "+key.Reveal())
	}
	res, err := a.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !wire.NamesProxy(err) {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("the %s request failed: %s", what, a.hideKeys(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the %s answer: %w", what, cerr))
		}
	}()
	switch {
	case res.StatusCode == http.StatusUnauthorized && a.service.explain != nil:
		return nil, a.signInRefused(res, what)
	case res.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
	case a.service.keyRefusal != nil && a.service.keyRefusal(res.StatusCode, nil) != "":
		return nil, fmt.Errorf("%w: %s", domain.ErrKeyRejected, a.service.keyRefusal(res.StatusCode, nil))
	case res.StatusCode != http.StatusOK && a.service.explain != nil:
		return nil, a.explained(res, what)
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the %s request failed with status %d", what, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxModelListBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("reading the %s: %w", what, err)
	}
	if len(data) > maxModelListBytes {
		return nil, fmt.Errorf("%w: it is larger than %d bytes", errModelList, maxModelListBytes)
	}
	return data, nil
}
