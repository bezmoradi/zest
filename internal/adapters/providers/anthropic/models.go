package anthropic

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	modelPageSize = 1000
	maxModelPages = 10

	lifecycleActive = "active"
)

type refusedList struct {
	status int
	reason string
}

func (e refusedList) Error() string {
	return wire.RefusedRequest("model list", e.status, e.reason)
}

func (e refusedList) Is(target error) bool {
	return target == domain.ErrKeyRejected && e.status == http.StatusUnauthorized
}

type modelPage struct {
	Data    *[]modelInfo `json:"data"`
	HasMore bool         `json:"has_more"`
	LastID  string       `json:"last_id"`
}

type supported struct {
	Supported bool `json:"supported"`
}

type modelInfo struct {
	ID            string `json:"id"`
	Name          string `json:"display_name"`
	Lifecycle     string `json:"lifecycle"`
	Window        int64  `json:"max_input_tokens"`
	LongestAnswer int64  `json:"max_tokens"`
	Can           *struct {
		Effort   map[string]jsontext.Value `json:"effort"`
		Thinking struct {
			Types struct {
				Adaptive supported `json:"adaptive"`
			} `json:"types"`
		} `json:"thinking"`
	} `json:"capabilities"`
}

func (m modelInfo) efforts() []string {
	if m.Can == nil || m.Can.Effort == nil {
		return nil
	}
	levels := []string{}
	for _, level := range Efforts {
		var can supported
		if json.Unmarshal(m.Can.Effort[level], &can) == nil && can.Supported {
			levels = append(levels, level)
		}
	}
	return levels
}

func (m modelInfo) worksWithZest() bool {
	inUse := m.Lifecycle == "" || m.Lifecycle == lifecycleActive
	return inUse && ModelProblem(m.ID) == "" && (m.Can == nil || m.Can.Thinking.Types.Adaptive.Supported)
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	models, err := a.modelList(ctx)
	return slices.ContainsFunc(models, func(m modelInfo) bool { return m.ID == id }), err
}

func (a *Adapter) ChecksKey(ctx context.Context) ([]domain.ModelChoice, error) {
	return a.OfferedModels(ctx)
}

func (a *Adapter) OfferedModels(ctx context.Context) ([]domain.ModelChoice, error) {
	models, err := a.modelList(ctx)
	if err != nil {
		return nil, err
	}
	offered := make([]domain.ModelChoice, 0, len(models))
	for _, m := range models {
		if !m.worksWithZest() {
			continue
		}
		_, priced := modelPriceFor(m.ID)
		offered = append(offered, domain.ModelChoice{ID: m.ID, Name: m.Name, Plain: withoutDate(m.ID), Unpriced: !priced})
	}
	return offered, nil
}

func (a *Adapter) modelList(ctx context.Context) ([]modelInfo, error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	var models []modelInfo
	after := ""
	for range maxModelPages {
		page, err := a.modelPage(ctx, key, after)
		if err != nil {
			return nil, err
		}
		models = append(models, *page.Data...)
		if !page.HasMore {
			a.keepListed(models)
			return models, nil
		}
		if page.LastID == "" || page.LastID == after {
			return nil, fmt.Errorf("%w: it says more models follow but gives no new last_id", wire.ErrModelList)
		}
		after = page.LastID
	}
	return nil, fmt.Errorf("%w: it has more than %d pages", wire.ErrModelList, maxModelPages)
}

func (a *Adapter) keepListed(models []modelInfo) {
	facts := make(map[string]wire.ListedModel, len(models))
	for _, m := range models {
		facts[m.ID] = wire.ListedModel{Window: m.Window, LongestAnswer: m.LongestAnswer, Efforts: m.efforts()}
	}
	a.listed.Keep(a.endpoint, facts)
}

func (a *Adapter) modelPage(ctx context.Context, key wire.Key, after string) (_ modelPage, err error) {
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
	hidden := wire.NewKeyHider(a.hideKeys, key)
	res, err := a.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !wire.NamesProxy(err) {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("the model list request failed: %s", hidden.Message(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the model list response: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		return modelPage{}, refusedList{status: res.StatusCode, reason: hidden.Message(a.statusFailure(res, "", "", hidden).err.Message)}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, wire.MaxModelListBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return modelPage{}, ctxErr
		}
		return modelPage{}, fmt.Errorf("reading the model list: %s", hidden.Message(err.Error()))
	}
	if len(data) > wire.MaxModelListBytes {
		return modelPage{}, fmt.Errorf("%w: it is larger than %d bytes", wire.ErrModelList, wire.MaxModelListBytes)
	}
	var page modelPage
	if err := json.Unmarshal(data, &page); err != nil || page.Data == nil {
		return modelPage{}, fmt.Errorf("%w: it isn't a JSON object with a data list", wire.ErrModelList)
	}
	return page, nil
}
