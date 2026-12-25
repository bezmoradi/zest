package responses

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const maxModelListBytes = 8 << 20

var errModelList = errors.New("the model list answer isn't valid")

type modelList struct {
	Data *[]modelInfo `json:"data"`
}

type modelInfo struct {
	ID string `json:"id"`
}

func (a *Adapter) ChecksKey(ctx context.Context) error {
	_, err := a.modelList(ctx)
	return err
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	models, err := a.modelList(ctx)
	if err != nil {
		return false, err
	}
	for _, m := range models {
		if m.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func (a *Adapter) modelList(ctx context.Context) (_ []modelInfo, err error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.models, nil)
	if err != nil {
		return nil, fmt.Errorf("creating the model list request: %w", err)
	}
	req.Header.Set("authorization", "Bearer "+key.Reveal())
	res, err := a.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !wire.NamesProxy(err) {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("the model list request failed: %s", a.hideKeys(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the model list answer: %w", cerr))
		}
	}()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the model list request failed with status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxModelListBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("reading the model list: %w", err)
	}
	if len(data) > maxModelListBytes {
		return nil, fmt.Errorf("%w: it is larger than %d bytes", errModelList, maxModelListBytes)
	}
	var list modelList
	if err := json.Unmarshal(data, &list); err != nil || list.Data == nil {
		return nil, fmt.Errorf("%w: it isn't a JSON object with a data list", errModelList)
	}
	return *list.Data, nil
}
