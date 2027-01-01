package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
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
	models  func() []conversation.ModelChoice
	images  func() conversation.ImageLimits

	server    bool
	anyListed bool
	plan      tui.Plan
	readPlan  func(ctx context.Context, cfg configs.Config) error
	inPlan    func(model string) bool
	listed    *listedModels
	owns      func(model string) bool
	unusable  func(model string) string
}

var providerWirings = map[string]providerWiring{
	anthropic.Name:        anthropicWiring(),
	responses.OpenAI.Name: serviceWiring(responses.OpenAI, openAIKeyFile),
	responses.Grok.Name:   serviceWiring(responses.Grok, "grok-api-key"),
	gemini.Name:           geminiWiring(),
}

var chatGPTWiring = newChatGPTWiring()

func wiringOf(cfg configs.Config) providerWiring {
	if onPlan(cfg) {
		return chatGPTWiring
	}
	if wiring, builtIn := providerWirings[cfg.Provider]; builtIn {
		return wiring
	}
	return servers.at(cfg.Provider, cfg.BaseURL)
}

func anthropicWiring() providerWiring {
	facts, listed := &wire.ListedModels{}, &listedModels{}
	return providerWiring{
		label:    "Anthropic",
		decode:   providerFacts(anthropic.DecodeSettings, configs.DefaultModel),
		build:    anthropicBuilder(facts),
		keyEnv:   anthropic.APIKeyEnv,
		keyFile:  "api-key",
		baseURL:  anthropic.DefaultBaseURL,
		efforts:  func(model string) []string { return anthropic.EffortsOf(facts, model) },
		models:   listed.beside(anthropic.ModelChoices()),
		listed:   listed,
		images:   anthropic.ImageLimits,
		owns:     anthropic.Names,
		unusable: anthropic.ModelProblem,
	}
}

func geminiWiring() providerWiring {
	listed := &listedModels{}
	return providerWiring{
		label:   "Google Gemini",
		decode:  providerFacts(gemini.DecodeSettings, gemini.DefaultModel),
		build:   geminiBuilder(&wire.ListedModels{}),
		keyEnv:  gemini.APIKeyEnv,
		keyFile: "gemini-api-key",
		baseURL: gemini.DefaultBaseURL,
		efforts: gemini.EffortsOf,
		longest: gemini.MaxOutputTokens,
		models:  listed.beside(gemini.ModelChoices()),
		listed:  listed,
		images:  gemini.ImageLimits,
		owns:    gemini.Names,
	}
}

func serviceWiring(service *responses.Service, keyFile string) providerWiring {
	return catalogueWiring(service, responses.NewCatalogue(), keyFile)
}

func catalogueWiring(service *responses.Service, catalogue *responses.Catalogue, keyFile string) providerWiring {
	listed := &listedModels{}
	return providerWiring{
		label:     service.Label,
		decode:    providerFacts(service.DecodeSettings, service.DefaultModel),
		build:     responsesBuilder(service, catalogue),
		keyEnv:    service.APIKeyEnv,
		keyFile:   keyFile,
		baseURL:   service.DefaultBaseURL,
		efforts:   func(model string) []string { return catalogue.Efforts(model, service.Efforts) },
		models:    listed.beside(service.Models),
		listed:    listed,
		owns:      service.Owns,
		anyListed: service.ListsModels(),
		images:    func() conversation.ImageLimits { return service.Images },
	}
}

func hideReadKeys() keyHider {
	inAPIText := func(text string) string { return agentdomain.HideKeysInAPIText(text, keysRead.inProse()) }
	sanitize := newSanitizer().Sanitize
	return func(text string) string { return agentdomain.HideAsShown(text, inAPIText, sanitize) }
}

type listedModels struct {
	mu     sync.Mutex
	models []conversation.ModelChoice
	origin string
	at     time.Time
}

func (l *listedModels) keep(origin string, models []conversation.ModelChoice) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.models, l.origin, l.at = models, origin, time.Now()
}

func (l *listedModels) justRead(origin string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.origin == origin && conversation.ModelListFresh(l.at, time.Now())
}

func (l *listedModels) choices() []conversation.ModelChoice {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.models)
}

func (l *listedModels) beside(own []conversation.ModelChoice) func() []conversation.ModelChoice {
	own = slices.SortedStableFunc(slices.Values(own), func(a, b conversation.ModelChoice) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return func() []conversation.ModelChoice {
		return conversation.OfferedModels(own, l.choices())
	}
}

func (l *listedModels) read(ctx context.Context, label, origin string, provider wiredProvider) error {
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	models, err := provider.OfferedModels(ctx)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New(label + " didn't answer in time")
	}
	if err != nil {
		return err
	}
	l.keep(origin, models)
	return nil
}

func modelReader(cfg configs.Config, provider wiredProvider) tui.ReadModels {
	listed := wiringOf(cfg).listed
	return func(ctx context.Context) ([]tui.ModelChoice, error) {
		if !listed.justRead(cfg.BaseURL) {
			if err := listed.read(ctx, providerLabel(cfg.Provider), cfg.BaseURL, provider); err != nil {
				return nil, err
			}
		}
		return uiModels(cfg), nil
	}
}

func modelFinder(cfg configs.Config, provider wiredProvider) tui.FindModel {
	return func(ctx context.Context, id string) (bool, error) {
		if owner := builtInOwner(cfg, id); owner != "" {
			return false, fmt.Errorf("it is a model of %s", owner)
		}
		if w := wiringOf(cfg); w.unusable != nil {
			if problem := w.unusable(id); problem != "" {
				return false, errors.New(problem)
			}
		}
		return provider.ListsModel(ctx, id)
	}
}

func welcomeReader(cfg configs.Config) tui.ReadModels {
	if w := wiringOf(cfg); w.server || w.readPlan != nil {
		return nil
	}
	return func(ctx context.Context) ([]tui.ModelChoice, error) {
		store, err := newKeySources(cfg).selectStore(ctx, cfg)
		if err != nil {
			return nil, err
		}
		provider, err := buildProvider(cfg, store, nil, nil, false)
		if err != nil {
			return nil, err
		}
		return modelReader(cfg, provider)(ctx)
	}
}

func planNotices(ctx context.Context, cfg configs.Config) []agentdomain.Notice {
	wiring := wiringOf(cfg)
	if wiring.readPlan == nil {
		return nil
	}
	err := wiring.readPlan(ctx, cfg)
	if err == nil {
		return nil
	}
	return []agentdomain.Notice{{Text: "the models of your " + wiring.plan.Name + " can't be listed: " + err.Error(), Own: conversation.OwnWords(err)}}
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
		return configs.ProviderFacts{APIKeyEnv: s.APIKeyEnv, KeySource: s.KeySource, BaseURL: s.BaseURL, BaseURLFrom: s.BaseURLFrom, Effort: s.Effort, MaxRetries: s.MaxRetries, MaxRetryWait: s.MaxRetryWait, SilenceTimeout: s.SilenceTimeout, Model: cmp.Or(s.Server.Model, defaultModel), Server: serverSettings(s.Server)}, nil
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

func geminiBuilder(listed *wire.ListedModels) providerBuilder {
	return func(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, _ bool) (wiredProvider, error) {
		adapter, err := gemini.New(gemini.Config{
			BaseURL:   cfg.BaseURL,
			Keys:      keys,
			Listed:    listed,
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

type wiredProvider interface {
	conversationports.Provider
	agentports.EffortSwitch
	ListsModel(ctx context.Context, id string) (bool, error)
	ChecksKey(ctx context.Context) ([]conversation.ModelChoice, error)
	OfferedModels(ctx context.Context) ([]conversation.ModelChoice, error)
	Retune(t wire.Tuning) error
}

func tuningOf(cfg configs.Config) wire.Tuning {
	return wire.Tuning{CompactAt: cfg.CompactAtTokens, AutoCompactOff: !cfg.AutoCompaction(), MaxRetries: cfg.MaxRetries, MaxRetryWait: cfg.MaxRetryWait, SilenceTimeout: cfg.SilenceTimeout, Windows: cfg.Server.Windows(), FormatOf: cfg.Server.FormatOf}
}

func anthropicBuilder(listed *wire.ListedModels) providerBuilder {
	return func(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, personPauses bool) (wiredProvider, error) {
		adapter, err := anthropic.New(anthropic.Config{
			BaseURL:      cfg.BaseURL,
			Keys:         keys,
			Listed:       listed,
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
}

func modelEffortFlags(changed func(name string) bool, model, effort string) error {
	if changed("model") {
		if problem := conversation.ModelProblem(model); problem != "" {
			return usageError{"`--model` " + problem}
		}
	}
	if changed("effort") && effort == "" {
		return usageError{"`--effort` must not be empty"}
	}
	return nil
}

func effortFlag(cfg configs.Config, level string) (configs.Config, error) {
	if level == "" {
		return cfg, nil
	}
	if _, ok := wiringNamed(cfg.Provider); ok {
		if problem := wire.EffortProblem(wiringOf(cfg).efforts(anyModel), level); problem != "" {
			return cfg, usageError{"`--effort` " + problem}
		}
	}
	cfg.Effort = level
	return cfg, nil
}

func providerDecoders() map[string]configs.ProviderDecoder {
	decoders := make(map[string]configs.ProviderDecoder, len(providerWirings))
	for name, w := range providerWirings {
		decoders[name] = w.decode
	}
	return decoders
}

func keyVariables(cfg configs.Config) []string {
	return append(providerKeyVariables(cfg), otel.SecretVariables(os.Getenv)...)
}

func providerKeyVariables(cfg configs.Config) []string {
	vars := append([]string{cfg.APIKeyEnv}, cfg.OtherKeyEnvs...)
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		vars = append(vars, providerWirings[name].keyEnv)
	}
	return slices.DeleteFunc(vars, func(name string) bool { return name == "" })
}

func newProvider(ctx context.Context, cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, sanitizer contracts.Sanitizer, stderr io.Writer) (wiredProvider, error) {
	if err := formatNotSet(cfg); err != nil {
		return nil, err
	}
	provider, err := buildProvider(cfg, keys, logger, tracer, false)
	if err != nil {
		return nil, err
	}
	for _, text := range providerNotices(ctx, cfg, sanitizer) {
		if err := printNotice(stderr, text); err != nil {
			return nil, err
		}
	}
	return provider, nil
}

func buildProvider(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, personPauses bool) (wiredProvider, error) {
	if _, ok := wiringNamed(cfg.Provider); !ok {
		return nil, fmt.Errorf("unknown provider %q; registered providers: %s", cfg.Provider, strings.Join(slices.Sorted(maps.Keys(providerWirings)), ", "))
	}
	if err := checkModelSettings(cfg); err != nil {
		return nil, err
	}
	return wiringOf(cfg).build(cfg, rememberedKeys{KeyStore: keys}, logger, tracer, hideReadKeys(), personPauses)
}

func providerNotices(ctx context.Context, cfg configs.Config, sanitizer contracts.Sanitizer) []string {
	var notices []string
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		notices = append(notices, text)
	}
	if text, ok := otherAddressNotice(cfg); ok {
		notices = append(notices, text)
	}
	notices = append(notices, unhiddenKeyNotices(ctx, cfg, sanitizer)...)
	if plan := wiringOf(cfg).plan.Name; plan != "" && cfg.MaxRunCostMicroUSD > 0 {
		notices = append(notices, fmt.Sprintf("the spending limit can't stop a run with your %s, which reports no cost", plan))
	}
	return notices
}

func endpointNotice(cfg configs.Config, sanitizer contracts.Sanitizer) (string, bool) {
	if cfg.BaseURLFrom == "" || isServer(cfg) || cfg.BaseURL == providerWirings[cfg.Provider].baseURL {
		return "", false
	}
	return fmt.Sprintf("using the API endpoint %s (from %s)", sanitizer.Reveal(cfg.BaseURL), cfg.BaseURLFrom), true
}

func modelWarnings(ctx context.Context, cfg configs.Config) []string {
	var warnings []string
	if w := modelWarning(ctx, cfg, modelKey, cfg.Model); w != "" {
		warnings = append(warnings, w)
		if foreign := foreignModel(cfg); foreign != nil {
			warnings = append(warnings, foreign.Error())
		}
	}
	for _, helper := range helperModels(cfg) {
		if wiringOf(cfg).has(helper.model) || helper.model == cfg.Model {
			continue
		}
		if w := modelWarning(ctx, cfg, helper.key, helper.model); w != "" {
			warnings = append(warnings, w)
		}
	}
	return warnings
}

func modelWarning(ctx context.Context, cfg configs.Config, key, id string) string {
	model := key + " " + configs.Quote(id)
	notChecked := func(why string) string {
		return fmt.Sprintf("%s wasn't checked against the provider's model list: %s", model, why)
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
	listed, err := provider.ListsModel(ctx, id)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return notChecked("the model list request timed out")
	case err != nil:
		return notChecked(err.Error())
	case !listed:
		return model + " isn't in the provider's model list"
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
