package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	planStamp       = "chatgpt-plan-notice-shown"
	planNotice      = "Zest uses your " + responses.PlanName + " now; see and manage its usage at " + responses.PlanUsageURL
	planNeedsScreen = "signing in to ChatGPT needs a browser on this computer, and this is an SSH session: sign in from a terminal on the computer itself, or use an API key"
	planWayAbout    = "Use your Plus or Pro plan; opens the browser"
	planKeyAbout    = "Pay per use"
	wayToKeyHint    = "`zest config unset " + planSourceKey + "` uses an API key"
	stillOnPlan     = "Zest still uses your " + responses.PlanName + "; " + wayToKeyHint
	planSourceKey   = "provider.openai.key_source"
)

type accountKeys struct {
	*signin.ChatGPT
}

func (a accountKeys) Load(ctx context.Context) (keydomain.Key, error) {
	key, err := a.ChatGPT.Load(ctx)
	if err != nil {
		return key, err
	}
	return key, rememberTokens(a.ChatGPT)
}

func rememberTokens(account *signin.ChatGPT) error {
	tokens, err := account.Tokens()
	if err != nil {
		return err
	}
	keysRead.add(tokens...)
	return nil
}

func onPlan(cfg configs.Config) bool {
	return cfg.Provider == responses.OpenAI.Name && cfg.KeySource == signin.ChatGPTSource
}

func withoutPlan(cfg configs.Config) configs.Config {
	if onPlan(cfg) {
		cfg.KeySource = ""
	}
	return cfg
}

func newChatGPTWiring() providerWiring {
	catalogue := responses.NewCatalogue()
	w := catalogueWiring(responses.ChatGPT, catalogue, openAIKeyFile)
	w.models, w.inPlan = w.listed.choices, catalogue.Has
	w.plan = tui.Plan{Name: responses.PlanName, Usage: responses.PlanUsageURL}
	w.readPlan = func(ctx context.Context, cfg configs.Config) error {
		account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
		if err != nil {
			return err
		}
		plan, err := w.build(cfg, accountKeys{account}, nil, nil, hideReadKeys(), false)
		if err != nil {
			return err
		}
		return w.listed.read(ctx, w.label, cfg.BaseURL, plan)
	}
	return w
}

func firstPlanNotice(cfg configs.Config) (string, error) {
	first, err := firstTime(cfg.Paths, planStamp)
	if err != nil || !first {
		return "", err
	}
	return planNotice, leaveStamp(cfg.Paths, planStamp)
}

func chatGPTWay(cfg configs.Config, src configs.Sources) *tui.SignIn {
	way := &tui.SignIn{
		Service:  signin.ChatGPTName,
		About:    planWayAbout,
		KeyAbout: planKeyAbout,
		Run: func(ctx context.Context, screen tui.SignInScreen) (tui.SignedIn, error) {
			return connectPlan(ctx, cfg, src, screen, false)
		},
		Another: func(ctx context.Context, screen tui.SignInScreen) (tui.SignedIn, error) {
			return connectPlan(ctx, cfg, src, screen, true)
		},
		UseKey: func(ctx context.Context) (*tui.ProviderKey, error) {
			return useAPIKey(ctx, src, cfg.Provider)
		},
		SignOut: func(ctx context.Context) (string, error) {
			return signOutOfPlan(ctx, cfg)
		},
	}
	way.InUse = onPlan(cfg)
	if account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL); err == nil {
		if status, err := account.Status(); err == nil && status.SignedIn {
			way.Account = &tui.Account{Address: status.Email}
		}
	}
	return way
}

func connectPlan(ctx context.Context, cfg configs.Config, src configs.Sources, screen tui.SignInScreen, another bool) (tui.SignedIn, error) {
	account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
	if err != nil {
		return tui.SignedIn{}, err
	}
	if err := refuseOtherAddress(cfg, account); err != nil {
		return tui.SignedIn{}, err
	}
	cfg.KeySource = signin.ChatGPTSource
	signedIn := !another && account.Check() == nil
	var listing error
	if signedIn {
		listing = chatGPTWiring.readPlan(ctx, cfg)
		signedIn = !errors.Is(listing, keydomain.ErrKeyMissing) && !errors.Is(listing, conversation.ErrKeyRejected)
	}
	var notes []string
	if !signedIn {
		warning, err := signInToPlan(ctx, cfg, account, screen, another)
		if err != nil {
			return tui.SignedIn{}, err
		}
		if warning != "" {
			notes = append(notes, warning)
		}
		listing = chatGPTWiring.readPlan(ctx, cfg)
	}
	status, err := account.Status()
	if err != nil {
		return tui.SignedIn{}, err
	}
	signed := &tui.Account{Address: status.Email}
	if refused, ok := errors.AsType[*conversation.ProviderError](listing); ok {
		listing = errors.New(refused.Message)
	}
	if listing != nil {
		return tui.SignedIn{}, fmt.Errorf("signed in to ChatGPT%s, but Zest doesn't use the plan yet, since its models can't be listed: %w", signed.As(), listing)
	}
	model := planModel(cfg)
	changed, err := saveSource(ctx, src, model)
	if err != nil {
		return tui.SignedIn{}, err
	}
	first, err := firstPlanNotice(cfg)
	if err != nil {
		return tui.SignedIn{}, err
	}
	if first != "" {
		notes = append(notes, first)
	}
	cfg.Model = model
	return tui.SignedIn{Account: signed, Note: strings.Join(notes, "\n"), Models: uiModels(cfg), Model: model, ModelSaved: changed}, nil
}

func refuseOtherAddress(cfg configs.Config, account *signin.ChatGPT) error {
	if account.AtOpenAI() || conversation.OnThisComputer(cfg.BaseURL) {
		return nil
	}
	address, err := conversation.Endpoint(cfg.BaseURL)
	if err != nil {
		return fmt.Errorf("the base URL of OpenAI can't be used: %w", err)
	}
	host := conversation.ServerOf(address).Address
	if cfg.BaseURLFrom == responses.OpenAI.BaseURLEnv {
		return conversation.OwnErrorf("the ChatGPT sign-in works only with OpenAI's own address, and %s names %s: unset that variable, or use an API key", cfg.BaseURLFrom, host)
	}
	return conversation.OwnErrorf("the ChatGPT sign-in works only with OpenAI's own address, and base_url names %s: `zest config unset provider.openai.base_url` goes back to OpenAI's, or use an API key", host)
}

func signInToPlan(ctx context.Context, cfg configs.Config, account *signin.ChatGPT, screen tui.SignInScreen, another bool) (warning string, err error) {
	if noBrowserHere() {
		return "", errors.New(planNeedsScreen)
	}
	flow, err := account.Begin(ctx, another)
	if err != nil {
		return "", err
	}
	var redirect string
	var values url.Values
	values, err = browserAnswer(ctx, cfg, signin.ChatGPTName, signin.ChatGPTCallback, screen, func(address string) string {
		redirect = address
		return flow.Address(address)
	})
	if err != nil {
		return "", err
	}
	_, warning, err = flow.Finish(ctx, values, redirect)
	if err != nil {
		return "", err
	}
	return warning, rememberTokens(account)
}

func planModel(cfg configs.Config) string {
	switch {
	case chatGPTWiring.inPlan(cfg.Model):
		return cfg.Model
	case chatGPTWiring.has(responses.ChatGPT.DefaultModel):
		return responses.ChatGPT.DefaultModel
	}
	return chatGPTWiring.models()[0].ID
}

func saveSource(ctx context.Context, src configs.Sources, model string) (modelSaved bool, err error) {
	now, err := configs.Load(src)
	if err != nil {
		return false, err
	}
	if now.ProviderKeySources[responses.OpenAI.Name] != signin.ChatGPTSource {
		if _, err := configs.SetValue(ctx, src, planSourceKey, signin.ChatGPTSource); err != nil {
			return false, err
		}
	}
	if now.Provider != responses.OpenAI.Name || now.Model == model {
		return false, nil
	}
	_, err = configs.SetValue(ctx, src, modelKey, model)
	return err == nil, err
}

func savedConfig(src configs.Sources, provider string) func() (configs.Config, error) {
	return func() (configs.Config, error) {
		cfg, err := configs.Load(src)
		if err != nil {
			return cfg, err
		}
		return cfg.WithProvider(src, provider)
	}
}

func useAPIKey(ctx context.Context, src configs.Sources, provider string) (*tui.ProviderKey, error) {
	config := savedConfig(src, provider)
	cfg, err := config()
	if err != nil {
		return nil, err
	}
	if _, err := newKeySources(withoutPlan(cfg)).selected(ctx); err != nil {
		return keyInPlaceOf(err, cfg, src, config)
	}
	return nil, leavePlan(ctx, src, cfg)
}

func leavePlan(ctx context.Context, src configs.Sources, was configs.Config) error {
	if !onPlan(was) {
		return nil
	}
	if _, err := configs.UnsetValue(ctx, src, planSourceKey); err != nil {
		return err
	}
	now, err := configs.Load(src)
	if err != nil || now.Provider != was.Provider || now.User.Model == "" || wiringOf(now).has(now.User.Model) {
		return err
	}
	_, err = configs.UnsetValue(ctx, src, modelKey)
	return err
}

func signOutOfPlan(ctx context.Context, cfg configs.Config) (string, error) {
	account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
	if err != nil {
		return "", err
	}
	if err := rememberTokens(account); err != nil {
		return "", err
	}
	was, warning, err := account.SignOut(ctx)
	switch {
	case err != nil:
		return "", err
	case !was.SignedIn:
		return "no ChatGPT account is signed in", nil
	}
	said := "signed out of ChatGPT"
	if was.Email != "" {
		said += " (" + was.Email + ")"
	}
	if warning != "" {
		said += "; " + warning
	}
	return said, nil
}

func planStatus(stdout io.Writer, cfg configs.Config) error {
	account, err := signin.NewChatGPT(cfg.Paths.Config, cfg.BaseURL)
	if err != nil {
		return err
	}
	status, err := account.Status()
	if err != nil {
		return err
	}
	as := (tui.Account{Address: status.Email}).As()
	if as == "" {
		as = " to an account without an email address"
	}
	sanitizer := newSanitizer()
	_, err = fmt.Fprintf(stdout, "Zest uses your ChatGPT plan, signed in%s, from %s.\nUsage: %s\n", sanitizer.Reveal(as), sanitizer.Reveal(account.Describe()), responses.PlanUsageURL)
	return err
}
