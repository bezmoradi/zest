package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

type serverAt struct {
	name    string
	baseURL string
}

type serverWirings struct {
	mu   sync.Mutex
	made map[serverAt]providerWiring
}

var servers = serverWirings{made: map[serverAt]providerWiring{}}

func (s *serverWirings) at(name, baseURL string) providerWiring {
	s.mu.Lock()
	defer s.mu.Unlock()
	where := serverAt{name: name, baseURL: baseURL}
	wiring, made := s.made[where]
	if !made {
		wiring = serverWiring(name)
		s.made[where] = wiring
	}
	return wiring
}

func serverWiring(name string) providerWiring {
	wiring := catalogueWiring(responses.OtherServer(name), responses.NewCatalogue(), "")
	wiring.server = true
	return wiring
}

func wiringNamed(name string) (providerWiring, bool) {
	if wiring, builtIn := providerWirings[name]; builtIn {
		return wiring, true
	}
	if conversation.ServerNameProblem(name, nil) != "" {
		return providerWiring{}, false
	}
	return servers.at(name, ""), true
}

func isServer(cfg configs.Config) bool {
	return cfg.Server.Named()
}

func serverNames(cfg configs.Config) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(cfg.User.Providers)), func(name string) bool {
		_, builtIn := providerWirings[name]
		return builtIn
	})
}

func providerNames(cfg configs.Config) []string {
	return slices.Concat(slices.Sorted(maps.Keys(providerWirings)), serverNames(cfg))
}

func serverDecoder(name string) configs.ProviderDecoder {
	return providerFacts(responses.OtherServer(name).DecodeSettings, "")
}

func serverSettings(s wire.ServerSettings) configs.ServerSettings {
	settings := configs.ServerSettings{Model: s.Model, Format: s.Format, Models: make(map[string]configs.ServerModel, len(s.Models))}
	for id, m := range s.Models {
		settings.Models[id] = configs.ServerModel{Format: m.Format, Window: m.Window}
	}
	return settings
}

func formatNotSet(cfg configs.Config) error {
	model, missing := modelWithoutFormat(cfg)
	if !missing {
		return nil
	}
	finds := "start plain `zest`, which finds out"
	if model != cmp.Or(cfg.User.Model, cfg.Server.Model) {
		finds = "`/model " + model + "` in a session finds out"
	}
	return conversation.OwnErrorf("%s isn't set, so Zest doesn't know which API format %s speaks for this model: %s, or set it to %s or %s in the config file", serverModelKey(cfg.Provider, model, configs.ServerFormatField), cfg.Provider, finds, configs.Quote(conversation.FormatResponses), configs.Quote(conversation.FormatChat))
}

func serverModelKey(server, model, field string) string {
	return providerKeysPrefix(server) + configs.ServerModelsField + "." + configs.Quote(model) + "." + field
}

func sizeKeyOf(cfg configs.Config) func(model string) string {
	if !isServer(cfg) {
		return nil
	}
	return func(model string) string { return serverModelKey(cfg.Provider, model, configs.ServerWindowField) }
}

func modelsOfKnownFormat(cfg configs.Config, listed []conversation.ModelChoice) []conversation.ModelChoice {
	if !isServer(cfg) {
		return listed
	}
	known := slices.DeleteFunc(listed, func(m conversation.ModelChoice) bool { return cfg.Server.FormatOf(m.ID) == "" })
	var unlisted []conversation.ModelChoice
	for _, id := range append(slices.Sorted(maps.Keys(cfg.Server.Models)), cfg.Model) {
		if cfg.Server.FormatOf(id) != "" {
			unlisted = append(unlisted, conversation.ModelChoice{ID: id, Name: id})
		}
	}
	return conversation.OfferedModels(nil, append(known, unlisted...))
}

func readServerList(ctx context.Context, cfg configs.Config) error {
	if !isServer(cfg) {
		return nil
	}
	store, err := newKeySources(cfg).selected(ctx)
	if err != nil {
		return err
	}
	provider, err := buildProvider(cfg, store, nil, nil, false)
	if err != nil {
		return err
	}
	err = wiringOf(cfg).listed.read(ctx, cfg.Provider, cfg.BaseURL, provider)
	if responses.HasNoList(err) {
		return nil
	}
	return err
}

func modelWithoutFormat(cfg configs.Config) (model string, missing bool) {
	if !isServer(cfg) {
		return "", false
	}
	models := []string{cfg.Model}
	for _, helper := range helperModels(cfg) {
		models = append(models, helper.model)
	}
	at := slices.IndexFunc(models, func(model string) bool { return cfg.Server.FormatOf(model) == "" })
	if at < 0 {
		return "", false
	}
	return models[at], true
}

func keyInUse(ctx context.Context, store keyports.KeyStore) string {
	if key, err := store.Load(ctx); err == nil && key == (keydomain.Key{}) {
		return ""
	}
	return store.Describe()
}

func serverAccount(name, baseURL string) string {
	return keydomain.ServerAccount(name, conversation.OriginOf(baseURL))
}

type optionalKey struct {
	keyports.KeyStore
	server string
}

func (k optionalKey) Load(ctx context.Context) (keydomain.Key, error) {
	key, err := k.KeyStore.Load(ctx)
	if errors.Is(err, keydomain.ErrKeyMissing) {
		return keydomain.Key{}, nil
	}
	return key, err
}

func (k keySources) optional(store keyports.KeyStore) keyports.KeyStore {
	return optionalKey{KeyStore: k.atAddress(store), server: k.label}
}

func (k keySources) serverStores() []keyports.KeyStore {
	switch {
	case k.configured == keychainSource:
		return []keyports.KeyStore{k.optional(k.keychain)}
	case k.configured == k.file.Source(), k.configured == "" && !k.named:
		return []keyports.KeyStore{k.optional(k.file)}
	}
	return []keyports.KeyStore{k.atAddress(k.file), k.env}
}

func serverKeyFiles(folder, server string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("looking for the API keys of your servers: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if owner, isKey := keydomain.ServerOfKeyFile(entry.Name()); isKey && (server == "" || owner == server) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func otherAddressNotice(cfg configs.Config) (string, bool) {
	if !isServer(cfg) || cfg.APIKeyEnv != "" || cfg.KeySource == keychainSource {
		return "", false
	}
	names, err := serverKeyFiles(cfg.Paths.Config, cfg.Provider)
	own := keydomain.ServerKeyFile(serverAccount(cfg.Provider, cfg.BaseURL))
	if err != nil || len(names) == 0 || slices.Contains(names, own) {
		return "", false
	}
	return fmt.Sprintf("%s has no API key for this address yet: the stored one is for another address, and Zest doesn't send it here. K in the list of `/provider` stores one", cfg.Provider), true
}
