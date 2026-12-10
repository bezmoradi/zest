package main

import (
	"fmt"
	"io"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/providers"
	"github.com/bezmoradi/zest/internal/adapters/providers/anthropic"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

func newProvider(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger, sanitizer contracts.Sanitizer, stderr io.Writer) (conversationports.Provider, error) {
	registry := providers.NewRegistry()
	adapter, err := anthropic.New(anthropic.Config{BaseURL: cfg.BaseURL, Keys: keys, Logger: logger})
	if err != nil {
		return nil, err
	}
	if err := registry.Register(adapter); err != nil {
		return nil, err
	}
	provider, err := registry.Lookup(cfg.Provider)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL != configs.DefaultBaseURL {
		_, _ = fmt.Fprintf(stderr, "zest: using the API endpoint %s (from ANTHROPIC_BASE_URL)\n", sanitizer.Reveal(cfg.BaseURL))
	}
	return provider, nil
}
