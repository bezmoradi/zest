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
}

const envKeyStamp = "env-key-notice-shown"

const keychainSource = keychain.SourceName

func newKeySources(cfg configs.Config) keySources {
	return keySources{
		label:      providerLabel(cfg.Provider),
		needed:     providerWirings[cfg.Provider].needsKey(),
		configured: cfg.KeySource,
		file:       file.New(cfg.Paths.Config, providerWirings[cfg.Provider].keyFile),
		env:        env.New(cfg.APIKeyEnv),
		keychain:   keychain.New(cfg.Provider, cfg.APIKeyEnv),
	}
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
	return keyservices.Writer(k.configured, []keyports.KeyWriter{k.file, k.keychain})
}

func (k keySources) selectStore(ctx context.Context, cfg configs.Config) (keyports.KeyStore, error) {
	store, err := keyservices.Select(ctx, k.configured, k.stores())
	switch {
	case err == nil:
		return store, nil
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == "":
		return nil, fmt.Errorf("%w; to add one, run plain zest, which opens the welcome screen, or zest key set, or set %s to your %s API key", err, cfg.APIKeyEnv, providerLabel(cfg.Provider))
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == k.env.Source():
		return nil, fmt.Errorf("%w; set %s to your %s API key", err, cfg.APIKeyEnv, providerLabel(cfg.Provider))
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
	return keysRead.all
}
