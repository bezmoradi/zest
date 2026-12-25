package gemini

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	modelPageSize     = 1000
	maxModelPages     = 100
	maxModelListBytes = 8 << 20
)

var errModelList = errors.New("the model list answer isn't valid")

type modelPage struct {
	Models *[]modelInfo `json:"models"`
	Next   string       `json:"nextPageToken"`
}

type modelInfo struct {
	Name string `json:"name"`
}

func (a *Adapter) ChecksKey(ctx context.Context) error {
	key, err := a.loadKey(ctx)
	if err != nil {
		return err
	}
	_, err = a.modelPage(ctx, key, "")
	return err
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	key, err := a.loadKey(ctx)
	if err != nil {
		return false, err
	}
	next := ""
	for range maxModelPages {
		page, err := a.modelPage(ctx, key, next)
		if err != nil {
			return false, err
		}
		for _, m := range *page.Models {
			if m.Name == modelPrefix+id {
				return true, nil
			}
		}
		if page.Next == "" {
			return false, nil
		}
		next = page.Next
	}
	return false, fmt.Errorf("%w: it has more than %d pages", errModelList, maxModelPages)
}

func (a *Adapter) loadKey(ctx context.Context) (apiKey, error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	return key, nil
}

func (a *Adapter) modelPage(ctx context.Context, key apiKey, token string) (_ modelPage, err error) {
	query := url.Values{"pageSize": {strconv.Itoa(modelPageSize)}}
	if token != "" {
		query.Set("pageToken", token)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.at.models+"?"+query.Encode(), nil)
	if err != nil {
		return modelPage{}, fmt.Errorf("creating the model list request: %w", err)
	}
	req.Header.Set(keyHeader, key.Reveal())
	res, err := a.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !wire.NamesProxy(err) {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("the model list request failed: %s", a.hideKeys(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the model list answer: %w", cerr))
		}
	}()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxModelListBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("reading the model list: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		said, _ := readError(data)
		if kind, _ := said.failure(res.StatusCode).kind(""); kind == domain.ErrorAuthentication {
			return modelPage{}, fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
		}
		return modelPage{}, fmt.Errorf("the model list request failed with status %d", res.StatusCode)
	}
	if len(data) > maxModelListBytes {
		return modelPage{}, fmt.Errorf("%w: it is larger than %d bytes", errModelList, maxModelListBytes)
	}
	var page modelPage
	if err := json.Unmarshal(data, &page); err != nil || page.Models == nil {
		return modelPage{}, fmt.Errorf("%w: it isn't a JSON object with a models list", errModelList)
	}
	return page, nil
}
