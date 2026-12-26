package main

import (
	"context"
	"slices"
	"sync"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

var keysRead keyMemory

type keyMemory struct {
	mu   sync.Mutex
	read bool
	keys []string
}

func (m *keyMemory) add(keys ...string) (added bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read = true
	for _, key := range keys {
		if !slices.Contains(m.keys, key) {
			m.keys, added = append(m.keys, key), true
		}
	}
	return added
}

func (m *keyMemory) forget(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys = slices.DeleteFunc(m.keys, func(known string) bool { return known == key })
}

func (m *keyMemory) all() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.keys)
}

func (m *keyMemory) hideIn(text string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return agentdomain.HideKeys(text, m.keys), m.read
}

func (m *keyMemory) inProse() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return agentdomain.KeysInProse(m.keys)
}

type rememberedKeys struct {
	keyports.KeyStore
}

func (k rememberedKeys) Load(ctx context.Context) (keydomain.Key, error) {
	key, err := k.KeyStore.Load(ctx)
	if err == nil && key != (keydomain.Key{}) {
		keysRead.add(key.Reveal())
	}
	return key, err
}
