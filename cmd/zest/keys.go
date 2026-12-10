package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
	keyservices "github.com/bezmoradi/zest/internal/core/keys/services"
)

type keySources struct {
	configured string
	file       *file.Store
	env        *env.Store
}

func newKeySources(cfg configs.Config) keySources {
	return keySources{
		configured: cfg.KeySource,
		file:       file.New(cfg.Paths.Config),
		env:        env.New(cfg.APIKeyEnv),
	}
}

func (k keySources) stores() []keyports.KeyStore {
	return []keyports.KeyStore{k.file, k.env}
}

func (k keySources) writers() []keyports.KeyWriter {
	return []keyports.KeyWriter{k.file}
}

func (k keySources) selectStore(ctx context.Context, cfg configs.Config) (keyports.KeyStore, error) {
	store, err := keyservices.Select(ctx, k.configured, k.stores())
	switch {
	case err == nil:
		return store, nil
	case errors.Is(err, keydomain.ErrKeyMissing) && k.configured == "":
		return nil, fmt.Errorf("%w; run zest key set to store one, or set %s to your Anthropic API key", err, cfg.APIKeyEnv)
	case errors.Is(err, keydomain.ErrKeyMissing):
		return nil, fmt.Errorf("%w; run zest key set to store one", err)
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
	if sources.configured == "" && store == keyports.KeyStore(sources.env) && takeEnvKeyNotice(cfg.Paths) {
		_, _ = fmt.Fprintf(notices, "zest: using the key from %s; zest key set stores it in Zest's key file\n", sources.env.Describe())
	}
	return store, nil
}

func takeEnvKeyNotice(paths configs.Paths) bool {
	stamp := filepath.Join(paths.State, "env-key-notice-shown")
	if _, err := os.Stat(stamp); err == nil || !errors.Is(err, os.ErrNotExist) {
		return false
	}
	f, err := os.OpenFile(stamp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
