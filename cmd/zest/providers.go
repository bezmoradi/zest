package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/otel"
	"github.com/bezmoradi/zest/internal/adapters/providers"
	"github.com/bezmoradi/zest/internal/adapters/providers/anthropic"
	"github.com/bezmoradi/zest/internal/adapters/providers/openai"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const modelListTimeout = 10 * time.Second

type keyHider func(text string) string

type providerWiring struct {
	label   string
	decode  configs.ProviderDecoder
	build   func(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, personPauses bool) (wiredProvider, error)
	keyEnv  string
	keyFile string
	baseURL string
	efforts []string
	models  func() []modelChoice
	effort  func(level string) string
	images  func() conversation.ImageLimits
}

type modelChoice struct {
	id       string
	name     string
	strength string
	price    string
	rates    string
}

var providerWirings = map[string]providerWiring{
	anthropic.Name: {label: "Anthropic", decode: decodeAnthropic, build: newAnthropic, keyEnv: anthropic.APIKeyEnv, keyFile: "api-key", baseURL: anthropic.DefaultBaseURL, efforts: anthropic.Efforts, models: anthropicModels, effort: anthropic.EffortProblem, images: anthropic.ImageLimits},
	openai.Name:    {label: "OpenAI", decode: decodeOpenAI, build: newOpenAI, keyEnv: openai.APIKeyEnv, keyFile: "openai-api-key", baseURL: openai.DefaultBaseURL, efforts: openai.Efforts, models: openaiModels, effort: openai.EffortProblem, images: openai.ImageLimits},
}

func openaiModels() []modelChoice {
	var choices []modelChoice
	for _, c := range openai.ModelChoices() {
		choices = append(choices, modelChoice{id: c.ID, name: c.Name, strength: c.Strength, price: c.Price, rates: c.Rates})
	}
	return choices
}

func decodeOpenAI(table map[string]any, getenv func(string) string) (configs.ProviderFacts, error) {
	s, err := openai.DecodeSettings(table, getenv)
	if envErr, ok := errors.AsType[*openai.BaseURLEnvError](err); ok {
		return configs.ProviderFacts{}, &configs.EnvironmentError{Problem: envErr.Error()}
	}
	if err != nil {
		return configs.ProviderFacts{}, err
	}
	return configs.ProviderFacts{APIKeyEnv: s.APIKeyEnv, KeySource: s.KeySource, BaseURL: s.BaseURL, BaseURLFrom: s.BaseURLFrom, Effort: s.Effort, MaxRetries: s.MaxRetries, Model: openai.DefaultModel}, nil
}

func newOpenAI(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, _ bool) (wiredProvider, error) {
	adapter, err := openai.New(openai.Config{
		BaseURL:    cfg.BaseURL,
		Keys:       keys,
		Logger:     logger,
		Tracer:     tracer,
		Effort:     cfg.Effort,
		CompactAt:  cfg.CompactAtTokens,
		MaxRetries: cfg.MaxRetries,
		AutoOff:    !cfg.AutoCompaction(),
		Sanitizer:  newSanitizer(),
		HideKeys:   hideKeys,
	})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}

func anthropicModels() []modelChoice {
	var choices []modelChoice
	for _, c := range anthropic.ModelChoices() {
		choices = append(choices, modelChoice{id: c.ID, name: c.Name, strength: c.Strength, price: c.Price, rates: c.Rates})
	}
	return choices
}

type wiredProvider interface {
	conversationports.Provider
	ListsModel(ctx context.Context, id string) (bool, error)
	ChecksKey(ctx context.Context) error
}

func decodeAnthropic(table map[string]any, getenv func(string) string) (configs.ProviderFacts, error) {
	s, err := anthropic.DecodeSettings(table, getenv)
	if envErr, ok := errors.AsType[*anthropic.BaseURLEnvError](err); ok {
		return configs.ProviderFacts{}, &configs.EnvironmentError{Problem: envErr.Error()}
	}
	if err != nil {
		return configs.ProviderFacts{}, err
	}
	return configs.ProviderFacts{APIKeyEnv: s.APIKeyEnv, KeySource: s.KeySource, BaseURL: s.BaseURL, BaseURLFrom: s.BaseURLFrom, Effort: s.Effort, MaxRetries: s.MaxRetries}, nil
}

func newAnthropic(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, tracer contracts.Tracer, hideKeys keyHider, personPauses bool) (wiredProvider, error) {
	adapter, err := anthropic.New(anthropic.Config{
		BaseURL:        cfg.BaseURL,
		Keys:           keys,
		Logger:         logger,
		Tracer:         tracer,
		Effort:         cfg.Effort,
		CompactAt:      cfg.CompactAtTokens,
		MaxRetries:     cfg.MaxRetries,
		AutoCompactOff: !cfg.AutoCompaction(),
		CacheOneHour:   personPauses,
		Sanitizer:      newSanitizer(),
		HideKeys:       hideKeys,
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
	if wiring, ok := providerWirings[cfg.Provider]; ok {
		if problem := wiring.effort(level); problem != "" {
			return cfg, usageError{"--effort " + problem}
		}
	}
	cfg.Effort = level
	return cfg, nil
}

var (
	_ agentports.EffortSwitch = (*anthropic.Adapter)(nil)
	_ agentports.EffortSwitch = (*openai.Adapter)(nil)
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
	return vars
}

func newProvider(cfg configs.Config, keys keyports.KeyStore, secrets []string, logger contracts.Logger, tracer contracts.Tracer, sanitizer contracts.Sanitizer, stderr io.Writer) (conversationports.Provider, error) {
	provider, err := buildProvider(cfg, keys, secrets, logger, tracer, false)
	if err != nil {
		return nil, err
	}
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		if err := printNotice(stderr, text); err != nil {
			return nil, err
		}
	}
	return provider, nil
}

func buildProvider(cfg configs.Config, keys keyports.KeyStore, secrets []string, logger contracts.Logger, tracer contracts.Tracer, personPauses bool) (wiredProvider, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q; registered providers: %s", cfg.Provider, strings.Join(slices.Sorted(maps.Keys(providerWirings)), ", "))
	}
	if err := checkExploreModel(cfg, wiring); err != nil {
		return nil, err
	}
	inAPIText := func(text string) string { return agentdomain.HideKeysInAPIText(text, secrets) }
	sanitize := newSanitizer().Sanitize
	hideKeys := func(text string) string { return agentdomain.HideAsShown(text, inAPIText, sanitize) }
	adapter, err := wiring.build(cfg, keys, logger, tracer, hideKeys, personPauses)
	if err != nil {
		return nil, err
	}
	registry := providers.NewRegistry()
	if err := registry.Register(adapter); err != nil {
		return nil, err
	}
	if _, err := registry.Lookup(cfg.Provider); err != nil {
		return nil, err
	}
	return adapter, nil
}

func endpointNotice(cfg configs.Config, sanitizer contracts.Sanitizer) (string, bool) {
	if cfg.BaseURLFrom == "" || cfg.BaseURL == providerWirings[cfg.Provider].baseURL {
		return "", false
	}
	return fmt.Sprintf("using the API endpoint %s (from %s)", sanitizer.Reveal(cfg.BaseURL), cfg.BaseURLFrom), true
}

func modelWarning(ctx context.Context, cfg configs.Config) string {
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
	provider, err := buildProvider(cfg, store, nil, nil, nil, false)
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

func checkExploreModel(cfg configs.Config, wiring providerWiring) error {
	if cfg.ExploreModel == "" {
		return nil
	}
	var ids []string
	for _, c := range wiring.models() {
		if c.id == cfg.ExploreModel {
			return nil
		}
		ids = append(ids, c.id)
	}
	return fmt.Errorf("explore.model %q isn't a model of the %s provider; its models are %s", cfg.ExploreModel, cfg.Provider, strings.Join(ids, ", "))
}
