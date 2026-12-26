package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/keychain"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
	keyservices "github.com/bezmoradi/zest/internal/core/keys/services"
)

type keySources struct {
	label      string
	needed     bool
	configured string
	file       *file.Store
	env        *env.Store
	keychain   *keychain.Store
	account    *accountKeys
	refused    error
}

const envKeyStamp = "env-key-notice-shown"

const keychainSource = keychain.SourceName

func newKeySources(cfg configs.Config) keySources {
	wiring := wiringOf(cfg)
	sources := keySources{
		label:      providerLabel(cfg.Provider),
		needed:     wiring.needsKey(),
		configured: cfg.KeySource,
		file:       file.New(cfg.Paths.Config, wiring.keyFile),
		env:        env.New(cfg.APIKeyEnv),
		keychain:   keychain.New(cfg.Provider, cfg.APIKeyEnv),
	}
	if onPlan(cfg) {
		var account *signin.ChatGPT
		account, sources.refused = signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
		sources.account = &accountKeys{account}
	}
	return sources
}

func (k keySources) selected(ctx context.Context) (keyports.KeyStore, error) {
	if k.account == nil {
		return keyservices.Select(ctx, k.configured, k.stores())
	}
	if k.refused != nil {
		return nil, k.refused
	}
	return k.account, k.account.Check()
}

type noKey struct {
	label string
}

func (noKey) Source() string { return "none" }

func (n noKey) Describe() string { return "nowhere, since " + n.label + " needs none" }

func (noKey) Load(context.Context) (keydomain.Key, error) { return keydomain.Key{}, nil }

func (k keySources) stores() []keyports.KeyStore {
	if !k.needed {
		return []keyports.KeyStore{noKey{label: k.label}}
	}
	if k.configured == k.keychain.Source() {
		return []keyports.KeyStore{k.keychain}
	}
	return []keyports.KeyStore{k.file, k.env}
}

func (k keySources) writer() (keyports.KeyWriter, error) {
	if !k.needed {
		return nil, fmt.Errorf("%s needs no API key", k.label)
	}
	if k.account != nil {
		return k.file, nil
	}
	return keyservices.Writer(k.configured, []keyports.KeyWriter{k.file, k.keychain})
}

func (k keySources) selectStore(ctx context.Context, cfg configs.Config) (keyports.KeyStore, error) {
	store, err := k.selected(ctx)
	switch {
	case err == nil:
		return store, nil
	case errors.Is(err, keydomain.ErrKeyMissing) && k.account != nil:
		return nil, fmt.Errorf("%w; zest key login signs in, or %s", err, wayToKeyHint)
	case k.account != nil:
		return nil, err
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == "":
		variable := fmt.Sprintf("set %s to your %s API key", cfg.APIKeyEnv, providerLabel(cfg.Provider))
		if !terminalAtHand() {
			return nil, fmt.Errorf("%w; to add one, %s, or run zest key set in a terminal", err, variable)
		}
		return nil, fmt.Errorf("%w; to add one, run plain zest, which opens the welcome screen, or zest key set, or %s", err, variable)
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == k.env.Source():
		return nil, fmt.Errorf("%w; set %s to your %s API key", err, cfg.APIKeyEnv, providerLabel(cfg.Provider))
	case errors.Is(err, keydomain.ErrKeyMissing) && !terminalAtHand():
		return nil, fmt.Errorf("%w; to add one, run zest key set in a terminal", err)
	case errors.Is(err, keydomain.ErrKeyMissing):
		return nil, fmt.Errorf("%w; to add one, run plain zest, which opens the welcome screen, or zest key set", err)
	case errors.Is(err, keydomain.ErrKeyRefused):
		return nil, fmt.Errorf("%w; zest key set writes a new private one", err)
	}
	return nil, err
}

func newKeyStore(ctx context.Context, cfg configs.Config, notices io.Writer) (keyports.KeyStore, error) {
	sources := newKeySources(cfg)
	store, err := sources.selectStore(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if sources.account != nil {
		notice, err := firstPlanNotice(cfg)
		if err == nil && notice != "" {
			err = printNotice(notices, notice)
		}
		return store, err
	}
	if sources.configured != "" || store != keyports.KeyStore(sources.env) {
		return store, nil
	}
	first, err := firstTime(cfg.Paths, envKeyStamp)
	if err != nil {
		return nil, err
	}
	if !first {
		return store, nil
	}
	if err := printNotice(notices, "using the key from "+sources.env.Describe()+"; zest key set stores it in Zest's key file"); err != nil {
		return nil, err
	}
	return store, markShown(cfg.Paths, envKeyStamp)
}

func hiddenKeys(ctx context.Context, cfg configs.Config) func() []string {
	var stores []keyports.KeyStore
	for _, name := range providerKeyVariables(cfg) {
		stores = append(stores, env.New(name))
	}
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		if wiring := providerWirings[name]; wiring.needsKey() {
			stores = append(stores, file.New(cfg.Paths.Config, wiring.keyFile))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.ProviderKeySources)) {
		if cfg.ProviderKeySources[name] == keychainSource {
			stores = append(stores, keychain.New(name, ""))
		}
	}
	var keys []string
	for _, store := range stores {
		if key, err := store.Load(ctx); err == nil {
			keys = append(keys, key.Reveal())
		}
	}
	keysRead.add(keys...)
	account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
	if err != nil {
		return keysRead.all
	}
	withTokens := func() []string {
		if tokens, err := account.Tokens(); err == nil {
			keysRead.add(tokens...)
		}
		return keysRead.all()
	}
	withTokens()
	return withTokens
}
