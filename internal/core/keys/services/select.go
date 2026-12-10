package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

func Select(ctx context.Context, configured string, stores []ports.KeyStore) (ports.KeyStore, error) {
	candidates := stores
	if configured != "" {
		store, err := named(configured, stores)
		if err != nil {
			return nil, err
		}
		candidates = []ports.KeyStore{store}
	}
	var reasons []string
	for _, store := range candidates {
		_, err := store.Load(ctx)
		if err == nil {
			return store, nil
		}
		if !errors.Is(err, domain.ErrKeyMissing) {
			return nil, err
		}
		reasons = append(reasons, err.Error())
	}
	if len(reasons) == 0 {
		return nil, fmt.Errorf("%w: no key source is available", domain.ErrKeyMissing)
	}
	return nil, fmt.Errorf("%w: %s", domain.ErrKeyMissing, strings.Join(reasons, ", and "))
}

func Writer(configured string, writers []ports.KeyWriter) (ports.KeyWriter, error) {
	if configured == "" && len(writers) > 0 {
		return writers[0], nil
	}
	for _, writer := range writers {
		if writer.Source() == configured {
			return writer, nil
		}
	}
	return nil, fmt.Errorf("the key source %q can't store a key", configured)
}

func named(configured string, stores []ports.KeyStore) (ports.KeyStore, error) {
	names := make([]string, 0, len(stores))
	for _, store := range stores {
		if store.Source() == configured {
			return store, nil
		}
		names = append(names, store.Source())
	}
	return nil, fmt.Errorf("%q is not a key source; use one of: %s", configured, strings.Join(names, ", "))
}
