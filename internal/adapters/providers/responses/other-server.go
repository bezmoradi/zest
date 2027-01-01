package responses

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	serverListTimeout = 10 * time.Second
	claudeInName      = "claude"
	toolsFeature      = "tools"
	toolUseTag        = "tool-use"
	visionTag         = "vision"
	imageInput        = "image"

	featureCacheKey  = "prompt_cache_key"
	featureCacheMark = "cache_control"
	featureInclude   = "include"
	featureReasoning = "reasoning"
)

func OtherServer(name string) *Service {
	return &Service{
		Name:    name,
		Label:   name,
		Efforts: allEfforts,
		Images:  serverImages,

		ownServer:          true,
		silence:            wire.DefaultSilenceTimeout,
		keyPath:            modelsPath,
		systemInstructions: true,
		noToolChoice:       true,
		countsCuts:         true,
		checkAddress:       checkServerAddress,
		readModels:         serverModels,
		offered:            serverOffered,
		shows:              serverShows,
		cacheFields:        serverCache,
		reported:           serverCost,
		failureKind:        serverFailure,
	}
}

func checkServerAddress(base string) error {
	_, err := domain.ServerEndpoint(base)
	return err
}

func serverCache(model, conversation string) cacheFields {
	fields := cacheFields{PromptCacheKey: conversation}
	if strings.Contains(strings.ToLower(model), claudeInName) {
		fields.CacheControl = &cacheControl{Type: "ephemeral"}
	}
	return fields
}

func serverCost(u *apiUsage) (float64, bool) {
	if !u.Cost.told {
		return 0, false
	}
	usd := u.Cost.usd
	if u.IsBYOK.value {
		usd += u.CostDetails.value.UpstreamInferenceCost.usd
	}
	return usd, true
}

type serverEntry struct {
	ID          listed[string]        `json:"id"`
	Name        listed[string]        `json:"name"`
	Context     count                 `json:"context_length"`
	Window      count                 `json:"context_window"`
	Longest     count                 `json:"max_model_len"`
	Answer      count                 `json:"max_tokens"`
	Pricing     listed[serverPricing] `json:"pricing"`
	Parameters  listed[[]string]      `json:"supported_parameters"`
	Tags        listed[[]string]      `json:"tags"`
	TopProvider listed[struct {
		Answer count `json:"max_completion_tokens"`
	}] `json:"top_provider"`
	Meta listed[struct {
		Context count `json:"n_ctx"`
	}] `json:"meta"`
	Reasoning listed[struct {
		Efforts listed[[]string] `json:"supported_efforts"`
	}] `json:"reasoning"`
	Architecture listed[struct {
		Input listed[[]string] `json:"input_modalities"`
	}] `json:"architecture"`
}

type serverPricing struct {
	Prompt      listedUSD                  `json:"prompt"`
	Completion  listedUSD                  `json:"completion"`
	Input       listedUSD                  `json:"input"`
	Output      listedUSD                  `json:"output"`
	CacheRead   listedUSD                  `json:"input_cache_read"`
	CacheWrite  listedUSD                  `json:"input_cache_write"`
	Overrides   listed[[]listed[dearStep]] `json:"overrides"`
	InputTiers  listed[[]listed[dearStep]] `json:"input_tiers"`
	OutputTiers listed[[]listed[dearStep]] `json:"output_tiers"`
}

type dearStep struct {
	Above count `json:"min_prompt_tokens"`
	From  count `json:"min"`
}

func (p serverPricing) dearerFrom(window int64) int64 {
	for _, step := range slices.Concat(p.Overrides.value, p.InputTiers.value, p.OutputTiers.value) {
		for _, last := range []count{step.value.Above, step.value.From - 1} {
			if last > 0 && (window <= 0 || int64(last) < window) {
				window = int64(last)
			}
		}
	}
	return window
}

func (p serverPricing) price() pricing {
	input, output := p.Prompt, p.Completion
	if input == "" && output == "" {
		input, output = p.Input, p.Output
	}
	listed, known := listedPrice(input, output, p.CacheRead, p.CacheWrite)
	return pricing{known: known, price: listed}
}

func (e serverEntry) toolUse() domain.ToolUse {
	parameters, tags := e.Parameters.value, e.Tags.value
	tagsSpeak := slices.ContainsFunc(tags, func(tag string) bool { return tag == toolsFeature || tag == toolUseTag || tag == visionTag })
	switch {
	case slices.Contains(parameters, toolsFeature), slices.Contains(tags, toolsFeature), slices.Contains(tags, toolUseTag):
		return domain.ToolsListed
	case len(parameters) > 0, tagsSpeak:
		return domain.ToolsMissing
	}
	return domain.ToolsNotSaid
}

func (e serverEntry) seesImages(tools domain.ToolUse) bool {
	inputs, tags := e.Architecture.value.Input.value, e.Tags.value
	switch {
	case len(inputs) > 0:
		return slices.Contains(inputs, imageInput)
	case len(tags) > 0 && tools != domain.ToolsNotSaid:
		return slices.Contains(tags, visionTag)
	}
	return true
}

func unlistedModel(id string) Model {
	return Model{ID: id, efforts: allEfforts, tools: domain.ToolsNotSaid, vision: true, noGIF: true}
}

func (e serverEntry) model() Model {
	m := unlistedModel(e.ID.value)
	m.name, m.tools, m.pricing = e.Name.value, e.toolUse(), e.Pricing.value.price()
	m.vision = e.seesImages(m.tools)
	for _, window := range []count{e.Meta.value.Context, e.Context, e.Longest, e.Window} {
		if window > 0 {
			m.window = int64(window)
			break
		}
	}
	m.window = e.Pricing.value.dearerFrom(m.window)
	m.longest = int64(e.TopProvider.value.Answer)
	if m.longest <= 0 {
		m.longest = int64(e.Answer)
	}
	if levels := e.Reasoning.value.Efforts.value; levels != nil {
		m.efforts, m.namesEfforts = effortsAmong(allEfforts, levels), true
	}
	return m
}

func serverModels(list []byte) ([]Model, error) {
	entries, err := listEntries(list)
	if err != nil {
		return nil, err
	}
	models := make([]Model, 0, len(entries))
	for _, entry := range entries {
		if domain.ModelProblem(entry.value.ID.value) == "" {
			models = append(models, entry.value.model())
		}
	}
	return models, nil
}

func listEntries(list []byte) ([]listed[serverEntry], error) {
	if jsontext.Value(list).Kind() == '[' {
		var bare []listed[serverEntry]
		return bare, json.Unmarshal(list, &bare)
	}
	var answer struct {
		Data *[]listed[serverEntry] `json:"data"`
	}
	if err := json.Unmarshal(list, &answer); err != nil || answer.Data == nil {
		return nil, errNoDataList
	}
	return *answer.Data, nil
}

func (a *Adapter) serverFacts(model string) (Model, bool) {
	m := unlistedModel(model)
	models, _ := a.catalogue.of(a.base)
	entry, inList := models[model]
	if inList {
		m = entry
	}
	size := a.loaded.of(model)
	m.window = domain.ServerWindow(size.window, a.tuning.Load().Windows[model], m.window)
	m.longest = domain.ServerAnswer(m.longest, m.window)
	m.notice = size.slowPart(model)
	return m, inList
}

func (a *Adapter) readServerList(ctx context.Context) error {
	ctx, cancel := a.answerWithin(ctx, serverListTimeout)
	defer cancel()
	list, err := a.modelList(ctx)
	if err != nil {
		return err
	}
	models, err := serverModels(list.body)
	if err != nil {
		return list.unreadable(err)
	}
	byID := make(map[string]Model, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	a.catalogue.read.Store(&catalogued{from: a.base, models: byID})
	return nil
}

func HasNoList(err error) bool {
	refused, answered := errors.AsType[*statusRefusal](err)
	return errors.Is(err, wire.ErrModelList) || answered && !refused.mayPass() && refused.err.Status != http.StatusForbidden
}

func (a *Adapter) serverList(ctx context.Context) error {
	if _, read := a.catalogue.of(a.base); read {
		return nil
	}
	err := a.readServerList(ctx)
	if HasNoList(err) {
		a.catalogue.read.Store(&catalogued{from: a.base, models: map[string]Model{}})
	}
	return err
}

func serverOffered(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error) {
	if err := a.readServerList(ctx); err != nil {
		return nil, err
	}
	return catalogueOffered(ctx, a)
}

func serverShows(ctx context.Context, a *Adapter, model string) (Model, bool, error) {
	if err := a.readServerList(ctx); err != nil {
		return Model{}, false, err
	}
	m, inList := a.serverFacts(model)
	return m, inList, nil
}

func (a *Adapter) serverReady(ctx context.Context, req domain.Request) (Model, *domain.ProviderError) {
	retries := a.tuning.Load().MaxRetries
	if a.listRefused.Load() {
		retries = 0
	}
	var unread error
	failed := a.readPatiently(ctx, req, retries, func(ctx context.Context) error {
		unread = a.serverList(ctx)
		return unread
	})
	switch {
	case failed == nil:
	case failed.Kind == domain.ErrorCancelled || failed.KeyUnread:
		return Model{}, failed
	default:
		_, refused := errors.AsType[*statusRefusal](unread)
		a.listRefused.Store(refused)
		a.logger.Warn(ctx, "the server's model list can't be read; going on without it", "error", unread.Error())
	}
	a.readLoaded(ctx)
	m, _ := a.serverFacts(req.Model)
	if tight := a.tooSmall(req, m); tight != nil {
		return Model{}, tight
	}
	return m, nil
}

func (a *Adapter) tooSmall(req domain.Request, m Model) *domain.ProviderError {
	size := len(req.System)
	for _, spec := range req.ToolsNow() {
		size += len(spec.Description) + len(spec.InputSchema)
	}
	needed := wire.TokensIn(int64(size))
	if !domain.TooSmallFor(m.window, needed) {
		return nil
	}
	told := domain.OwnErrorf("%s has %d tokens of context, too few for Zest, whose instructions and tools alone take about %d: %s", req.Model, m.window, needed, a.moreContext(req.Model))
	return &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: told.Error(), Own: told.OwnWords()}
}

func (a *Adapter) moreContext(model string) string {
	switch {
	case a.loaded.raise() != "":
		return a.loaded.raise() + ", or choose another model"
	case a.loaded.of(model).window == 0 && a.tuning.Load().Windows[model] > 0:
		return "if the server has more, choose the model again in `/model` and type the size, or correct context_window in the config file; else choose another model"
	}
	return "give the model more context on the server, or choose another model"
}

func onOneLine(pe *domain.ProviderError) *domain.ProviderError {
	if pe != nil {
		pe.Message = strings.Join(strings.Fields(pe.Message), " ")
	}
	return pe
}

func (a *Adapter) learnsSize(ctx context.Context, req domain.Request, pe *domain.ProviderError) *domain.ProviderError {
	if !a.service.ownServer {
		return pe
	}
	pe = onOneLine(pe)
	tooLong := pe != nil && pe.Kind == domain.ErrorContextOverflow
	if tooLong {
		a.loaded.learn(map[string]loadedSize{req.Model: {window: domain.WindowNamed(pe.Message)}})
	}
	if tooLong || a.loaded.of(req.Model).window == 0 {
		a.readLoaded(ctx)
	}
	if !tooLong {
		return pe
	}
	m, _ := a.serverFacts(req.Model)
	if tight := a.tooSmall(req, m); tight != nil {
		tight.Status, tight.RequestID = pe.Status, pe.RequestID
		return tight
	}
	if a.loaded.raise() != "" && m.window > 0 {
		advice := fmt.Sprintf("; the server runs it with %d tokens of context: %s", m.window, a.moreContext(req.Model))
		pe.Message, pe.Own = pe.Message+advice, append(pe.Own, advice)
	}
	return pe
}
