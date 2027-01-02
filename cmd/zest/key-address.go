package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/configs"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	thenNewSession = "start a new session with `/new` first"
	thenRunAgain   = "run Zest again"
	thenNewServer  = "start `zest acp` again in the editor"
)

var errOldAddress = errors.New("old API address")

type keyAddress struct {
	provider string
	address  string
	then     string
	saved    func() (configs.Config, error)

	mu   sync.Mutex
	used string
}

func newKeyAddress(cfg configs.Config, then string) *keyAddress {
	return &keyAddress{provider: cfg.Provider, address: cfg.BaseURL, then: then, saved: savedConfig(configSources(cfg.Paths.File), cfg.Provider)}
}

func (a *keyAddress) takes(key keydomain.Key) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if key.Reveal() == a.used {
		return nil
	}
	cfg, err := a.saved()
	if err != nil {
		return fmt.Errorf("this session hasn't used this API key before and can't read which API address it is for, so it doesn't send it: %w", err)
	}
	if cfg.BaseURL != a.address {
		return oldAddress(a.provider, a.then)
	}
	a.used = key.Reveal()
	return nil
}

type oldAddressError struct{ provider, then string }

func (e *oldAddressError) Error() string {
	return fmt.Sprintf("this session still uses %s's %v, so it takes no new key: %s", providerLabel(e.provider), errOldAddress, e.then)
}

func (e *oldAddressError) Unwrap() error { return errOldAddress }

func (e *oldAddressError) OwnWords() []string { return []string{e.then} }

func oldAddress(provider, then string) error {
	return &oldAddressError{provider: provider, then: then}
}

type keysForAddress struct {
	keyports.KeyStore
	address *keyAddress
}

func (k keysForAddress) Load(ctx context.Context) (keydomain.Key, error) {
	key, err := k.KeyStore.Load(ctx)
	if err != nil {
		return keydomain.Key{}, err
	}
	keysRead.add(key.Reveal())
	if err := k.address.takes(key); err != nil {
		return keydomain.Key{}, err
	}
	return key, nil
}
