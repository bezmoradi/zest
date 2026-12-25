package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/loggers/otel"
	"github.com/bezmoradi/zest/internal/adapters/providers/anthropic"
	"github.com/bezmoradi/zest/internal/adapters/providers/gemini"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	modelListTimeout = 10 * time.Second
	anyModel         = ""
)

type keyHider func(text string) string

type providerBuilder func(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, personPauses bool) (wiredProvider, error)

const openAIKeyFile = "openai-api-key"

type providerWiring struct {
	label   string
	decode  configs.ProviderDecoder
	build   providerBuilder
	keyEnv  string
	keyFile string
	baseURL string
	efforts func(model string) []string
	longest int
	models  func() []modelChoice
	images  func() conversation.ImageLimits

	anyListed bool
	countless bool
	plan      tui.Plan
	installed func(ctx context.Context, cfg configs.Config) error
}

func (w providerWiring) needsKey() bool {
	return w.keyEnv != ""
}

type modelChoice struct {
	id       string
	name     string
	strength string
}

var providerWirings = map[string]providerWiring{
	anthropic.Name:            {label: "Anthropic", decode: providerFacts(anthropic.DecodeSettings, configs.DefaultModel), build: newAnthropic, keyEnv: anthropic.APIKeyEnv, keyFile: "api-key", baseURL: anthropic.DefaultBaseURL, efforts: sameEfforts(anthropic.Efforts), models: anthropicModels, images: anthropic.ImageLimits},
	responses.OpenAI.Name:     serviceWiring(responses.OpenAI, openAIKeyFile),
	responses.OpenRouter.Name: serviceWiring(responses.OpenRouter, "openrouter-api-key"),
	responses.Vercel.Name:     serviceWiring(responses.Vercel, "vercel-api-key"),
	responses.Grok.Name:       serviceWiring(responses.Grok, "grok-api-key"),
	responses.Ollama.Name:     ollamaWiring(),
	gemini.Name:               {label: "Google Gemini", decode: providerFacts(gemini.DecodeSettings, gemini.DefaultModel), build: newGemini, keyEnv: gemini.APIKeyEnv, keyFile: "gemini-api-key", baseURL: gemini.DefaultBaseURL, efforts: gemini.EffortsOf, longest: gemini.MaxOutputTokens, models: geminiModels, images: gemini.ImageLimits},
}

var chatGPTWiring = newChatGPTWiring()

func wiringOf(cfg configs.Config) providerWiring {
	if onPlan(cfg) {
		return chatGPTWiring
	}
	return providerWirings[cfg.Provider]
}

func sameEfforts(levels []string) func(string) []string {
	return func(string) []string { return levels }
}

func geminiModels() []modelChoice {
	var choices []modelChoice
	for _, c := range gemini.ModelChoices() {
		choices = append(choices, modelChoice{id: c.ID, name: c.Name, strength: c.Strength})
	}
	return choices
}

func serviceWiring(service *responses.Service, keyFile string) providerWiring {
	return catalogueWiring(service, responses.NewCatalogue(), keyFile)
}

func catalogueWiring(service *responses.Service, catalogue *responses.Catalogue, keyFile string) providerWiring {
	return providerWiring{
		label:     service.Label,
		decode:    providerFacts(service.DecodeSettings, service.DefaultModel),
		build:     responsesBuilder(service, catalogue),
		keyEnv:    service.APIKeyEnv,
		keyFile:   keyFile,
		baseURL:   service.DefaultBaseURL,
		efforts:   func(model string) []string { return catalogue.Efforts(model, service.Efforts) },
		models:    modelsOf(service),
		anyListed: service.ListsModels(),
		images:    func() conversation.ImageLimits { return service.Images },
	}
}

func ollamaWiring() providerWiring {
	service, installed := responses.Ollama, &installedModels{}
	w := serviceWiring(service, "")
	w.models, w.countless = installed.choices, true
	w.installed = func(ctx context.Context, cfg configs.Config) error {
		adapter, err := listingAdapter(service, responses.NewCatalogue(), cfg, noKey{})
		if err != nil {
			return err
		}
		models, err := adapter.Installed(ctx)
		if err != nil {
			return err
		}
		installed.keep(choicesOf(models))
		return nil
	}
	return w
}

func listingAdapter(service *responses.Service, catalogue *responses.Catalogue, cfg configs.Config, keys keyports.KeyStore) (*responses.Adapter, error) {
	return responses.New(responses.Config{Service: service, Catalogue: catalogue, BaseURL: cfg.BaseURL, Keys: keys, Tuning: tuningOf(cfg), Sanitizer: newSanitizer(), HideKeys: hideReadKeys()})
}

func hideReadKeys() keyHider {
	inAPIText := func(text string) string { return agentdomain.HideKeysInAPIText(text, keysRead.inProse()) }
	sanitize := newSanitizer().Sanitize
	return func(text string) string { return agentdomain.HideAsShown(text, inAPIText, sanitize) }
}

type installedModels struct {
	mu     sync.Mutex
	models []modelChoice
}

func (i *installedModels) keep(models []modelChoice) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.models = models
}

func (i *installedModels) choices() []modelChoice {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.models)
}

func choicesOf(models []responses.ModelChoice) []modelChoice {
	choices := make([]modelChoice, 0, len(models))
	for _, c := range models {
		choices = append(choices, modelChoice{id: c.ID, name: c.Name, strength: c.Strength})
	}
	return choices
}

func installedNotices(ctx context.Context, cfg configs.Config) []string {
	wiring := wiringOf(cfg)
	if wiring.installed == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	err := wiring.installed(ctx, cfg)
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		err = errors.New(wiring.label + " didn't answer in time")
	}
	return []string{wiring.listed() + " can't be listed: " + err.Error()}
}

func (w providerWiring) listed() string {
	if w.plan.Name != "" {
		return "the models of your " + w.plan.Name
	}
	return "the installed models"
}

func modelsOf(service *responses.Service) func() []modelChoice {
	return func() []modelChoice { return choicesOf(service.Models) }
}

type settingsDecoder func(table map[string]any, getenv func(string) string) (wire.Settings, error)

func providerFacts(decode settingsDecoder, defaultModel string) func(map[string]any, func(string) string) (configs.ProviderFacts, error) {
	return func(table map[string]any, getenv func(string) string) (configs.ProviderFacts, error) {
		s, err := decode(table, getenv)
		if envErr, ok := errors.AsType[*wire.BaseURLEnvError](err); ok {
			return configs.ProviderFacts{}, &configs.EnvironmentError{Problem: envErr.Error()}
		}
		if err != nil {
			return configs.ProviderFacts{}, err
		}
		return configs.ProviderFacts{APIKeyEnv: s.APIKeyEnv, KeySource: s.KeySource, BaseURL: s.BaseURL, BaseURLFrom: s.BaseURLFrom, Effort: s.Effort, MaxRetries: s.MaxRetries, Model: defaultModel}, nil
	}
}

func responsesBuilder(service *responses.Service, catalogue *responses.Catalogue) providerBuilder {
	return func(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, _ bool) (wiredProvider, error) {
		adapter, err := responses.New(responses.Config{
			Service:   service,
			Catalogue: catalogue,
			BaseURL:   cfg.BaseURL,
			Keys:      keys,
			Logger:    logger,
			Tracer:    tracer,
			Effort:    cfg.Effort,
			Tuning:    tuningOf(cfg),
			Sanitizer: newSanitizer(),
			HideKeys:  hideKeys,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	}
}

func newGemini(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, _ bool) (wiredProvider, error) {
	adapter, err := gemini.New(gemini.Config{
		BaseURL:   cfg.BaseURL,
		Keys:      keys,
		Logger:    logger,
		Tracer:    tracer,
		Effort:    cfg.Effort,
		Tuning:    tuningOf(cfg),
		Sanitizer: newSanitizer(),
		HideKeys:  hideKeys,
	})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}

func anthropicModels() []modelChoice {
	var choices []modelChoice
	for _, c := range anthropic.ModelChoices() {
		choices = append(choices, modelChoice{id: c.ID, name: c.Name, strength: c.Strength})
	}
	return choices
}

type wiredProvider interface {
	conversationports.Provider
	ListsModel(ctx context.Context, id string) (bool, error)
	ChecksKey(ctx context.Context) error
	Retune(t wire.Tuning) error
}

func tuningOf(cfg configs.Config) wire.Tuning {
	return wire.Tuning{CompactAt: cfg.CompactAtTokens, AutoCompactOff: !cfg.AutoCompaction(), MaxRetries: cfg.MaxRetries}
}

func newAnthropic(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, personPauses bool) (wiredProvider, error) {
	adapter, err := anthropic.New(anthropic.Config{
		BaseURL:      cfg.BaseURL,
		Keys:         keys,
		Logger:       logger,
		Tracer:       tracer,
		Effort:       cfg.Effort,
		Tuning:       tuningOf(cfg),
		CacheOneHour: personPauses,
		Sanitizer:    newSanitizer(),
		HideKeys:     hideKeys,
	})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}

func modelEffortFlags(changed func(name string) bool, model, effort string) error {
	if changed("model") {
		if problem := conversation.ModelProblem(model); problem != "" {
			return usageError{"--model " + problem}
		}
	}
	if changed("effort") && effort == "" {
		return usageError{"--effort must not be empty"}
	}
	return nil
}

func effortFlag(cfg configs.Config, level string) (configs.Config, error) {
	if level == "" {
		return cfg, nil
	}
	if _, ok := providerWirings[cfg.Provider]; ok {
		if problem := wire.EffortProblem(wiringOf(cfg).efforts(anyModel), level); problem != "" {
			return cfg, usageError{"--effort " + problem}
		}
	}
	cfg.Effort = level
	return cfg, nil
}

var (
	_ agentports.EffortSwitch = (*anthropic.Adapter)(nil)
	_ agentports.EffortSwitch = (*responses.Adapter)(nil)
	_ agentports.EffortSwitch = (*gemini.Adapter)(nil)
)

func effortSwitch(provider conversationports.Provider) agentports.EffortSwitch {
	if s, ok := provider.(agentports.EffortSwitch); ok {
		return s
	}
	return nil
}

func providerDecoders() map[string]configs.ProviderDecoder {
	decoders := make(map[string]configs.ProviderDecoder, len(providerWirings))
	for name, w := range providerWirings {
		decoders[name] = w.decode
	}
	return decoders
}

func keyVariables(cfg configs.Config) []string {
	return append(providerKeyVariables(cfg), otel.HeaderVariables...)
}

func providerKeyVariables(cfg configs.Config) []string {
	vars := append([]string{cfg.APIKeyEnv}, cfg.OtherKeyEnvs...)
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		vars = append(vars, providerWirings[name].keyEnv)
	}
	return slices.DeleteFunc(vars, func(name string) bool { return name == "" })
}

func newProvider(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, sanitizer contracts.Sanitizer, stderr io.Writer) (conversationports.Provider, error) {
	provider, err := buildProvider(cfg, keys, logger, tracer, false)
	if err != nil {
		return nil, err
	}
	for _, text := range providerNotices(cfg, sanitizer) {
		if err := printNotice(stderr, text); err != nil {
			return nil, err
		}
	}
	return provider, nil
}

func buildProvider(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, personPauses bool) (wiredProvider, error) {
	if _, ok := providerWirings[cfg.Provider]; !ok {
		return nil, fmt.Errorf("unknown provider %q; registered providers: %s", cfg.Provider, strings.Join(slices.Sorted(maps.Keys(providerWirings)), ", "))
	}
	if err := cmp.Or(noModel(cfg), checkModelSettings(cfg)); err != nil {
		return nil, err
	}
	return wiringOf(cfg).build(cfg, rememberedKeys{KeyStore: keys}, logger, tracer, hideReadKeys(), personPauses)
}

func noModel(cfg configs.Config) error {
	if cfg.Model != "" {
		return nil
	}
	label := providerLabel(cfg.Provider)
	return fmt.Errorf("no model is chosen, and %s has no default one: run plain zest to choose, or set %s to a model that `%s list` shows", label, modelKey, cfg.Provider)
}

func providerNotices(cfg configs.Config, sanitizer contracts.Sanitizer) []string {
	var notices []string
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		notices = append(notices, text)
	}
	if wiring := wiringOf(cfg); wiring.countless && cfg.MaxRunCostMicroUSD > 0 {
		from := providerLabel(cfg.Provider)
		if wiring.plan.Name != "" {
			from = "your " + wiring.plan.Name
		}
		notices = append(notices, fmt.Sprintf("the spending limit can't stop a run with %s, which reports no cost", from))
	}
	return notices
}

func endpointNotice(cfg configs.Config, sanitizer contracts.Sanitizer) (string, bool) {
	if cfg.BaseURLFrom == "" || cfg.BaseURL == providerWirings[cfg.Provider].baseURL {
		return "", false
	}
	return fmt.Sprintf("using the API endpoint %s (from %s)", sanitizer.Reveal(cfg.BaseURL), cfg.BaseURLFrom), true
}

func modelWarning(ctx context.Context, cfg configs.Config) string {
	if err := noModel(cfg); err != nil {
		return err.Error()
	}
	model := configs.Quote(cfg.Model)
	notChecked := func(why string) string {
		return fmt.Sprintf("model.id %s wasn't checked against the provider's model list: %s", model, why)
	}
	store, err := newKeySources(cfg).selectStore(ctx, cfg)
	switch {
	case errors.Is(err, keydomain.ErrKeyMissing):
		return notChecked(err.Error())
	case err != nil:
		return notChecked("the API key can't be read: " + err.Error())
	}
	provider, err := buildProvider(cfg, store, nil, nil, false)
	if err != nil {
		return notChecked(err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	listed, err := provider.ListsModel(ctx, cfg.Model)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return notChecked("the model list request timed out")
	case err != nil:
		return notChecked(err.Error())
	case !listed:
		return fmt.Sprintf("model.id %s isn't in the provider's model list", model)
	}
	return ""
}

func providerLabel(name string) string {
	if w, ok := providerWirings[name]; ok {
		return w.label
	}
	return name
}

func effortUsage() string {
	usual := conversation.JoinOr(anthropic.Efforts)
	var others strings.Builder
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		wiring := providerWirings[name]
		if levels := conversation.JoinOr(wiring.efforts(anyModel)); levels != usual {
			fmt.Fprintf(&others, ";\nwith %s: %s", wiring.label, levels)
		}
	}
	return "effort level: " + usual + others.String()
}
