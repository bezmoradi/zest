package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/keychain"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
	keyservices "github.com/bezmoradi/zest/internal/core/keys/services"
)

type keySources struct {
	label      string
	configured string
	file       *file.Store
	env        *env.Store
	keychain   *keychain.Store
	account    *accountKeys
	refused    error
	server     bool
	named      bool
	address    *keyAddress
}

const envKeyStamp = "env-key-notice-shown"

const keychainSource = keychain.SourceName

func newKeySources(cfg configs.Config) keySources {
	wiring := wiringOf(cfg)
	keyFile, account := wiring.keyFile, cfg.Provider
	if wiring.server {
		account = serverAccount(cfg.Provider, cfg.BaseURL)
		keyFile = keydomain.ServerKeyFile(account)
	}
	sources := keySources{
		server:     wiring.server,
		named:      cfg.APIKeyEnv != "",
		label:      providerLabel(cfg.Provider),
		configured: cfg.KeySource,
		file:       file.New(cfg.Paths.Config, keyFile),
		env:        env.New(cfg.APIKeyEnv),
		keychain:   keychain.New(account, cfg.APIKeyEnv),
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

func fromVariable(store keyports.KeyStore) bool {
	_, variable := store.(*env.Store)
	return variable
}

func (k keySources) stores() []keyports.KeyStore {
	if k.server {
		return k.serverStores()
	}
	if k.configured == k.keychain.Source() {
		return []keyports.KeyStore{k.atAddress(k.keychain)}
	}
	return []keyports.KeyStore{k.atAddress(k.file), k.env}
}

func (k keySources) atAddress(store keyports.KeyStore) keyports.KeyStore {
	if k.address == nil {
		return store
	}
	return keysForAddress{KeyStore: store, address: k.address}
}

func (k keySources) writer() (keyports.KeyWriter, error) {
	if k.account != nil {
		return k.file, nil
	}
	return keyservices.Writer(k.configured, []keyports.KeyWriter{k.file, k.keychain})
}

func storableKey(value string) (keydomain.StorableKey, error) {
	key, err := keydomain.NewKey(value)
	if err != nil {
		return keydomain.StorableKey{}, err
	}
	return keydomain.NewStorableKey(key)
}

func (k keySources) selectStore(ctx context.Context, cfg configs.Config) (keyports.KeyStore, error) {
	store, err := k.selected(ctx)
	switch {
	case err == nil:
		return store, nil
	case errors.Is(err, keydomain.ErrKeyMissing) && k.account != nil:
		return nil, conversation.OwnErrorf("%w; `zest key login` signs in, or %s", err, wayToKeyHint)
	case k.account != nil:
		return nil, err
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == "":
		variable := fmt.Sprintf("set %s to your %s API key", cfg.APIKeyEnv, providerLabel(cfg.Provider))
		if !terminalAtHand() {
			return nil, conversation.OwnErrorf("%w; to add one, %s, or run `zest key set` in a terminal", err, variable)
		}
		return nil, conversation.OwnErrorf("%w; to add one, run plain `zest`, which opens the welcome screen, or `zest key set`, or %s", err, variable)
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == k.env.Source():
		return nil, fmt.Errorf("%w; set %s to your %s API key", err, cfg.APIKeyEnv, providerLabel(cfg.Provider))
	case errors.Is(err, keydomain.ErrKeyMissing) && !terminalAtHand():
		return nil, conversation.OwnErrorf("%w; to add one, run `zest key set` in a terminal", err)
	case errors.Is(err, keydomain.ErrKeyMissing):
		return nil, conversation.OwnErrorf("%w; to add one, run plain `zest`, which opens the welcome screen, or `zest key set`", err)
	case errors.Is(err, keydomain.ErrKeyRefused):
		return nil, conversation.OwnErrorf("%w; `zest key set` writes a new private one", err)
	}
	return nil, err
}

const keySetStores = "; `zest key set` stores it in Zest's key file"

func printedNotices(printed string) []agentdomain.Notice {
	var notices []agentdomain.Notice
	for line := range strings.SplitSeq(strings.TrimSpace(printed), "\n") {
		if line = strings.TrimPrefix(line, "zest: "); line != "" {
			notices = append(notices, agentdomain.Notice{Text: line, Own: []string{keySetStores}})
		}
	}
	return notices
}

func newKeyStore(ctx context.Context, cfg configs.Config, address *keyAddress, notices io.Writer) (keyports.KeyStore, error) {
	sources := newKeySources(cfg)
	sources.address = address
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
	if err := printNotice(notices, "using the key from "+sources.env.Describe()+keySetStores); err != nil {
		return nil, err
	}
	return store, leaveStamp(cfg.Paths, envKeyStamp)
}

func keychainAccount(cfg configs.Config, provider string) string {
	if _, builtIn := providerWirings[provider]; builtIn {
		return provider
	}
	return serverAccount(provider, fmt.Sprint(cfg.User.Providers[provider]["base_url"]))
}

const notHidden = "Zest can't read one of your keys, so it can't hide it where a command prints it: "

func unhiddenKeyNotices(ctx context.Context, cfg configs.Config, sanitizer contracts.Sanitizer) []string {
	_, unread := keysToHide(ctx, cfg)
	notices := make([]string, 0, len(unread))
	for _, err := range unread {
		notices = append(notices, sanitizer.Sanitize(notHidden+err.Error()))
	}
	return notices
}

func keysToHide(ctx context.Context, cfg configs.Config) (keys []string, unread []error) {
	var stores []keyports.KeyStore
	for _, name := range providerKeyVariables(cfg) {
		stores = append(stores, env.New(name))
	}
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		stores = append(stores, file.New(cfg.Paths.Config, providerWirings[name].keyFile))
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.ProviderKeySources)) {
		if cfg.ProviderKeySources[name] == keychainSource {
			stores = append(stores, keychain.New(keychainAccount(cfg, name), ""))
		}
	}
	names, err := serverKeyFiles(cfg.Paths.Config, "")
	if err != nil {
		unread = append(unread, err)
	}
	for _, name := range names {
		stores = append(stores, file.New(cfg.Paths.Config, name))
	}
	for _, store := range stores {
		key, err := store.Load(ctx)
		switch {
		case err == nil:
			keys = append(keys, key.Reveal())
		case !errors.Is(err, keydomain.ErrKeyMissing):
			unread = append(unread, err)
		}
	}
	tokens, err := signInTokens(cfg)()
	if err != nil {
		unread = append(unread, err)
	}
	return append(keys, tokens...), unread
}

func signInTokens(cfg configs.Config) func() ([]string, error) {
	account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
	if err != nil {
		return func() ([]string, error) { return nil, err }
	}
	return account.Tokens
}

func hiddenKeys(ctx context.Context, cfg configs.Config) func() []string {
	keys, _ := keysToHide(ctx, cfg)
	keysRead.add(keys...)
	renewed := signInTokens(cfg)
	return func() []string {
		if tokens, err := renewed(); err == nil {
			keysRead.add(tokens...)
		}
		return keysRead.all()
	}
}
