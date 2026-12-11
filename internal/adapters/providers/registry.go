package providers

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/internal/core/conversation/ports"
)

type Registry struct {
	mu        sync.RWMutex
	providers map[string]ports.Provider
}

var _ ports.ProviderRegistry = (*Registry)(nil)

func NewRegistry() *Registry {
	return &Registry{providers: map[string]ports.Provider{}}
}

func (r *Registry) Register(p ports.Provider) error {
	if isNil(p) {
		return errors.New("register provider: provider is nil")
	}
	name := p.Name()
	if strings.TrimSpace(name) == "" {
		return errors.New("register provider: provider name is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.providers[name]; ok {
		return fmt.Errorf("register provider: %q is already registered", name)
	}
	r.providers[name] = p
	return nil
}

func (r *Registry) Lookup(name string) (ports.Provider, error) {
	r.mu.RLock()
	p, ok := r.providers[name]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown provider %q; registered providers: %s", name, strings.Join(r.Names(), ", "))
	}
	return p, nil
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func isNil(p ports.Provider) bool {
	if p == nil {
		return true
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return v.IsNil()
	}
	return false
}
