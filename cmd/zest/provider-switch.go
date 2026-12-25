package main

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
)

type providerChange struct {
	cfg      configs.Config
	provider wiredProvider
	view     *tui.ProviderSwitch
	notices  []string
}

func (w providerWiring) has(model string) bool {
	return w.models != nil && slices.ContainsFunc(w.models(), func(c wire.ModelChoice) bool { return c.ID == model })
}

func (s *uiSessions) markProvider(name string) {
	s.mu.Lock()
	s.nextProvider = name
	s.mu.Unlock()
}

func differentWay(a, b configs.Config) bool {
	return a.Provider != b.Provider || onPlan(a) != onPlan(b)
}

func (s *uiSessions) wayDiffers(next configs.Config) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return differentWay(s.cfg, next)
}

func (s *uiSessions) pendingProvider(ctx context.Context) (*providerChange, error) {
	s.mu.Lock()
	pending, current := s.nextProvider, s.cfg
	s.mu.Unlock()
	if pending == "" {
		return nil, nil
	}
	fresh, err := loadConfig(s.configFile)
	if err != nil {
		return nil, err
	}
	if !differentWay(current, fresh) {
		return nil, nil
	}
	cfg := current
	cfg.ProviderSettings, cfg.User.Providers = fresh.ProviderSettings, fresh.User.Providers
	cfg.OtherKeyEnvs = keyVariablesOfBoth(current, fresh)
	var notes bytes.Buffer
	keys, err := newKeyStore(ctx, cfg, &notes)
	if err != nil {
		return nil, err
	}
	provider, err := buildProvider(cfg, keys, s.logger, tracerOf(s.trace), true)
	if err != nil {
		return nil, err
	}
	attach, err := newAttachments(ctx, cfg)
	if err != nil {
		return nil, err
	}
	wiring := wiringOf(cfg)
	listing := installedNotices(ctx, cfg)
	change := &providerChange{cfg: cfg, provider: provider, view: &tui.ProviderSwitch{
		Name:         cfg.Provider,
		Models:       uiModels(cfg),
		FindModel:    findModel(wiring, provider),
		Settings:     s.settings(cfg.Provider),
		EffortLevels: wiring.efforts,
		Effort:       provider,
		Attach:       attach,
		CostUnseen:   wiring.countless,
		Plan:         wiring.plan,
	}}
	change.notices = append(change.notices, "provider "+wiring.label+wiring.plan.With()+" from this session, as provider.name says")
	change.notices = append(change.notices, providerNotices(cfg, s.sanitizer)...)
	for _, text := range listing {
		change.notices = append(change.notices, s.sanitizer.Sanitize(text))
	}
	for line := range strings.SplitSeq(strings.TrimSpace(notes.String()), "\n") {
		if line = strings.TrimPrefix(line, "zest: "); line != "" {
			change.notices = append(change.notices, s.sanitizer.Sanitize(line))
		}
	}
	return change, nil
}

func keyVariablesOfBoth(old, fresh configs.Config) []string {
	names := slices.Concat(old.OtherKeyEnvs, fresh.OtherKeyEnvs, []string{old.APIKeyEnv, fresh.APIKeyEnv})
	slices.Sort(names)
	return slices.DeleteFunc(slices.Compact(names), func(name string) bool { return name == "" })
}

func (s *uiSessions) adoptProvider(change *providerChange) (restore func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := change.cfg.Provider
	cfg, provider, table, next := s.cfg, s.provider, s.providerTables[name], s.nextProvider
	s.cfg, s.provider = change.cfg, change.provider
	s.providerTables[name] = change.cfg.User.Providers[name]
	s.nextProvider = ""
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cfg.ProviderSettings, s.cfg.User.Providers = cfg.ProviderSettings, cfg.User.Providers
		s.cfg.OtherKeyEnvs = change.cfg.OtherKeyEnvs
		s.provider, s.providerTables[name], s.nextProvider = provider, table, next
	}
}

func findModel(wiring providerWiring, provider wiredProvider) tui.FindModel {
	if !wiring.anyListed {
		return nil
	}
	return func(ctx context.Context, id string) (bool, error) {
		return provider.ListsModel(ctx, id)
	}
}

func (s *uiSessions) currentProvider() wiredProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.provider
}

func (s *uiSessions) settings(provider string) uiSettings {
	return uiSettings{src: configSources(s.configFile), path: s.configPath, provider: provider, sessions: s}
}

func (s *uiSessions) useSaved(change func(cfg *configs.Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.cfg)
}
