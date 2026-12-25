package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/browserlogin"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	codePrompt  = "Code (input is hidden): "
	openItSelf  = "; open the address yourself"
	keyWayAbout = "Paste one you already have"
)

func signInWayOf(cfg configs.Config, src configs.Sources) *tui.SignIn {
	switch cfg.Provider {
	case responses.OpenAI.Name:
		return chatGPTWay(cfg, src)
	case responses.OpenRouter.Name:
		return openRouterWay(cfg, src)
	}
	return nil
}

func openRouterWay(cfg configs.Config, src configs.Sources) *tui.SignIn {
	writer, err := newKeySources(cfg).writer()
	if err != nil {
		return nil
	}
	key := typedProviderKey(writer, src, savedConfig(src, cfg.Provider))
	return &tui.SignIn{
		Service:  signin.OpenRouterName,
		About:    "Opens your browser; Zest gets a key of its own",
		KeyAbout: keyWayAbout,
		Run: func(ctx context.Context, screen tui.SignInScreen) (tui.SignedIn, error) {
			key, err := openRouterKey(ctx, cfg, screen)
			return tui.SignedIn{Key: key.Reveal()}, err
		},
		Key: &key,
		UseKey: func(ctx context.Context) (*tui.ProviderKey, error) {
			return useAPIKey(ctx, src, cfg.Provider)
		},
	}
}

func openRouterKey(ctx context.Context, cfg configs.Config, screen tui.SignInScreen) (keydomain.Key, error) {
	flow, err := signin.NewOpenRouter(cfg.BaseURL)
	if err != nil {
		return keydomain.Key{}, err
	}
	var code string
	if noBrowserHere() {
		screen.Show(flow.CodeAddress())
		code, err = screen.Code(ctx)
	} else {
		var values url.Values
		values, err = browserAnswer(ctx, cfg, signin.OpenRouterName, signin.OpenRouterCallback, screen, flow.Address)
		code = values.Get("code")
	}
	if err != nil {
		return keydomain.Key{}, err
	}
	key, err := flow.Key(ctx, code)
	if err == nil {
		keysRead.add(key.Reveal())
	}
	return key, err
}

func noBrowserHere() bool {
	return os.Getenv("BROWSER") == "" && (os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "")
}

func browserAnswer(ctx context.Context, cfg configs.Config, service, path string, screen tui.SignInScreen, address func(redirect string) string) (_ url.Values, err error) {
	listener, err := browserlogin.Listen(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		pageErr, cerr := listener.Close()
		if pageErr != nil {
			screen.Note(pageErr.Error())
		}
		err = errors.Join(err, cerr)
	}()
	wait, stop := context.WithTimeout(ctx, signInWait)
	defer stop()
	values, err := listener.Ask(wait, address(listener.RedirectURL()), func(address string) error {
		screen.Show(address)
		browser, err := browserlogin.Open(address, commandEnv(cfg))
		if err != nil {
			screen.Note("couldn't open a browser (" + err.Error() + ")" + openItSelf)
			return nil
		}
		go func() {
			if err := browser.Wait(wait); err != nil {
				screen.Note(err.Error() + openItSelf)
			}
		}()
		return nil
	})
	if ended := browserlogin.Ended(wait, service); err != nil && ended != nil {
		return nil, ended
	}
	if err != nil {
		return nil, err
	}
	return values, browserlogin.Refusal(values)
}

type commandScreen struct {
	page signInPage
	mu   sync.Mutex
	errs []error
}

func (c *commandScreen) keep(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.errs = append(c.errs, err)
	}
}

func (c *commandScreen) problem() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errors.Join(c.errs...)
}

func (c *commandScreen) screen(command string) tui.SignInScreen {
	return tui.SignInScreen{
		Show: func(address string) { c.keep(c.page.print(address)) },
		Note: func(text string) { c.keep(printNotice(c.page.stderr, c.page.sanitizer.Sanitize(text))) },
		Code: func(ctx context.Context) (string, error) {
			tty, err := openTerminal(command+" reads the code from a terminal", "")
			if err != nil {
				return "", err
			}
			code, err := readHidden(ctx, tty, codePrompt)
			if cerr := tty.Close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
			}
			return code, err
		},
	}
}

func loginKey(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader, src configs.Sources, another bool) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	writer, unwritable := newKeySources(cfg).writer()
	way := signInWayOf(cfg, src)
	if unwritable != nil && cfg.Provider != responses.OpenAI.Name {
		return usageError{unwritable.Error()}
	}
	if way == nil {
		return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; zest key set stores an API key"}
	}
	run := way.Run
	if another {
		if run = way.Another; run == nil {
			return usageError{"--another-account changes the saved account, and Zest saves none for " + providerLabel(cfg.Provider)}
		}
	}
	*exitCode = agentdomain.ExitError
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return err
	}
	command := &commandScreen{page: signInPage{service: way.Service, env: commandEnv(cfg), stdout: stdout, stderr: stderr, sanitizer: newSanitizer()}}
	result, err := run(ctx, command.screen("zest key login"))
	if err = errors.Join(err, command.problem()); err != nil {
		if ctx.Err() != nil {
			*exitCode = agentdomain.ExitInterrupted
		}
		return err
	}
	if result.Account != nil {
		*exitCode = agentdomain.ExitSuccess
		return printPlanLogin(stdout, way.Service, cfg, result)
	}
	key, err := keydomain.NewKey(result.Key)
	if err != nil {
		return err
	}
	if err := writer.Save(ctx, key); err != nil {
		return err
	}
	*exitCode = agentdomain.ExitSuccess
	_, err = fmt.Fprintf(stdout, "Signed in to %s; stored the API key in %s.\n", way.Service, writer.Describe())
	return err
}

func printPlanLogin(stdout io.Writer, service string, cfg configs.Config, result tui.SignedIn) error {
	sanitizer := newSanitizer()
	text := fmt.Sprintf("Signed in to %s%s.\n", service, sanitizer.Reveal(result.Account.As()))
	if !strings.Contains(result.Note, planNotice) {
		text += "Zest uses your ChatGPT plan.\n"
	}
	if result.Model != cfg.Model {
		text += fmt.Sprintf("model.id is now %s, a model of the plan.\n", sanitizer.Reveal(result.Model))
	}
	if result.Note != "" {
		text += sanitizer.Sanitize(result.Note) + "\n"
	}
	_, err := io.WriteString(stdout, text)
	return err
}

func logoutKey(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	switch cfg.Provider {
	case responses.OpenAI.Name:
		said, err := signOutOfPlan(ctx, cfg)
		if err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s.\n%s", strings.ToUpper(said[:1])+newSanitizer().Sanitize(said[1:]), planReminder(cfg))
		return err
	case responses.OpenRouter.Name:
		return usageError{"signing in to " + providerLabel(cfg.Provider) + " stored an ordinary API key: zest key rm deletes it here, and " + providerLabel(cfg.Provider) + "'s own settings revoke it"}
	}
	return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; zest key rm deletes the stored API key"}
}

func signInOffer(cfg configs.Config) string {
	if signInWayOf(cfg, configSources(cfg.Paths.File)) == nil {
		return ""
	}
	return ", or a browser sign-in (`zest key login`)"
}
