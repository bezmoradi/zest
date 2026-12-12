package main

import (
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

type savedOutputFolder struct {
	mu     sync.Mutex
	folder string
}

func (s *savedOutputFolder) set(folder string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folder = folder
}

func (s *savedOutputFolder) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.folder
}

func newReadTool(cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, saved *savedOutputFolder) (agentports.Tool, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	return read.New(read.Config{
		Sanitizer:   sanitizer,
		SessionRoot: root,
		Guarded:     zestFolders(cfg.Paths),
		SavedOutput: saved.get,
		InsideOnly:  sh.isolated,
		Images:      wiring.images(),
	})
}
