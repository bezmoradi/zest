package tools

import (
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Registry struct {
	mu     sync.RWMutex
	byName map[string]ports.Tool
	order  []ports.Tool
}

var _ ports.ToolRegistry = (*Registry)(nil)

func NewRegistry() *Registry {
	return &Registry{byName: map[string]ports.Tool{}}
}

func (r *Registry) Register(t ports.Tool) error {
	if isNil(t) {
		return errors.New("register tool: tool is nil")
	}
	name := t.Name()
	if name == "" {
		return errors.New("register tool: name is empty")
	}
	if spec := t.Spec().Name; spec != name {
		return fmt.Errorf("register tool %q: its spec is named %q", name, spec)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byName[name]; ok {
		return fmt.Errorf("register tool %q: already registered", name)
	}
	r.byName[name] = t
	r.order = append(r.order, t)
	return nil
}

func (r *Registry) Lookup(name string) (ports.Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byName[name]
	return t, ok
}

func (r *Registry) Specs() []conversation.ToolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	specs := make([]conversation.ToolSpec, 0, len(r.order))
	for _, t := range r.order {
		specs = append(specs, t.Spec())
	}
	return specs
}

func isNil(t ports.Tool) bool {
	if t == nil {
		return true
	}
	v := reflect.ValueOf(t)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return v.IsNil()
	}
	return false
}
