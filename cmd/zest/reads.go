package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

type sessionFolders struct {
	session        string
	output         string
	oldChat        string
	builderOldChat string
}

func sessionFoldersOf(store *jsonl.Store, session string) (sessionFolders, error) {
	output, err := store.OutputFolder(session)
	if err != nil {
		return sessionFolders{}, err
	}
	oldChat, err := store.OldChats().ChatFolder(session)
	if err != nil {
		return sessionFolders{}, err
	}
	return sessionFolders{session: session, output: output, oldChat: oldChat}, nil
}

type savedOutputFolder struct {
	mu sync.Mutex
	sessionFolders
}

func (s *savedOutputFolder) use(folders sessionFolders) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionFolders = folders
}

func (s *savedOutputFolder) ofMain() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oldChat
}

func (s *savedOutputFolder) ofBuilder() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.builderOldChat
}

type builderChats struct {
	jsonl.OldChats
	saved *savedOutputFolder
}

func (c builderChats) KeepChats(sessionID string, compactions []int64) error {
	c.saved.openToBuilder("")
	if err := c.OldChats.KeepChats(sessionID, compactions); err != nil {
		return err
	}
	folder, err := c.ChatFolder(sessionID)
	if err != nil {
		return err
	}
	c.saved.openToBuilder(folder)
	return nil
}

func (s *savedOutputFolder) openToBuilder(folder string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.builderOldChat = folder
}

func noOldChat() string {
	return ""
}

func (s *savedOutputFolder) sessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
}

func (s *savedOutputFolder) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.output
}

const (
	readIsolated   = "under `--isolate` the read tool reads only inside it"
	searchIsolated = "under `--isolate` the search tool searches only inside it"
	exploreInside  = "the explore helper reads only inside it"
	exploreAsks    = agentdomain.ExploreNeverAsks
)

type readScope struct {
	insideOnly string
	neverAsks  string
	oldChat    func() string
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

func newReaders(ctx context.Context, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, saved *savedOutputFolder, oldChat func() string) ([]agentports.Tool, error) {
	readTool, err := newReadTool(ctx, cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, readIsolated), oldChat: oldChat})
	if err != nil {
		return nil, err
	}
	searchTool, err := newSearchTool(ctx, cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, searchIsolated), oldChat: oldChat})
	if err != nil {
		return nil, err
	}
	return []agentports.Tool{readTool, searchTool}, nil
}

func isolatedOnly(sh shell, reason string) string {
	if sh.isolated {
		return reason
	}
	return ""
}

func userExcludes(paths configs.Paths) string {
	return read.UserExcludes(paths.UserHome, os.Getenv("XDG_CONFIG_HOME"))
}

func readConfig(ctx context.Context, cfg configs.Config, root string, sanitizer contracts.Sanitizer, saved *savedOutputFolder, scope readScope) (read.Config, error) {
	wiring, ok := wiringNamed(cfg.Provider)
	if !ok {
		return read.Config{}, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	return read.Config{
		Sanitizer:    sanitizer,
		SessionRoot:  root,
		Guarded:      zestFolders(cfg.Paths),
		UserExcludes: userExcludes(cfg.Paths),
		Tracked:      trackedFiles,
		SavedOutput:  saved.get,
		OldChat:      scope.oldChat,
		InsideOnly:   scope.insideOnly,
		NeverAsks:    scope.neverAsks,
		Images:       wiring.images(),
		MaxLines:     cfg.ReadMaxLines,
		MaxLineChars: cfg.ReadMaxLineChars,
		Secrets:      hiddenKeys(ctx, cfg),
		Escapes:      ansi.NextInEscape,
	}, nil
}
