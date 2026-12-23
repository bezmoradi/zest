package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

type savedOutputFolder struct {
	mu      sync.Mutex
	folder  string
	session string
}

func (s *savedOutputFolder) set(folder, session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folder, s.session = folder, session
}

func (s *savedOutputFolder) sessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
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
	exploreAsks    = agentdomain.ExploreNeverAsks
)

type readScope struct {
	insideOnly string
	neverAsks  string
}

func newReadTool(ctx context.Context, cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, scope readScope) (agentports.Tool, error) {
	readCfg, err := readConfig(ctx, cfg, root, sanitizer, saved, scope)
	if err != nil {
		return nil, err
	}
	return read.New(readCfg)
}

func newSearchTool(ctx context.Context, cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, scope readScope) (agentports.Tool, error) {
	readCfg, err := readConfig(ctx, cfg, root, sanitizer, saved, scope)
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

func readConfig(ctx context.Context, cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, scope readScope) (read.Config, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return read.Config{}, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	return read.Config{
		Sanitizer:    sanitizer,
		SessionRoot:  root,
		Guarded:      zestFolders(cfg.Paths),
		SavedOutput:  saved.get,
		InsideOnly:   scope.insideOnly,
		NeverAsks:    scope.neverAsks,
		Images:       wiring.images(),
		MaxLines:     cfg.ReadMaxLines,
		MaxLineChars: cfg.ReadMaxLineChars,
		Secrets:      hiddenKeys(ctx, cfg),
		Escapes:      ansi.NextInEscape,
	}, nil
}
