package main

import (
	"bytes"
	"context"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

type providerChange struct {
	cfg      configs.Config
	provider wiredProvider
	keys     keyports.KeyStore
	view     *tui.ProviderSwitch
	notices  []agentdomain.Notice
}

func (w providerWiring) has(model string) bool {
	return w.models != nil && slices.ContainsFunc(w.models(), func(c conversation.ModelChoice) bool { return c.ID == model })
}

func (w providerWiring) takes(model string) bool {
	return w.has(model) || w.owns != nil && w.owns(model)
}

type providerWay struct {
	provider  string
	keySource string
}

func wayOf(cfg configs.Config) providerWay {
	return providerWay{provider: cfg.Provider, keySource: cfg.KeySource}
}

func (s *uiSessions) markPicked(way providerWay) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.picked = way
}

type knownModel struct {
	id      string
	fitted  bool
	written string
}

func (m knownModel) differsIn(cfg configs.Config) bool {
	return cfg.Model != m.id || m.fitted && cfg.User.Model != m.written
}

func (m knownModel) nowIn(cfg configs.Config) knownModel {
	return knownModel{id: cfg.Model, fitted: m.fitted && cfg.User.Model == m.written, written: m.written}
}

type waitingProvider struct {
	name      string
	differs   bool
	elsewhere bool
}

func (s *uiSessions) waitsFor(ctx context.Context, next configs.Config, differs bool) (cameBack bool) {
	s.mu.Lock()
	keys := s.keys
	s.mu.Unlock()
	if !differs {
		_, differs = keyMoved(ctx, next, keys)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.waiting.elsewhere
	s.waiting = waitingProvider{name: next.Provider, differs: differs, elsewhere: !sameService(s.cfg, next)}
	return was && !s.waiting.elsewhere
}

func (s *uiSessions) keepsModelOn(service configs.Config) error {
	saved, err := s.allowlist.own.config()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload.fileModel = knownModel{id: saved.Model, fitted: true, written: saved.User.Model}
	if s.open.runner != nil && onPlan(service) && !wiringOf(service).inPlan(s.open.runner.Model()) {
		s.reload.fileModel = knownModel{}
	}
	return nil
}

func (s *uiSessions) markKeySource(provider, source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting.name == "" || s.waiting.name == provider {
		s.picked = providerWay{provider: provider, keySource: source}
	}
}

func (s *uiSessions) forgetChangedPick(fresh configs.Config) {
	if fresh.Provider != s.picked.provider || fresh.Provider == s.cfg.Provider && wayOf(fresh) != s.picked {
		s.picked = providerWay{}
	}
}

func differentWay(a, b configs.Config) bool {
	return a.Provider != b.Provider || len(changedConnection(a, b)) > 0
}

func changedConnection(a, b configs.Config) []string {
	var changed []string
	own := providerKeysPrefix(b.Provider)
	if a.BaseURL != b.BaseURL {
		changed = append(changed, own+"base_url")
	}
	if a.APIKeyEnv != b.APIKeyEnv {
		changed = append(changed, own+"api_key_env")
	}
	if a.KeySource != b.KeySource {
		changed = append(changed, own+keySourceField)
	}
	return changed
}

func sameService(a, b configs.Config) bool {
	return a.Provider == b.Provider && onPlan(a) == onPlan(b)
}

func keyMoved(ctx context.Context, cfg configs.Config, inUse keyports.KeyStore) (to string, moved bool) {
	if cfg.KeySource != "" {
		return "", false
	}
	store, err := newKeySources(cfg).selected(ctx)
	if err != nil || store.Source() == inUse.Source() {
		return "", false
	}
	return store.Describe(), true
}

func (s *uiSessions) wayDiffers(next configs.Config) (differs bool, settings []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sameService(s.cfg, next) {
		settings = changedConnection(s.cfg, next)
	}
	return differentWay(s.cfg, next), settings
}

func (s *uiSessions) pendingProvider(ctx context.Context, fresh configs.Config, keepEffort bool) (*providerChange, error) {
	s.mu.Lock()
	pending, picked, current, inUse, inUseKeys := s.waiting.name, s.picked, s.cfg, s.provider, s.keys
	s.mu.Unlock()
	if pending == "" {
		return nil, nil
	}
	if err := formatNotSet(fresh); err != nil {
		return nil, err
	}
	cfg := current
	cfg.ProviderSettings, cfg.User.Providers = fresh.ProviderSettings, fresh.User.Providers
	cfg.OtherKeyEnvs = keyVariablesOfBoth(current, fresh)
	var notes bytes.Buffer
	keys, err := newKeyStore(ctx, cfg, newKeyAddress(cfg, thenNewSession), &notes)
	if err != nil {
		return nil, err
	}
	provider, err := buildProvider(cfg, keys, s.logger, tracerOf(s.trace), true)
	if err != nil {
		return nil, err
	}
	same := sameService(current, cfg)
	if level := inUse.Effort(); same && keepEffort {
		if err := provider.SetEffort(level); err != nil {
			return nil, err
		}
	}
	attach, err := newAttachments(ctx, cfg, s.config)
	if err != nil {
		return nil, err
	}
	wiring := wiringOf(cfg)
	listing := planNotices(ctx, cfg)
	change := &providerChange{cfg: cfg, provider: provider, keys: keys, view: &tui.ProviderSwitch{
		Name:         cfg.Provider,
		Models:       uiModels(cfg),
		ReadModels:   modelReader(cfg, provider),
		FindModel:    modelFinder(cfg, provider),
		Estimates:    !wiring.anyListed,
		Settings:     s.settings(cfg.Provider),
		EffortLevels: wiring.efforts,
		Effort:       provider,
		Attach:       attach,
		Plan:         wiring.plan,
		SameService:  same,
	}}
	var said []string
	switch {
	case !same && cfg.Provider != current.Provider && cfg.Provider != picked.provider:
		said = append(said, "the provider was changed outside this Zest, to "+wiring.label+wiring.plan.With())
	case !same && wayOf(cfg) != picked:
		to := "an API key"
		if wiring.plan.Name != "" {
			to = "your " + wiring.plan.Name
		}
		said = append(said, "the API key source of "+wiring.label+" was changed outside this Zest, to "+to)
	case !same:
	case keys.Describe() != inUseKeys.Describe():
		said = append(said, wiring.label+"'s API key comes from "+s.sanitizer.Reveal(keys.Describe())+" from this session")
	}
	change.notices = slices.Concat(agentdomain.Notices(slices.Concat(said, providerNotices(ctx, cfg, s.sanitizer))), listing, printedNotices(notes.String()))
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
	cfg, provider, keys, table, waiting, picked := s.cfg, s.provider, s.keys, s.providerTables[name], s.waiting, s.picked
	s.cfg, s.provider, s.keys = change.cfg, change.provider, change.keys
	s.providerTables[name] = change.cfg.User.Providers[name]
	s.waiting, s.picked = waitingProvider{}, providerWay{}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cfg.ProviderSettings, s.cfg.User.Providers = cfg.ProviderSettings, cfg.User.Providers
		s.cfg.OtherKeyEnvs = change.cfg.OtherKeyEnvs
		s.provider, s.keys, s.providerTables[name], s.waiting, s.picked = provider, keys, table, waiting, picked
	}
}

func (s *uiSessions) currentProvider() wiredProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.provider
}

func (s *uiSessions) settings(provider string) uiSettings {
	return uiSettings{src: s.allowlist.own.sources(), path: s.configPath, provider: provider, sessions: s}
}

func (s *uiSessions) useSaved(change func(cfg *configs.Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.cfg)
}

func (s *uiSessions) usesAddress(cfg configs.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.Provider != s.cfg.Provider || cfg.BaseURL == s.cfg.BaseURL {
		return nil
	}
	return tui.KeyNotTaken{Err: oldAddress(cfg.Provider, thenNewSession)}
}

func (s *uiSessions) onlyAtItsAddress(key *tui.ProviderKey, config func() (configs.Config, error)) {
	guarded := func(use func(ctx context.Context, value string) error) func(ctx context.Context, value string) error {
		return func(ctx context.Context, value string) error {
			if err := s.usesSavedAddress(config); err != nil {
				return err
			}
			return use(ctx, value)
		}
	}
	key.Check, key.Save = guarded(key.Check), guarded(key.Save)
}

func (s *uiSessions) usesSavedAddress(config func() (configs.Config, error)) error {
	cfg, err := config()
	if err != nil {
		return err
	}
	return s.usesAddress(cfg)
}

func (s *uiSessions) signsInAtItsAddress(way *tui.SignIn, config func() (configs.Config, error)) {
	useKey := way.UseKey
	way.UseKey = func(ctx context.Context) (*tui.ProviderKey, error) {
		key, err := useKey(ctx)
		if err != nil || key == nil {
			return nil, err
		}
		if err := s.usesSavedAddress(config); err != nil {
			return nil, err
		}
		s.onlyAtItsAddress(key, config)
		return key, nil
	}
}

func (s *uiSessions) newKeyCounts(cfg configs.Config, writer keyports.KeyWriter) (then string, withNew bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case onPlan(cfg):
		return providerLabel(cfg.Provider) + " stays on your ChatGPT plan", false
	case cfg.Provider != s.cfg.Provider:
		return "", false
	case s.keys.Source() == writer.Source():
		return "the next request uses it", false
	}
	return "the next session uses it", true
}
