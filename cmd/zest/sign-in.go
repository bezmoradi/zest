package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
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

func signInWayOf(cfg configs.Config) *tui.SignIn {
	if cfg.Provider != responses.OpenRouter.Name {
		return nil
	}
	return &tui.SignIn{
		Service:  signin.OpenRouterName,
		About:    "Opens your browser; Zest gets a key of its own",
		KeyAbout: keyWayAbout,
		Run: func(ctx context.Context, screen tui.SignInScreen) (tui.SignedIn, error) {
			key, err := openRouterKey(ctx, cfg, screen)
			return tui.SignedIn{Key: key.Reveal()}, err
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

func loginKey(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	way := signInWayOf(cfg)
	if way == nil {
		return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; zest key set stores an API key"}
	}
	writer, err := newKeySources(cfg).writer()
	if err != nil {
		return usageError{err.Error()}
	}
	*exitCode = agentdomain.ExitError
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return err
	}
	command := &commandScreen{page: signInPage{service: way.Service, env: commandEnv(cfg), stdout: stdout, stderr: stderr, sanitizer: newSanitizer()}}
	result, err := way.Run(ctx, command.screen("zest key login"))
	if err = errors.Join(err, command.problem()); err != nil {
		if ctx.Err() != nil {
			*exitCode = agentdomain.ExitInterrupted
		}
		return err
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

func logoutKey(load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	if signInWayOf(cfg) == nil {
		return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; zest key rm deletes the stored API key"}
	}
	return usageError{"signing in to " + providerLabel(cfg.Provider) + " stored an ordinary API key: zest key rm deletes it here, and " + providerLabel(cfg.Provider) + "'s own settings revoke it"}
}
