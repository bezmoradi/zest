package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/keychain"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	keychainLeft     = "A key you once put into the system keychain for this server stays there: look for entries of the service zest whose account starts with server-%s-."
	otherKeysLeft    = "A key for an earlier address of this server stays in the system keychain: look for entries of the service zest whose account starts with server-%s-."
	stillInUse       = "%s is the provider in use: choose another one first"
	notYourServer    = "%s is built into Zest: only a server of your own can be removed"
	notChosenYet     = "not-chosen-yet"
	serverTakesNoKey = "%s refused the API key"
)

type testableServer interface {
	TestModel(ctx context.Context, model, format string) (conversation.ServerTest, *conversation.ProviderError)
}

func serverSetup(src configs.Sources) tui.ServerSetup {
	return tui.ServerSetup{
		NameProblem: func(name string) error {
			cfg, err := configs.Load(src)
			if err != nil {
				return err
			}
			if problem := conversation.ServerNameProblem(name, providerNames(cfg)); problem != "" {
				return conversation.OwnErrorf("%s", problem)
			}
			return nil
		},
		KeyProblem: func(value string) error {
			_, err := storableKey(value)
			return err
		},
		Open: func(ctx context.Context, name, address, key string) (*tui.OpenServer, error) {
			return openServer(ctx, src, name, address, key)
		},
	}
}

func openServer(ctx context.Context, src configs.Sources, name, address, key string) (*tui.OpenServer, error) {
	addresses, err := conversation.ServerAddresses(address)
	if err != nil {
		return nil, err
	}
	cfg, err := configs.Load(src)
	if err != nil {
		return nil, err
	}
	var unlisted []*serverDraft
	for _, base := range addresses {
		draft, err := draftServer(ctx, src, cfg, name, base, key)
		if err != nil {
			return nil, err
		}
		models, err := draft.provider.OfferedModels(ctx)
		switch {
		case err == nil:
			wiringOf(draft.cfg).listed.keep(base, models)
			return openDrafts(src, uiModels(draft.cfg), draft), nil
		case errors.Is(err, conversation.ErrKeyRejected) && key == "":
			return nil, conversation.OwnErrorf("%s wants an API key: %w", name, err)
		case errors.Is(err, conversation.ErrKeyRejected):
			return nil, conversation.OwnErrorf(serverTakesNoKey+": %w", name, err)
		case !responses.HasNoList(err):
			return nil, err
		}
		unlisted = append(unlisted, draft)
	}
	return openDrafts(src, nil, unlisted...), nil
}

type serverDraft struct {
	cfg      configs.Config
	typed    string
	provider wiredProvider
}

func draftServer(ctx context.Context, src configs.Sources, cfg configs.Config, name, base, key string) (*serverDraft, error) {
	cfg.User.Providers = maps.Clone(cfg.User.Providers)
	if cfg.User.Providers == nil {
		cfg.User.Providers = map[string]map[string]any{}
	}
	cfg.User.Providers[name] = map[string]any{"base_url": base, configs.ServerModelField: notChosenYet, configs.ServerFormatField: conversation.FormatResponses}
	cfg.User.ExploreModel, cfg.User.BuilderModel = "", ""
	drafted, err := withProviderOf(cfg, src, name)
	if err != nil {
		return nil, err
	}
	store, err := newKeySources(drafted).selected(ctx)
	if err != nil {
		return nil, err
	}
	if key != "" {
		typed, err := keydomain.NewKey(key)
		if err != nil {
			return nil, err
		}
		keysRead.add(key)
		store = typedKey{key: typed}
	}
	provider, err := buildProvider(drafted, store, nil, nil, false)
	if err != nil {
		return nil, err
	}
	return &serverDraft{cfg: drafted, typed: key, provider: provider}, nil
}

func openDrafts(src configs.Sources, models []tui.ModelChoice, drafts ...*serverDraft) *tui.OpenServer {
	var found conversation.ServerTest
	d := drafts[0]
	return &tui.OpenServer{
		Name:   d.cfg.Provider,
		Models: models,
		Test: func(ctx context.Context, model string) (tested tui.ServerTested, err error) {
			for _, d = range drafts {
				found, tested, err = testModel(ctx, d.cfg, d.provider, model, conversation.ServerFormats())
				if !errors.Is(err, conversation.ErrNoServerFormat) {
					break
				}
			}
			return tested, err
		},
		Save: func(ctx context.Context, model string, window int64) error {
			if d.typed != "" {
				if err := storeTypedKey(ctx, d.cfg, d.typed); err != nil {
					return err
				}
			}
			known := configs.ServerModel{Format: found.Format, Window: int(window)}
			err := configs.SaveServer(ctx, src, d.cfg.Provider, d.cfg.BaseURL, model, known)
			if err == nil || d.typed == "" {
				return err
			}
			writer, werr := newKeySources(d.cfg).writer()
			if werr != nil {
				return errors.Join(err, werr)
			}
			return errors.Join(err, writer.Remove(context.WithoutCancel(ctx)))
		},
	}
}

func testModel(ctx context.Context, cfg configs.Config, provider wiredProvider, model string, formats []string) (conversation.ServerTest, tui.ServerTested, error) {
	server, tests := provider.(testableServer)
	if !tests {
		return conversation.ServerTest{}, tui.ServerTested{}, fmt.Errorf("%s isn't a server Zest can test", cfg.Provider)
	}
	found, err := conversation.FindServerFormat(model, formats, func(format string) (conversation.ServerTest, *conversation.ProviderError) {
		return server.TestModel(ctx, model, format)
	})
	if err != nil {
		return conversation.ServerTest{}, tui.ServerTested{}, err
	}
	tested := tui.ServerTested{Window: found.Window}
	if found.Usage.CostMicroUSD > 0 && !found.Usage.CostUnknown && !found.Usage.Estimated {
		tested.Cost = conversation.FormatDollars(found.Usage.CostMicroUSD)
	}
	return found, tested, nil
}

func checkServerKey(ctx context.Context, cfg configs.Config, provider wiredProvider) error {
	_, _, err := testModel(ctx, cfg, provider, cfg.Model, conversation.FormatsToTry(cfg.Server.FormatOf(cfg.Model)))
	if refused, ok := errors.AsType[*conversation.ProviderError](err); ok && refused.Kind == conversation.ErrorAuthentication && refused.Status != http.StatusForbidden {
		return tui.ErrKeyRejected
	}
	return err
}

func withProviderOf(cfg configs.Config, src configs.Sources, name string) (configs.Config, error) {
	if wiring, known := wiringNamed(name); known && wiring.server && name != cfg.Provider {
		cfg.User.Model = ""
	}
	return cfg.WithProvider(src, name)
}

func untestedModel(ctx context.Context, src configs.Sources, cfg configs.Config, store keyports.KeyStore, saved func(known configs.ServerModel) error) (*tui.OpenServer, error) {
	drafted := cfg
	drafted.Server.Format = conversation.FormatResponses
	if store == nil {
		var err error
		if store, err = newKeySources(cfg).selected(ctx); err != nil {
			return nil, err
		}
	}
	provider, err := buildProvider(drafted, store, nil, nil, false)
	if err != nil {
		return nil, err
	}
	var found conversation.ServerTest
	return &tui.OpenServer{
		Name: cfg.Provider,
		Test: func(ctx context.Context, model string) (tested tui.ServerTested, err error) {
			found, tested, err = testModel(ctx, drafted, provider, model, conversation.ServerFormats())
			return tested, err
		},
		Save: func(ctx context.Context, model string, window int64) error {
			known := configs.ServerModel{Format: found.Format, Window: int(window)}
			if err := configs.SaveModelFacts(ctx, src, cfg.Provider, model, known); err != nil {
				return err
			}
			return saved(known)
		},
	}, nil
}

func nothingMore() error { return nil }

func untestedOn(ctx context.Context, src configs.Sources, cfg configs.Config, saved func() error) (*tui.OpenServer, string, error) {
	due, err := testDue(cfg)
	if err != nil || !due {
		return nil, "", err
	}
	untested, err := untestedModel(ctx, src, cfg, nil, func(configs.ServerModel) error { return saved() })
	return untested, cfg.Model, err
}

func testDue(cfg configs.Config) (bool, error) {
	if !isServer(cfg) {
		return false, nil
	}
	for _, helper := range helperModels(cfg) {
		if cfg.Server.FormatOf(helper.model) == "" && helper.model != cfg.Model {
			return false, conversation.OwnErrorf("%s %q was never used with %s, so unset %s first", helper.key, helper.model, cfg.Provider, helper.key)
		}
	}
	return cfg.Server.FormatOf(cfg.Model) == "", nil
}

func (s uiSettings) ServerSetup() tui.ServerSetup {
	setup := serverSetup(s.src)
	open := setup.Open
	setup.Open = func(ctx context.Context, name, address, key string) (*tui.OpenServer, error) {
		server, err := open(ctx, name, address, key)
		if err != nil {
			return nil, err
		}
		save := server.Save
		server.Save = func(ctx context.Context, model string, window int64) error {
			if err := save(ctx, model, window); err != nil {
				return err
			}
			s.sessions.tookTable(name)
			return nil
		}
		return server, nil
	}
	return setup
}

func (s *uiSessions) tookTable(name string) {
	table, there := s.allowlist.own.known().Providers[name]
	s.mu.Lock()
	defer s.mu.Unlock()
	if there {
		s.providerTables[name] = table
		return
	}
	delete(s.providerTables, name)
}

func (s uiSettings) ModelToTest(model string) (*tui.OpenServer, error) {
	cfg := s.sessions.config()
	if !isServer(cfg) || cfg.Server.FormatOf(model) != "" {
		return nil, nil
	}
	s.sessions.mu.Lock()
	keys, provider := s.sessions.keys, s.sessions.provider
	s.sessions.mu.Unlock()
	return untestedModel(s.sessions.ctx, s.src, cfg, keys, func(known configs.ServerModel) error {
		return s.sessions.knows(provider, model, known)
	})
}

func (s *uiSessions) knows(provider wiredProvider, model string, known configs.ServerModel) error {
	s.useSaved(func(cfg *configs.Config) { cfg.Server = cfg.Server.With(model, known) })
	s.tookTable(s.config().Provider)
	return provider.Retune(tuningOf(s.config()))
}

func (s uiSettings) SizeToAsk(model string, again bool) *tui.SizeQuestion {
	cfg, provider := s.sessions.config(), s.sessions.currentProvider()
	if !isServer(cfg) {
		return nil
	}
	window := provider.ContextWindow(model)
	typed := again && window == int64(cfg.Server.Models[model].Window)
	if window > 0 && !typed {
		return nil
	}
	return &tui.SizeQuestion{
		Server:   cfg.Provider,
		Typed:    window,
		Unsolved: conversation.UnknownSize(model, sizeKeyOf(cfg)(model), provider.CompactionTrigger(model)),
		Save: func(ctx context.Context, _ string, window int64) error {
			if err := configs.SaveModelFacts(ctx, s.src, cfg.Provider, model, configs.ServerModel{Window: int(window)}); err != nil {
				return err
			}
			return s.sessions.knows(provider, model, configs.ServerModel{Format: cfg.Server.Models[model].Format, Window: int(window)})
		},
	}
}

func (s uiSettings) ServerToRemove(name string) (tui.ServerRemoval, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return tui.ServerRemoval{}, err
	}
	if _, builtIn := providerWirings[name]; builtIn {
		return tui.ServerRemoval{Refusal: fmt.Sprintf(notYourServer, providerLabel(name))}, nil
	}
	s.sessions.mu.Lock()
	running, next := s.sessions.cfg.Provider, s.sessions.waiting.name
	s.sessions.mu.Unlock()
	if name == cfg.Provider || name == running || name == next {
		return tui.ServerRemoval{Refusal: fmt.Sprintf(stillInUse, name)}, nil
	}
	account, source := keychainAccount(cfg, name), fmt.Sprint(cfg.User.Providers[name][keySourceField])
	left := keychainLeft
	if source == keychainSource {
		left = otherKeysLeft
	}
	return tui.ServerRemoval{
		Facts: []string{
			"Its table in the config file and the API keys Zest stored for it are deleted.",
			fmt.Sprintf(left, name),
		},
		Remove: func(ctx context.Context) error {
			if err := removeServerKeys(ctx, cfg.Paths.Config, name, account, source); err != nil {
				return fmt.Errorf("%w; the server stays", err)
			}
			if err := configs.RemoveServer(ctx, s.src, name); err != nil {
				return conversation.OwnErrorf("the server's API keys are deleted, but the server stays: %w", err)
			}
			s.sessions.tookTable(name)
			return nil
		},
	}, nil
}

func removeServerKeys(ctx context.Context, folder, name, account, source string) error {
	files, err := serverKeyFiles(folder, name)
	if err != nil {
		return err
	}
	for _, stored := range files {
		if err := file.New(folder, stored).Remove(ctx); err != nil {
			return fmt.Errorf("deleting %s: %w", filepath.Join(folder, stored), err)
		}
	}
	if source != keychainSource {
		return nil
	}
	err = keychain.New(account, "").Remove(ctx)
	if errors.Is(err, keydomain.ErrKeyMissing) {
		return nil
	}
	return err
}

func saveModelChoice(ctx context.Context, src configs.Sources, cfg configs.Config, id string) error {
	if isServer(cfg) {
		return configs.SaveServerModel(ctx, src, cfg.Provider, id)
	}
	_, err := configs.SetValue(ctx, src, modelKey, id)
	return err
}
