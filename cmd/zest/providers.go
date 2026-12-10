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
	provider, err := buildProvider(cfg, keys, logger)
	if err != nil {
		return nil, err
	}
	if text, ok := endpointNotice(cfg, sanitizer); ok {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n", text)
	}
	return provider, nil
}

func buildProvider(cfg configs.Config, keys keyports.KeyStore, logger contracts.Logger) (conversationports.Provider, error) {
	registry := providers.NewRegistry()
	adapter, err := anthropic.New(anthropic.Config{
		BaseURL:        cfg.BaseURL,
		Keys:           keys,
		Logger:         logger,
		Effort:         cfg.Effort,
		CompactAt:      cfg.CompactAtTokens,
		AutoCompactOff: !cfg.AutoCompaction(),
	})
	if err != nil {
		return nil, err
	}
	if err := registry.Register(adapter); err != nil {
		return nil, err
	}
	return registry.Lookup(cfg.Provider)
}

func endpointNotice(cfg configs.Config, sanitizer contracts.Sanitizer) (string, bool) {
	if cfg.BaseURL == configs.DefaultBaseURL {
		return "", false
	}
	source := configs.BaseURLEnv
	if cfg.BaseURLFrom == configs.BaseURLFromFile {
		source = "the config file"
	}
	return fmt.Sprintf("using the API endpoint %s (from %s)", sanitizer.Reveal(cfg.BaseURL), source), true
}
