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

const (
	readIsolated   = "under --isolate the read tool reads only inside it"
	searchIsolated = "under --isolate the search tool searches only inside it"
	exploreInside  = "the explore helper reads only inside it"
)

func newReadTool(cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, insideOnly string) (agentports.Tool, error) {
	readCfg, err := readConfig(cfg, root, sanitizer, saved, insideOnly)
	if err != nil {
		return nil, err
	}
	return read.New(readCfg)
}

func newSearchTool(cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, insideOnly string) (agentports.Tool, error) {
	readCfg, err := readConfig(cfg, root, sanitizer, saved, insideOnly)
	if err != nil {
		return nil, err
	}
	return read.NewSearch(readCfg)
}

func isolatedOnly(sh shell, reason string) string {
	if sh.isolated {
		return reason
	}
	return ""
}

func readConfig(cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, insideOnly string) (read.Config, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return read.Config{}, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	return read.Config{
		Sanitizer:   sanitizer,
		SessionRoot: root,
		Guarded:     zestFolders(cfg.Paths),
		SavedOutput: saved.get,
		InsideOnly:  insideOnly,
		Images:      wiring.images(),
	}, nil
}
