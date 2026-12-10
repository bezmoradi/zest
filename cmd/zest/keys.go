package main

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

func newKeyStore(ctx context.Context, cfg configs.Config) (keyports.KeyStore, error) {
	store := env.New(cfg.APIKeyEnv)
	if _, err := store.Load(ctx); err != nil {
		return nil, fmt.Errorf("no usable API key: %w; set %s to your Anthropic API key", err, cfg.APIKeyEnv)
	}
	return store, nil
}
