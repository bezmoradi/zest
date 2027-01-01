package main

import (
	"context"
	"maps"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

type sessionReads struct {
	root         string
	skills       instructions.Skills
	agents       instructions.Agents
	instructions *agentsmd.Kept
	maxBytes     int
	builds       map[extensionBuild]agentdomain.LoadedExtension
}

type extensionBuild struct {
	name   string
	module string
	pin    string
}

func (s *uiSessions) setOwnOnly(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownOnly = on
}

func (s *uiSessions) keepsFolders(root string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownOnly && s.reads.root == root
}

func (s *uiSessions) usesReads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads = s.nextReads
}

func (s *uiSessions) foldersFor(ctx context.Context, root string, cfg configs.Config) (skills instructions.Skills, agents instructions.Agents, sink agentports.EventSink) {
	if s.keepsFolders(root) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.nextReads.root, s.nextReads.skills, s.nextReads.agents = root, s.reads.skills, s.reads.agents
		return s.reads.skills, s.reads.agents, untold{}
	}
	skills, agents = findSkills(ctx, root, cfg, s.isolate), findAgents(ctx, root, newInstructionRules(cfg.Paths))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextReads.root, s.nextReads.skills, s.nextReads.agents = root, skills, agents
	return skills, agents, s.sink
}

type keptInstructions struct {
	instructionsFor
	sessions *uiSessions
}

func (k keptInstructions) Load(ctx context.Context, root string, maxBytes int) agentdomain.Instructions {
	s := k.sessions
	keeps := s.keepsFolders(root)
	s.mu.Lock()
	files, sameLimit := s.reads.instructions, s.reads.maxBytes == maxBytes
	s.mu.Unlock()
	if !keeps {
		files = agentsmd.NewKept(configs.MaxInstructions)
	}
	loaded := k.from(ctx, files, root, maxBytes)
	if keeps && sameLimit {
		loaded.Notices = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextReads.instructions, s.nextReads.maxBytes = files, maxBytes
	return loaded
}

type untold struct{}

var _ agentports.EventSink = untold{}

func (untold) Emit(agentdomain.Event) error { return nil }

type keptBuilds struct {
	agentports.ExtensionLoader
	sessions *uiSessions
}

func (k keptBuilds) Load(ctx context.Context, name, module, pin string) (agentdomain.LoadedExtension, error) {
	s, build := k.sessions, extensionBuild{name: name, module: module, pin: pin}
	s.mu.Lock()
	kept, isKept := s.reads.builds[build]
	isKept = isKept && s.ownOnly
	s.mu.Unlock()
	if !isKept {
		loaded, err := k.ExtensionLoader.Load(ctx, name, module, pin)
		if err != nil {
			return loaded, err
		}
		loaded.Module = nil
		kept = loaded
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	builds := maps.Clone(s.nextReads.builds)
	if builds == nil {
		builds = map[extensionBuild]agentdomain.LoadedExtension{}
	}
	builds[build] = kept
	s.nextReads.builds = builds
	return kept, nil
}

func (s *uiSessions) loadExtensions(ctx context.Context, cfg configs.Config, root string) (startedExtensions, error) {
	s.mu.Lock()
	s.nextReads.builds = nil
	s.mu.Unlock()
	return loadExtensions(ctx, keptBuilds{ExtensionLoader: processExtensions(), sessions: s}, cfg, root, s.isolate)
}

func (s *uiSessions) readsThemeAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.theme = nil
}
