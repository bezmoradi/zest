package anthropic

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	modelPageSize     = 1000
	maxModelPages     = 100
	maxModelListBytes = 8 << 20
)

var errModelList = errors.New("the model list answer isn't valid")

type modelListStatusError int

func (e modelListStatusError) Error() string {
	return fmt.Sprintf("the model list request failed with status %d", int(e))
}

func (e modelListStatusError) Is(target error) bool {
	return target == domain.ErrKeyRejected && int(e) == http.StatusUnauthorized
}

type modelPage struct {
	Data    *[]modelInfo `json:"data"`
	HasMore bool         `json:"has_more"`
	LastID  string       `json:"last_id"`
}

type modelInfo struct {
	ID string `json:"id"`
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return false, fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	after := ""
	for range maxModelPages {
		page, err := a.modelPage(ctx, key, after)
		if err != nil {
			return false, err
		}
		for _, m := range *page.Data {
			if m.ID == id {
				return true, nil
			}
		}
		if !page.HasMore {
			return false, nil
		}
		if page.LastID == "" || page.LastID == after {
			return false, fmt.Errorf("%w: it says more models follow but gives no new last_id", errModelList)
		}
		after = page.LastID
	}
	return false, fmt.Errorf("the model list has more than %d pages", maxModelPages)
}

func (a *Adapter) ChecksKey(ctx context.Context) error {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	_, err = a.modelPage(ctx, key, "")
	return err
}

func (a *Adapter) modelPage(ctx context.Context, key apiKey, after string) (_ modelPage, err error) {
	endpoint := strings.TrimSuffix(a.endpoint, "/messages") + "/models"
	query := url.Values{"limit": {strconv.Itoa(modelPageSize)}}
	if after != "" {
		query.Set("after_id", after)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return modelPage{}, fmt.Errorf("creating the model list request: %w", err)
	}
	req.Header.Set("x-api-key", key.Reveal())
	req.Header.Set("anthropic-version", apiVersion)
	req.Header.Set("accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !wire.NamesProxy(err) {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("the model list request failed: %s", a.hideKeys(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the model list response: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		return modelPage{}, modelListStatusError(res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxModelListBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("reading the model list: %w", err)
	}
	if len(data) > maxModelListBytes {
		return modelPage{}, fmt.Errorf("%w: it is larger than %d bytes", errModelList, maxModelListBytes)
	}
	var page modelPage
	if err := json.Unmarshal(data, &page); err != nil || page.Data == nil {
		return modelPage{}, fmt.Errorf("%w: it isn't a JSON object with a data list", errModelList)
	}
	return page, nil
}
