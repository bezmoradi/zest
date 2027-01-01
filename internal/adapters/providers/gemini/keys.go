package gemini

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	modelPageSize = 1000
	maxModelPages = 10
	writesText    = "generateContent"
)

var (
	otherWork   = regexp.MustCompile(`-(audio|banana|computer|decision|embedding|image|latest|live|omni|robotics|transcribe|tts)(-|$)`)
	datedSuffix = regexp.MustCompile(`-([0-9]{3}|(preview-)?([0-9]{2}-)?[0-9]{2}-[0-9]{4})$`)
)

type modelPage struct {
	Models *[]modelInfo `json:"models"`
	Next   string       `json:"nextPageToken"`
}

type modelInfo struct {
	Name          string   `json:"name"`
	Shown         string   `json:"displayName"`
	Window        int64    `json:"inputTokenLimit"`
	LongestAnswer int64    `json:"outputTokenLimit"`
	Methods       []string `json:"supportedGenerationMethods"`
	Thinks        bool     `json:"thinking"`
}

func (m modelInfo) id() string {
	return strings.TrimPrefix(m.Name, modelPrefix)
}

func (m modelInfo) worksWithZest() bool {
	return m.Thinks && slices.Contains(m.Methods, writesText) && Names(m.id()) && !otherWork.MatchString(m.id())
}

func (a *Adapter) ChecksKey(ctx context.Context) ([]domain.ModelChoice, error) {
	return a.OfferedModels(ctx)
}

func (a *Adapter) ListsModel(ctx context.Context, id string) (bool, error) {
	models, err := a.modelList(ctx)
	return slices.ContainsFunc(models, func(m modelInfo) bool { return m.Name == modelPrefix+id }), err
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
		_, priced := knownModel(m.id())
		offered = append(offered, domain.ModelChoice{ID: m.id(), Name: m.Shown, Plain: withoutDate(m.id()), Unpriced: !priced})
	}
	return offered, nil
}

func (a *Adapter) modelList(ctx context.Context) ([]modelInfo, error) {
	key, err := a.loadKey(ctx)
	if err != nil {
		return nil, err
	}
	var models []modelInfo
	next := ""
	for range maxModelPages {
		page, err := a.modelPage(ctx, key, next)
		if err != nil {
			return nil, err
		}
		models = append(models, *page.Models...)
		if page.Next == "" {
			a.keepListed(models)
			return models, nil
		}
		next = page.Next
	}
	return nil, fmt.Errorf("%w: it has more than %d pages", wire.ErrModelList, maxModelPages)
}

func (a *Adapter) keepListed(models []modelInfo) {
	facts := make(map[string]wire.ListedModel, len(models))
	for _, m := range models {
		facts[m.id()] = wire.ListedModel{Window: m.Window, LongestAnswer: m.LongestAnswer}
	}
	a.listed.Keep(a.at.models, facts)
}

func (a *Adapter) loadKey(ctx context.Context) (wire.Key, error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	return key, nil
}

func (a *Adapter) modelPage(ctx context.Context, key wire.Key, token string) (_ modelPage, err error) {
	query := url.Values{"pageSize": {strconv.Itoa(modelPageSize)}}
	if token != "" {
		query.Set("pageToken", token)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.at.models+"?"+query.Encode(), nil)
	if err != nil {
		return modelPage{}, fmt.Errorf("creating the model list request: %w", err)
	}
	req.Header.Set(keyHeader, key.Reveal())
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
			err = errors.Join(err, fmt.Errorf("closing the model list answer: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		return modelPage{}, a.refusedList(res, hidden)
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
	if err := json.Unmarshal(data, &page); err != nil || page.Models == nil {
		return modelPage{}, fmt.Errorf("%w: it isn't a JSON object with a models list", wire.ErrModelList)
	}
	return page, nil
}

func (a *Adapter) refusedList(res *http.Response, hidden wire.KeyHider) error {
	refused := a.statusError(res, "", hidden)
	reason := refused.resp.Stop.Detail
	if refused.err != nil {
		if refused.err.Kind == domain.ErrorAuthentication {
			return fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
		}
		reason = refused.err.Message
	}
	return errors.New(wire.RefusedRequest("model list", res.StatusCode, hidden.Message(reason)))
}
